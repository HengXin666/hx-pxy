#include "core/target_search.h"

#include <QJsonArray>
#include <QSet>
#include <QUrlQuery>

#include "api/api_client.h"
#include "core/error_text.h"

using api::ApiClient;
using api::Reply;

namespace {

const QStringList kGroupTypes = {"group", "select",   "url-test", "fallback",   "load-balance",
                                 "relay", "selector", "urltest",  "loadbalance"};

QString kindOf(const QJsonObject &m) {
    const QString origin = m.value("origin").toString();
    const QString type = m.value("type").toString().toLower();
    const QString name = m.value("name").toString().toUpper();
    if (origin == QLatin1String("builtin") || type == QLatin1String("direct") || type == QLatin1String("reject") ||
        type == QLatin1String("reject-drop") || type == QLatin1String("pass"))
        return name.startsWith(QLatin1String("REJECT")) ? QStringLiteral("reject") : QStringLiteral("direct");
    if (origin == QLatin1String("group") || origin == QLatin1String("egress") || kGroupTypes.contains(type))
        return QStringLiteral("group");
    return QStringLiteral("node");
}

QVariantMap builtin(const QString &name, const QString &current) {
    return {{"id", name},        {"name", name},           {"kind", name == "DIRECT" ? "direct" : "reject"},
            {"section", "内置"}, {"type", name.toLower()}, {"delay", 0},
            {"alive", true},     {"region", QString()},    {"current", name == current}};
}

}  // namespace

TargetSearch::TargetSearch(ApiClient *api, QObject *parent)
    : QObject(parent),
      m_api(api),
      m_results(
          new KeyedRowModel({"id", "name", "kind", "section", "type", "delay", "alive", "region", "current"}, this)) {
    m_debounce.setSingleShot(true);
    m_debounce.setInterval(200);
    connect(&m_debounce, &QTimer::timeout, this, &TargetSearch::reload);
}

void TargetSearch::setGroup(const QString &g) {
    if (g == m_group) return;
    m_group = g;
    emit groupChanged();
}

void TargetSearch::setQuery(const QString &q) {
    if (q == m_query) return;
    m_query = q;
    emit queryChanged();
    m_debounce.start();
}

void TargetSearch::setUserGroups(const QStringList &names) {
    if (names == m_userGroups) return;
    m_userGroups = names;
    emit userGroupsChanged();
}

void TargetSearch::setExclude(const QStringList &names) {
    if (names == m_exclude) return;
    m_exclude = names;
    emit userGroupsChanged();
}

void TargetSearch::setCurrent(const QString &name) {
    if (name == m_current) return;
    m_current = name;
    QList<QVariantMap> rows = m_results->rows();
    for (auto &r : rows) r.insert("current", r.value("name").toString() == name);
    m_results->replace(rows);
    emit currentChanged();
}

QString TargetSearch::pathFor(const QString &group, const QString &query, int offset) {
    QUrlQuery q;
    if (!query.trimmed().isEmpty()) q.addQueryItem("q", query.trimmed());
    q.addQueryItem("offset", QString::number(offset));
    q.addQueryItem("limit", QString::number(kPage));
    return "/groups/" + ApiClient::seg(group.isEmpty() ? QStringLiteral("GLOBAL") : group) + "/members?" +
           q.toString(QUrl::FullyEncoded);
}

QList<QVariantMap> TargetSearch::rowsFor(const QJsonArray &items, bool targets, bool firstPage, const QString &query,
                                         const QStringList &userGroups, const QStringList &exclude,
                                         const QString &current) {
    QList<QVariantMap> out;
    QSet<QString> seen(exclude.cbegin(), exclude.cend());
    const QString needle = query.trimmed().toLower();
    const auto matches = [&](const QString &name) { return needle.isEmpty() || name.toLower().contains(needle); };
    if (targets && firstPage) {
        for (const QString &b : {QStringLiteral("DIRECT"), QStringLiteral("REJECT")}) {
            if (!matches(b) || seen.contains(b)) continue;
            seen.insert(b);
            out << builtin(b, current);
        }
        for (const QString &g : userGroups) {
            if (!matches(g) || seen.contains(g)) continue;
            seen.insert(g);
            out << QVariantMap{
                {"id", g},    {"name", g},     {"kind", "user"},      {"section", "我的节点组"}, {"type", "group"},
                {"delay", 0}, {"alive", true}, {"region", QString()}, {"current", g == current}};
        }
    }
    const QSet<QString> users(userGroups.cbegin(), userGroups.cend());
    for (const auto &v : items) {
        const QJsonObject m = v.toObject();
        const QString name = m.value("name").toString();
        if (name.isEmpty() || m.value("placeholder").toBool() || seen.contains(name)) continue;
        if (targets && users.contains(name)) continue;  // listed in its own section (first page)
        seen.insert(name);
        const QString kind = kindOf(m);
        QString section = QStringLiteral("成员");
        if (targets)
            section = kind == QLatin1String("group")  ? QStringLiteral("代理组")
                      : kind == QLatin1String("node") ? QStringLiteral("节点")
                                                      : QStringLiteral("内置");
        out << QVariantMap{{"id", name},
                           {"name", name},
                           {"kind", kind},
                           {"section", section},
                           {"type", m.value("type").toString()},
                           {"delay", m.value("delay").toInt()},
                           {"alive", m.value("alive").toBool(true)},
                           {"region", m.value("region").toString()},
                           {"current", name == current}};
    }
    return out;
}

void TargetSearch::applyPage(const QJsonObject &page, bool first) {
    const QJsonArray items = page.value("items").toArray();
    m_total = page.value("total").toInt();
    m_loaded = page.value("offset").toInt() + int(items.size());
    QStringList exclude = m_exclude;
    if (!first)
        for (const auto &r : m_results->rows()) exclude << r.value("name").toString();
    QList<QVariantMap> rows = rowsFor(items, m_group.isEmpty(), first, m_query, m_userGroups, exclude, m_current);
    if (first)
        m_results->replace(rows);
    else
        m_results->append(rows);
    emit stateChanged();
}

void TargetSearch::reload() {
    m_debounce.stop();
    fetch(0);
}

void TargetSearch::loadMore() {
    if (m_loading || !hasMore()) return;
    fetch(m_loaded);
}

void TargetSearch::fetch(int offset) {
    const int gen = ++m_generation;
    m_loading = true;
    emit stateChanged();
    m_api->get(pathFor(m_group, m_query, offset), this, [this, gen, offset](const Reply &r) {
        if (gen != m_generation) return;  // a newer query or group took over
        m_loading = false;
        if (!r.ok()) {
            if (offset == 0) m_results->replace({});
            m_total = m_loaded = 0;
            setError(errtext::forCode(r.code, r.message));
            emit stateChanged();
            return;
        }
        setError({});
        applyPage(r.json().object(), offset == 0);
    });
}

void TargetSearch::setError(const QString &e) { m_error = e; }

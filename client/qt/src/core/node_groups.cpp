#include "core/node_groups.h"

#include <QJsonArray>
#include <QJsonDocument>

#include "api/api_client.h"
#include "core/error_text.h"

using api::ApiClient;
using api::Reply;

namespace {
const QStringList kTypes = {"url-test", "fallback", "load-balance", "select"};
const QStringList kBuiltins = {"DIRECT", "REJECT", "REJECT-DROP", "PASS", "COMPATIBLE", "GLOBAL"};
}  // namespace

NodeGroups::NodeGroups(ApiClient *api, QObject *parent)
    : QObject(parent),
      m_api(api),
      m_rows(new KeyedRowModel({"id", "name", "type", "proxies", "count", "url", "interval", "tolerance", "strategy"},
                               this)),
      m_members(new TargetSearch(api, this)) {
    connect(this, &NodeGroups::changed, this, [this] { m_members->setUserGroups(names()); });
}

QStringList NodeGroups::names() const {
    QStringList out;
    for (const auto &r : m_rows->rows()) out << r.value("name").toString();
    return out;
}

void NodeGroups::applyList(const QJsonArray &list) {
    QList<QVariantMap> rows;
    for (const auto &v : list) {
        const QJsonObject g = v.toObject();
        QStringList proxies;
        for (const auto &p : g.value("proxies").toArray()) proxies << p.toString();
        const QString name = g.value("name").toString();
        rows << QVariantMap{{"id", name},
                            {"name", name},
                            {"type", g.value("type").toString()},
                            {"proxies", proxies},
                            {"count", int(proxies.size())},
                            {"url", g.value("url").toString()},
                            {"interval", g.value("interval").toInt()},
                            {"tolerance", g.value("tolerance").toInt()},
                            {"strategy", g.value("strategy").toString()}};
    }
    m_rows->replace(rows);
    emit changed();
}

void NodeGroups::refresh() {
    m_loading = true;
    emit stateChanged();
    m_api->get(QStringLiteral("/node-groups"), this, [this](const Reply &r) {
        m_loading = false;
        m_error = r.ok() ? QString() : errtext::forCode(r.code, r.message);
        if (r.ok()) applyList(r.json().array());
        emit stateChanged();
    });
}

QString NodeGroups::formError(const QVariantMap &form) const {
    const QString name = form.value("name").toString().trimmed();
    if (name.isEmpty()) return QStringLiteral("给组起个名字");
    if (name.toUtf8().size() > 64) return QStringLiteral("名字最多 64 字节");
    if (name.contains(',')) return QStringLiteral("名字不能有逗号");
    if (kBuiltins.contains(name.toUpper())) return QStringLiteral("不能用内置名字 ") + name;
    if (!kTypes.contains(form.value("type").toString())) return QStringLiteral("选一种类型");
    const QStringList proxies = form.value("proxies").toStringList();
    if (proxies.isEmpty()) return QStringLiteral("至少选一个节点");
    if (proxies.size() > 10000) return QStringLiteral("最多 10000 个成员");
    if (proxies.contains(name)) return QStringLiteral("组不能包含自己");
    const int interval = form.value("interval", 300).toInt();
    if (interval < 10 || interval > 86400) return QStringLiteral("测速间隔 10 到 86400 秒");
    return {};
}

QVariantMap NodeGroups::formOf(const QString &name) const {
    const int row = m_rows->rowOf(name);
    if (row < 0)
        return {{"name", QString()}, {"type", "url-test"}, {"proxies", QStringList()},
                {"interval", 300},   {"tolerance", 50},    {"strategy", "consistent-hashing"},
                {"editing", false}};
    QVariantMap f = m_rows->at(row);
    f.insert("editing", true);
    if (f.value("interval").toInt() <= 0) f.insert("interval", 300);
    return f;
}

QJsonObject NodeGroups::bodyOf(const QVariantMap &form) {
    const QString type = form.value("type").toString();
    QJsonObject body{{"type", type},
                     {"proxies", QJsonArray::fromStringList(form.value("proxies").toStringList())},
                     {"interval", form.value("interval", 300).toInt()}};
    if (type == QLatin1String("url-test")) body.insert("tolerance", form.value("tolerance", 0).toInt());
    if (type == QLatin1String("load-balance"))
        body.insert("strategy", form.value("strategy").toString().isEmpty() ? QStringLiteral("consistent-hashing")
                                                                            : form.value("strategy").toString());
    if (!form.value("url").toString().isEmpty()) body.insert("url", form.value("url").toString());
    return body;
}

QString NodeGroups::failureText(const Reply &r) {
    if (r.code == QLatin1String("group_referenced")) {
        const QJsonObject e = r.json().object().value("error").toObject();
        QStringList names;
        for (const auto &v : e.value("references").toArray()) {
            if (names.size() == 3) break;
            names << v.toObject().value("name").toString();
        }
        const int total = e.value("total").toInt(int(names.size()));
        return QStringLiteral("还有 %1 处在用这个组: %2%3, 先把它们改到别处")
            .arg(total)
            .arg(names.join(QStringLiteral(", ")))
            .arg(total > names.size() ? QStringLiteral(" 等") : QString());
    }
    if (r.code == QLatin1String("name_conflict")) return QStringLiteral("这个名字已被订阅里的组或节点占用, 换一个");
    return errtext::forCode(r.code, r.message);
}

void NodeGroups::save(const QVariantMap &form) {
    const QString err = formError(form);
    if (!err.isEmpty()) return emit saved(false, err);
    const QString name = form.value("name").toString().trimmed();
    m_api->sendJson("PUT", "/node-groups/" + ApiClient::seg(name), QJsonDocument(bodyOf(form)), this,
                    [this](const Reply &r) {
                        emit saved(r.ok(), r.ok() ? QString() : failureText(r));
                        refresh();
                    });
}

void NodeGroups::remove(const QString &name) {
    m_api->del("/node-groups/" + ApiClient::seg(name), this, [this](const Reply &r) {
        emit removed(r.ok(), r.ok() ? QString() : failureText(r));
        refresh();
    });
}

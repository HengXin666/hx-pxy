#include "core/node_board.h"

#include <QDateTime>
#include <QHash>
#include <QJsonDocument>
#include <QUrlQuery>
#include <utility>

#include "api/api_client.h"
#include "core/backend.h"
#include "core/error_text.h"
#include "core/format.h"

namespace {
constexpr int kPollMs = 5000;
const QStringList kFilterKeys = {"q", "region", "type", "state", "tag", "group", "consumer", "inUse", "sort"};

QString joined(const QJsonArray &values, int limit = 4) {
    QStringList out;
    for (const auto &v : values) {
        if (out.size() == limit) break;
        out << v.toString();
    }
    return out.join(QStringLiteral(" · "));
}

QString traffic(const QJsonObject &counter) {
    return fmt::bytes(counter.value("up").toInteger() + counter.value("down").toInteger());
}

qint64 rateOf(const QJsonObject &o) {
    const QJsonObject rate = o.value("rate").toObject();
    return rate.value("up").toInteger() + rate.value("down").toInteger();
}

QString ago(qint64 seconds) {
    if (seconds < 60) return QStringLiteral("刚刚");
    return fmt::duration(seconds) + QStringLiteral("前");
}
}  // namespace

/*
节点看板: 只在页面打开时每 5 秒拉一页, 筛选分页在守护进程, 批量按名字或整个筛选
.agents/notes/implemented/feature/2026-12-30-node-board.md
*/
NodeBoard::NodeBoard(QObject *parent) : QObject(parent) {
    m_poll.setInterval(kPollMs);
    connect(&m_poll, &QTimer::timeout, this, [this] { load(true); });
}

NodeBoard::~NodeBoard() = default;

void NodeBoard::setBackend(QObject *backend) {
    if (m_backend == backend) return;
    m_backend = backend;
    auto *b = qobject_cast<Backend *>(backend);
    m_api = b ? b->apiClient() : nullptr;
    emit changed();
    if (m_active) refresh();
}

void NodeBoard::setActive(bool active) {
    if (m_active == active) return;
    m_active = active;
    if (active) {
        m_poll.start();
        refresh();
    } else {
        m_poll.stop();
    }
    emit changed();
}

void NodeBoard::setTab(const QString &tab) {
    if (m_tab == tab) return;
    m_tab = tab;
    emit changed();
    if (m_active) refresh();
}

QString NodeBoard::kindIcon(const QString &kind) {
    if (kind == QLatin1String("app")) return QStringLiteral("monitor");
    if (kind == QLatin1String("agent")) return QStringLiteral("sparkles");
    if (kind == QLatin1String("service")) return QStringLiteral("send");
    if (kind == QLatin1String("device")) return QStringLiteral("wifi");
    return QStringLiteral("house");
}

QString NodeBoard::kindLabel(const QString &kind) {
    if (kind == QLatin1String("app")) return QStringLiteral("桌面程序");
    if (kind == QLatin1String("agent")) return QStringLiteral("Agent");
    if (kind == QLatin1String("service")) return QStringLiteral("代理服务");
    if (kind == QLatin1String("device")) return QStringLiteral("局域网设备");
    return QStringLiteral("本机");
}

QString NodeBoard::protocolLabel(const QString &type) {
    static const QHash<QString, QString> names = {
        {"vless", "VLESS"},         {"vmess", "VMess"},       {"trojan", "Trojan"},       {"shadowsocks", "SS"},
        {"ss", "SS"},               {"ssr", "SSR"},           {"shadowsocksr", "SSR"},    {"hysteria", "Hysteria"},
        {"hysteria2", "Hysteria2"}, {"tuic", "TUIC"},         {"wireguard", "WireGuard"}, {"anytls", "AnyTLS"},
        {"http", "HTTP"},           {"socks5", "SOCKS5"},     {"snell", "Snell"},         {"ssh", "SSH"},
        {"mieru", "Mieru"},         {"direct", "直连"}};
    const QString key = type.toLower();
    return names.value(key, type.isEmpty() ? QStringLiteral("未知") : type);
}

QString NodeBoard::stateLabel(const QString &state) {
    if (state == QLatin1String("alive")) return QStringLiteral("可用");
    if (state == QLatin1String("dead")) return QStringLiteral("不通");
    if (state == QLatin1String("disabled")) return QStringLiteral("已停用");
    return QStringLiteral("未测");
}

QString NodeBoard::stateTone(const QString &state) {
    if (state == QLatin1String("alive")) return QStringLiteral("success");
    if (state == QLatin1String("dead")) return QStringLiteral("danger");
    return QStringLiteral("neutral");
}

QString NodeBoard::groupTypeLabel(const QString &type) {
    const QString t = type.toLower();
    if (t == QLatin1String("select") || t == QLatin1String("selector")) return QStringLiteral("手动选择");
    if (t == QLatin1String("url-test") || t == QLatin1String("urltest")) return QStringLiteral("自动测速");
    if (t == QLatin1String("fallback")) return QStringLiteral("故障转移");
    if (t == QLatin1String("load-balance") || t == QLatin1String("loadbalance")) return QStringLiteral("负载均衡");
    if (t == QLatin1String("relay")) return QStringLiteral("链式");
    return type;
}

QString NodeBoard::actionText(const QString &action, int changed, const QString &arg) {
    const QString n = QString::number(changed);
    if (action == QLatin1String("tag")) return QStringLiteral("%1 个节点加上「%2」").arg(n, arg);
    if (action == QLatin1String("untag")) return QStringLiteral("%1 个节点去掉「%2」").arg(n, arg);
    if (action == QLatin1String("disable")) return QStringLiteral("已停用 %1 个节点, 可在 订阅 → 增强 撤销").arg(n);
    if (action == QLatin1String("enable")) return QStringLiteral("已启用 %1 个节点").arg(n);
    if (action == QLatin1String("group")) return QStringLiteral("%1 个节点加入「%2」").arg(n, arg);
    return QStringLiteral("已处理 %1 个节点").arg(n);
}

QVariantMap NodeBoard::consumerChip(const QString &key, const QJsonObject &consumers) {
    const QJsonObject c = consumers.value(key).toObject();
    const QString kind = c.value("kind").toString(key.section(QLatin1Char(':'), 0, 0));
    QString label = c.value("label").toString();
    if (label.isEmpty()) label = key.section(QLatin1Char(':'), 1);
    return {{"key", key},
            {"kind", kind},
            {"kindLabel", kindLabel(kind)},
            {"iconName", kindIcon(kind)},
            {"brand", c.value("icon").toString()},  // the .desktop icon name; BrandIcon matches it or the label
            {"label", label},
            {"process", c.value("process").toString()},
            {"user", c.value("user").toString()}};
}

QVariantMap NodeBoard::nodeRow(const QJsonObject &n, const QJsonObject &consumers, const QJsonArray &regions) {
    const QString region = n.value("region").toString();
    QString regionName;
    for (const auto &f : regions) {
        if (f.toObject().value("key").toString() == region) regionName = f.toObject().value("label").toString();
    }
    QVariantList chips;
    QSet<QString> seen;
    for (const char *field : {"consumers", "recent"}) {
        for (const auto &k : n.value(QLatin1String(field)).toArray()) {
            const QString key = k.toString();
            if (seen.contains(key) || chips.size() == 6) continue;
            seen.insert(key);
            QVariantMap chip = consumerChip(key, consumers);
            chip.insert("live", QLatin1String(field) == QLatin1String("consumers"));
            chips << chip;
        }
    }
    QStringList tags;
    for (const auto &t : n.value("tags").toArray()) tags << t.toString();
    const QJsonObject ip = n.value("ip").toObject();
    QStringList ipTags;
    for (const auto &t : ip.value("tags").toArray()) ipTags << t.toString();
    const QString state = n.value("state").toString();
    const int delay = n.value("delay").toInt();
    QString tested;
    const QDateTime at = QDateTime::fromString(n.value("testedAt").toString(), Qt::ISODate);
    if (at.isValid()) tested = ago(qMax<qint64>(0, at.secsTo(QDateTime::currentDateTimeUtc())));
    const int groupCount = n.value("groupCount").toInt();
    QString groupText = joined(n.value("groups").toArray(), 2);
    if (groupCount > 2) groupText += QStringLiteral(" 等 %1 个").arg(groupCount);
    return {{"name", n.value("name").toString()},
            {"type", n.value("type").toString()},
            {"protocol", protocolLabel(n.value("type").toString())},
            {"region", region},
            {"regionName", region.isEmpty() ? QStringLiteral("未知") : regionName.isEmpty() ? region : regionName},
            {"state", state},
            {"stateLabel", stateLabel(state)},
            {"stateTone", stateTone(state)},
            {"delay", state == QLatin1String("alive") ? delay : 0},
            {"tested", tested},
            {"groupText", groupText},
            {"groupCount", groupCount},
            {"tags", tags},
            {"ipGrade", ip.value("grade").toString()},
            {"ipTags", ipTags},
            {"connections", n.value("connections").toInt()},
            {"rateText", rateOf(n) > 0 ? fmt::speed(rateOf(n)) : QString()},
            {"bytesText", traffic(n.value("bytes").toObject())},
            {"consumers", chips},
            {"selected", false}};
}

QVariantMap NodeBoard::groupRow(const QJsonObject &g, const QJsonObject &consumers) {
    const QJsonObject h = g.value("health").toObject();
    QVariantList chips;
    const QJsonArray keys = g.value("consumers").toArray().isEmpty() ? g.value("recent").toArray() : g.value("consumers").toArray();
    for (const auto &k : keys) {
        if (chips.size() == 5) break;
        chips << consumerChip(k.toString(), consumers);
    }
    const int alive = h.value("alive").toInt(), dead = h.value("dead").toInt();
    return {{"name", g.value("name").toString()},
            {"typeLabel", groupTypeLabel(g.value("type").toString())},
            {"now", g.value("now").toString()},
            {"icon", g.value("icon").toString()},
            {"hidden", g.value("hidden").toBool()},
            {"size", h.value("size").toInt()},
            {"alive", alive},
            {"dead", dead},
            {"untested", h.value("untested").toInt()},
            {"aliveRatio", alive + dead > 0 ? double(alive) / (alive + dead) : 0.0},
            {"p50", h.value("p50").toInt()},
            {"p90", h.value("p90").toInt()},
            {"connections", g.value("connections").toInt()},
            {"rateText", rateOf(g) > 0 ? fmt::speed(rateOf(g)) : QString()},
            {"bytesText", traffic(g.value("bytes").toObject())},
            {"consumers", chips},
            {"consumerCount", int(keys.size())}};
}

QVariantMap NodeBoard::subscriptionView(const QJsonObject &p, qint64 nowSecs) {
    if (p.isEmpty()) return {};
    const QDateTime updated = QDateTime::fromString(p.value("updatedAt").toString(), Qt::ISODate);
    const QDateTime next = QDateTime::fromString(p.value("nextUpdateAt").toString(), Qt::ISODate);
    const int minutes = p.value("autoUpdateMinutes").toInt();
    QString updatedText = updated.isValid() ? ago(qMax<qint64>(0, nowSecs - updated.toSecsSinceEpoch())) : QStringLiteral("从未");
    QString nextText = QStringLiteral("自动更新已关");
    if (minutes > 0 && next.isValid()) {
        const qint64 in = next.toSecsSinceEpoch() - nowSecs;
        nextText = in > 0 ? fmt::duration(in) + QStringLiteral("后自动更新") : QStringLiteral("等待自动更新");
    }
    const QJsonObject usage = p.value("usage").toObject();
    QString usageText;
    if (!usage.isEmpty()) {
        const qint64 used = usage.value("upload").toInteger() + usage.value("download").toInteger();
        usageText = fmt::bytes(used);
        if (usage.value("total").toInteger() > 0) usageText += QStringLiteral(" / ") + fmt::bytes(usage.value("total").toInteger());
    }
    return {{"id", p.value("id").toString()},
            {"name", p.value("name").toString()},
            {"local", p.value("type").toString() != QLatin1String("remote")},
            {"updatedText", updatedText},
            {"nextText", nextText},
            {"usageText", usageText},
            {"lastError", p.value("lastError").toString()}};
}

QVariantMap NodeBoard::consumerRow(const QJsonObject &c) {
    QVariantMap row = consumerChip(c.value("key").toString(), QJsonObject{{c.value("key").toString(), c}});
    row.insert("connections", c.value("connections").toInt());
    row.insert("rateText", rateOf(c) > 0 ? fmt::speed(rateOf(c)) : QString());
    row.insert("bytesText", traffic(c.value("bytes").toObject()));
    row.insert("groupText", joined(c.value("groups").toArray()));
    row.insert("nodeText", joined(c.value("nodes").toArray(), 3));
    row.insert("nodeCount", int(c.value("nodes").toArray().size()));
    return row;
}

QVariantMap NodeBoard::facetsView(const QJsonObject &f) {
    auto list = [&](const char *key) {
        QVariantList out;
        for (const auto &v : f.value(QLatin1String(key)).toArray()) {
            const QJsonObject o = v.toObject();
            const QString k = o.value("key").toString();
            QString label = o.value("label").toString();
            if (label.isEmpty()) {
                if (QLatin1String(key) == QLatin1String("types")) label = protocolLabel(k);
                else if (QLatin1String(key) == QLatin1String("states")) label = stateLabel(k);
                else label = k;
            }
            out << QVariantMap{{"key", k}, {"label", label}, {"count", o.value("count").toInt()}};
        }
        return out;
    };
    return {{"regions", list("regions")}, {"types", list("types")}, {"states", list("states")}, {"tags", list("tags")},
            {"inUse", f.value("inUse").toInt()}};
}

QString NodeBoard::nodesPath(const QVariantMap &filter, int offset, int limit) {
    QUrlQuery q;
    for (const QString &key : kFilterKeys) {
        const QVariant v = filter.value(key);
        if (key == QLatin1String("inUse")) {
            if (v.toBool()) q.addQueryItem(key, QStringLiteral("1"));
        } else if (!v.toString().isEmpty()) {
            q.addQueryItem(key, v.toString());
        }
    }
    q.addQueryItem(QStringLiteral("offset"), QString::number(offset));
    q.addQueryItem(QStringLiteral("limit"), QString::number(limit));
    return QStringLiteral("/board/nodes?") + q.toString(QUrl::FullyEncoded);
}

QVariantList NodeBoard::nodes() const {
    QVariantList out;
    out.reserve(m_rows.size());
    for (QVariantMap row : m_rows) {
        row.insert("selected", m_allMatched || m_selected.contains(row.value("name").toString()));
        out << row;
    }
    return out;
}

void NodeBoard::applyNodes(const QJsonObject &page) {
    const QJsonObject consumers = page.value("consumers").toObject();
    const QJsonObject facets = page.value("facets").toObject();
    const QJsonArray regions = facets.value("regions").toArray();
    m_rows.clear();
    for (const auto &n : page.value("items").toArray()) m_rows << nodeRow(n.toObject(), consumers, regions);
    m_total = page.value("total").toInt();
    m_matched = page.value("matched").toInt();
    m_offset = page.value("offset").toInt();
    m_facets = facetsView(facets);
    m_loading = false;
    m_error.clear();
    emit changed();
}

void NodeBoard::applyGroups(const QJsonObject &view) {
    const QJsonObject consumers = view.value("consumers").toObject();
    m_groups.clear();
    for (const auto &g : view.value("groups").toArray()) {
        if (g.toObject().value("name").toString() == QLatin1String("GLOBAL")) continue;
        m_groups << groupRow(g.toObject(), consumers);
    }
    m_subscription = subscriptionView(view.value("subscription").toObject(), QDateTime::currentSecsSinceEpoch());
    m_loading = false;
    m_error.clear();
    emit changed();
}

void NodeBoard::applyUsage(const QJsonObject &view) {
    m_consumers.clear();
    for (const auto &c : view.value("consumers").toArray()) {
        if (c.toObject().value("key").toString() == QLatin1String("~other")) continue;
        m_consumers << consumerRow(c.toObject());
    }
    m_loading = false;
    m_error.clear();
    emit changed();
}

void NodeBoard::fail(const QString &code, const QString &message) {
    m_loading = false;
    m_error = errtext::forCode(code, message);
    emit changed();
}

void NodeBoard::load(bool quiet) {
    if (!m_api || (quiet && m_inFlight)) return;
    if (!quiet && m_rows.isEmpty() && m_groups.isEmpty() && m_consumers.isEmpty()) {
        m_loading = true;
        emit changed();
    }
    m_inFlight = true;
    const int seq = ++m_seq;
    const QString tab = m_tab;
    QString path = tab == QLatin1String("groups")      ? QStringLiteral("/board/groups")
                   : tab == QLatin1String("consumers") ? QStringLiteral("/usage")
                                                       : nodesPath(m_filter, m_offset, kPageSize);
    m_api->get(path, this, [this, tab, seq](const api::Reply &r) {
        if (seq != m_seq) return;  // a newer read (filter, page or tab change) replaced this one
        m_inFlight = false;
        if (!r.ok()) {
            fail(r.code, r.message);
            return;
        }
        const QJsonObject o = r.json().object();
        if (tab == QLatin1String("groups")) applyGroups(o);
        else if (tab == QLatin1String("consumers")) applyUsage(o);
        else applyNodes(o);
    });
}

void NodeBoard::refresh() {
    load(false);
}

void NodeBoard::setFilter(const QString &key, const QVariant &value) {
    if (!kFilterKeys.contains(key)) return;
    const bool empty = key == QLatin1String("inUse") ? !value.toBool() : value.toString().isEmpty();
    if (empty) m_filter.remove(key);
    else m_filter.insert(key, value);
    if (key != QLatin1String("sort")) m_allMatched = false;
    m_offset = 0;
    emit changed();
    refresh();
}

void NodeBoard::clearFilter() {
    m_filter.clear();
    m_offset = 0;
    m_allMatched = false;
    emit changed();
    refresh();
}

void NodeBoard::nextPage() {
    if (m_offset + kPageSize >= m_matched) return;
    m_offset += kPageSize;
    refresh();
}

void NodeBoard::prevPage() {
    if (m_offset == 0) return;
    m_offset = qMax(0, m_offset - kPageSize);
    refresh();
}

void NodeBoard::toggle(const QString &name) {
    if (m_allMatched) {  // leaving select-all keeps the page as an explicit selection minus this one
        m_allMatched = false;
        for (const auto &row : m_rows) m_selected.insert(row.value("name").toString());
    }
    if (m_selected.contains(name)) m_selected.remove(name);
    else m_selected.insert(name);
    emit changed();
}

void NodeBoard::selectPage() {
    for (const auto &row : m_rows) m_selected.insert(row.value("name").toString());
    emit changed();
}

void NodeBoard::selectAllMatched() {
    m_allMatched = true;
    m_selected.clear();
    emit changed();
}

void NodeBoard::clearSelection() {
    m_allMatched = false;
    m_selected.clear();
    emit changed();
}

void NodeBoard::showConsumer(const QString &key) {
    m_filter = {{"consumer", key}};
    m_offset = 0;
    m_allMatched = false;
    m_tab = QStringLiteral("nodes");
    emit changed();
    refresh();
}

void NodeBoard::batch(const QString &action, const QString &arg) {
    if (!m_api || m_busy || selectedCount() == 0) return;
    QJsonObject body{{"action", action}};
    if (action == QLatin1String("tag") || action == QLatin1String("untag")) body.insert("tag", arg);
    if (action == QLatin1String("group")) body.insert("group", arg);
    if (m_allMatched) {
        QJsonObject filter;
        for (auto it = m_filter.cbegin(); it != m_filter.cend(); ++it)
            if (it.key() != QLatin1String("sort")) filter.insert(it.key(), QJsonValue::fromVariant(it.value()));
        body.insert("filter", filter);
    } else {
        QJsonArray names;
        for (const QString &n : std::as_const(m_selected)) names << n;
        body.insert("names", names);
    }
    m_busy = true;
    m_error.clear();
    emit changed();
    m_api->sendJson("POST", QStringLiteral("/board/batch"), QJsonDocument(body), this, [this, action, arg](const api::Reply &r) {
        m_busy = false;
        if (!r.ok()) {
            fail(r.code, r.message);
            return;
        }
        m_selected.clear();
        m_allMatched = false;
        emit changed();
        emit batchDone(actionText(action, r.json().object().value("changed").toInt(), arg));
        refresh();
    });
}

#include <QDateTime>
#include <QHash>
#include <QJsonArray>
#include <QSet>
#include <utility>

#include "core/format.h"
#include "core/node_board.h"
#include "core/node_speed.h"

// NodeBoard's pure JSON → QML shapes: labels, node, group, subscription and consumer rows, and the flow graph.

namespace {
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

QVariantList numbers(const QJsonArray &values) {
    QVariantList out;
    out.reserve(values.size());
    for (const auto &v : values) out << v.toDouble();
    return out;
}

QStringList strings(const QJsonArray &values, int limit = 1 << 20) {
    QStringList out;
    for (const auto &v : values) {
        if (out.size() == limit) break;
        out << v.toString();
    }
    return out;
}

QString ago(qint64 seconds) {
    if (seconds < 60) return QStringLiteral("刚刚");
    return fmt::duration(seconds) + QStringLiteral("前");
}
}  // namespace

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

QString NodeBoard::bandLabel(const QString &band) {
    if (band == QLatin1String("native-residential")) return QStringLiteral("原生住宅");
    if (band == QLatin1String("clean")) return QStringLiteral("干净");
    if (band == QLatin1String("fair")) return QStringLiteral("一般");
    if (band == QLatin1String("polluted")) return QStringLiteral("已污染");
    return QStringLiteral("未知");
}

QString NodeBoard::bandTone(const QString &band) {
    if (band == QLatin1String("native-residential")) return QStringLiteral("success");
    if (band == QLatin1String("clean")) return QStringLiteral("info");
    if (band == QLatin1String("fair")) return QStringLiteral("warning");
    if (band == QLatin1String("polluted")) return QStringLiteral("danger");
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
    const QString band = n.value("band").toString(QStringLiteral("unknown"));
    QVariantMap row{{"name", n.value("name").toString()},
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
                    {"exitCountry", n.value("exitCountry").toString()},
                    {"band", band},
                    {"bandLabel", bandLabel(band)},
                    {"bandTone", bandTone(band)},
                    {"ipTags", ipTags},
                    {"connections", n.value("connections").toInt()},
                    {"rateText", rateOf(n) > 0 ? fmt::speed(rateOf(n)) : QString()},
                    {"bytesText", traffic(n.value("bytes").toObject())},
                    {"consumers", chips},
                    {"selected", false}};
    row.insert(NodeSpeed::speedCell(n.value("speed"), QDateTime::currentSecsSinceEpoch()));  // 网速列 (#259)
    return row;
}

QVariantMap NodeBoard::groupRow(const QJsonObject &g, const QJsonObject &consumers) {
    const QJsonObject h = g.value("health").toObject();
    QVariantList chips;
    const QJsonArray keys = g.value("consumers").toArray().isEmpty() ? g.value("recent").toArray() : g.value("consumers").toArray();
    for (const auto &k : keys) {
        if (chips.size() == 5) break;
        chips << consumerChip(k.toString(), consumers);
    }
    const int alive = h.value("alive").toInt(), dead = h.value("dead").toInt(), untested = h.value("untested").toInt();
    const QVariantList segments{QVariantMap{{"label", QStringLiteral("可用")}, {"value", alive}, {"tone", QStringLiteral("success")}},
                                QVariantMap{{"label", QStringLiteral("不通")}, {"value", dead}, {"tone", QStringLiteral("danger")}},
                                QVariantMap{{"label", QStringLiteral("未测")}, {"value", untested}, {"tone", QStringLiteral("neutral")}}};
    return {{"name", g.value("name").toString()},
            {"typeLabel", groupTypeLabel(g.value("type").toString())},
            {"now", g.value("now").toString()},
            {"icon", g.value("icon").toString()},
            {"hidden", g.value("hidden").toBool()},
            {"size", h.value("size").toInt()},
            {"alive", alive},
            {"dead", dead},
            {"untested", untested},
            {"segments", segments},
            {"aliveRatio", alive + dead > 0 ? double(alive) / (alive + dead) : 0.0},
            {"spark", numbers(g.value("spark").toArray())},
            {"liveCount", int(g.value("consumers").toArray().size())},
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
    const QJsonObject change = p.value("lastChange").toObject();
    const QDateTime changedAt = QDateTime::fromString(change.value("at").toString(), Qt::ISODate);
    return {{"id", p.value("id").toString()},
            {"name", p.value("name").toString()},
            {"local", p.value("type").toString() != QLatin1String("remote")},
            {"hasChange", !change.isEmpty()},
            {"nodes", change.value("nodes").toInt()},
            {"added", change.value("added").toInt()},
            {"removed", change.value("removed").toInt()},
            {"addedNames", strings(change.value("addedNames").toArray())},
            {"removedNames", strings(change.value("removedNames").toArray())},
            {"changeText", changedAt.isValid() ? ago(qMax<qint64>(0, nowSecs - changedAt.toSecsSinceEpoch())) : QString()},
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
    row.insert("groups", strings(c.value("groups").toArray(), 6));
    row.insert("spark", numbers(c.value("spark").toArray()));
    row.insert("live", rateOf(c) > 0 || c.value("connections").toInt() > 0);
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
                else if (QLatin1String(key) == QLatin1String("bands")) label = bandLabel(k);
                else label = k;
            }
            out << QVariantMap{{"key", k}, {"label", label}, {"count", o.value("count").toInt()}};
        }
        return out;
    };
    return {{"regions", list("regions")},
            {"types", list("types")},
            {"states", list("states")},
            {"tags", list("tags")},
            {"exitCountries", list("exitCountries")},
            {"bands", list("bands")},
            {"grades", list("grades")},
            {"inUse", f.value("inUse").toInt()}};
}


QVariantMap NodeBoard::flowGraph(const QJsonArray &consumers, int maxConsumers) {
    // 使用者 → 代理组 → 节点: each live consumer's rate split over its routes by their connections; a route through a
    // nested group (hops group, group, node) is drawn from its outermost group to its node.
    QVariantList nodes, links;
    QHash<QString, double> linkValue;
    QStringList linkOrder;
    QSet<QString> groupsSeen, nodesSeen;
    auto link = [&](const QString &from, const QString &to, double v) {
        const QString key = from + QChar(0x1f) + to;
        if (!linkValue.contains(key)) linkOrder << key;
        linkValue[key] += v;
    };
    int shown = 0;
    for (const auto &item : consumers) {
        const QJsonObject c = item.toObject();
        const QJsonArray chains = c.value("chains").toArray();
        const double rate = double(rateOf(c));
        if (rate <= 0 || chains.isEmpty() || c.value("key").toString() == QLatin1String("~other")) continue;
        if (shown++ == maxConsumers) break;
        const QVariantMap chip = consumerChip(c.value("key").toString(), QJsonObject{{c.value("key").toString(), c}});
        const QString id = QStringLiteral("c:") + chip.value("key").toString();
        nodes << QVariantMap{{"id", id}, {"column", 0}, {"label", chip.value("label")}, {"sublabel", chip.value("kindLabel")},
                             {"icon", chip.value("iconName")}, {"brand", chip.value("brand")},
                             {"tone", chip.value("kind").toString() == QLatin1String("agent")     ? QStringLiteral("brand")
                                      : chip.value("kind").toString() == QLatin1String("service") ? QStringLiteral("info")
                                                                                     : QString()},
                             {"value", 0}};
        int total = 0;
        for (const auto &ch : chains) total += qMax(1, ch.toObject().value("connections").toInt());
        for (const auto &ch : chains) {
            const QJsonObject chain = ch.toObject();
            const QJsonArray hops = chain.value("hops").toArray();
            if (hops.size() < 2) continue;
            const QString group = hops.first().toString(), node = hops.last().toString();
            const double v = rate * qMax(1, chain.value("connections").toInt()) / total;
            if (!groupsSeen.contains(group)) {
                groupsSeen.insert(group);
                nodes << QVariantMap{{"id", QStringLiteral("g:") + group}, {"column", 1}, {"label", group},
                                     {"icon", QStringLiteral("layers")}, {"value", 0}};
            }
            if (!nodesSeen.contains(node)) {
                nodesSeen.insert(node);
                nodes << QVariantMap{{"id", QStringLiteral("n:") + node}, {"column", 2}, {"label", node},
                                     {"icon", QStringLiteral("server")}, {"tone", QStringLiteral("success")}, {"value", 0}};
            }
            link(id, QStringLiteral("g:") + group, v);
            link(QStringLiteral("g:") + group, QStringLiteral("n:") + node, v);
        }
    }
    for (const QString &key : std::as_const(linkOrder))
        links << QVariantMap{{"source", key.section(QChar(0x1f), 0, 0)}, {"target", key.section(QChar(0x1f), 1)},
                             {"value", linkValue.value(key)}};
    return {{"nodes", nodes}, {"links", links}};
}

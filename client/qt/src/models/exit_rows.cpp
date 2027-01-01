#include "models/exit_rows.h"

#include <QJsonArray>
#include <QSet>
#include <QUrl>

namespace exitrows {

namespace {
QStringList strings(const QJsonValue &v) {
    QStringList out;
    for (const auto &x : v.toArray()) out << x.toString();
    return out;
}

QStringList namesOf(const QStringList &ids, const Names &names) {
    QStringList out;
    for (const auto &id : ids) out << names.value(id, id);
    return out;
}

QString listText(const QStringList &items) {
    if (items.size() <= 2) return items.join(QStringLiteral(", "));
    return QStringLiteral("%1 等 %2 个").arg(items.mid(0, 2).join(QStringLiteral(", "))).arg(items.size());
}
}  // namespace

QStringList strategies() {
    return {"manual", "url-test", "fallback", "round-robin", "consistent-hashing", "sticky-sessions"};
}

QString strategyText(const QString &s) {
    static const QHash<QString, QString> t{{"manual", "手动选择"},          {"url-test", "自动测速"},
                                           {"fallback", "故障切换"},        {"round-robin", "轮询"},
                                           {"consistent-hashing", "按站点哈希"}, {"sticky-sessions", "会话粘滞"}};
    return t.value(s, s);
}

QString typeText(const QString &type) {
    if (type == "residential") return QStringLiteral("住宅");
    if (type == "subscription") return QStringLiteral("订阅");
    return QStringLiteral("自定义");
}

QVariantMap groupRow(const QJsonObject &g, const Names &subscriptions, const Names &groups) {
    const QJsonObject spec = g.value("source_spec").toObject();
    const QString strategy = g.value("strategy").toString();
    QStringList source;
    const QStringList subs = strings(spec.value("subscription_ids"));
    if (!subs.isEmpty()) source << QStringLiteral("订阅 ") + listText(namesOf(subs, subscriptions));
    const int nodes = int(spec.value("node_ids").toArray().size());
    if (nodes > 0) source << QStringLiteral("%1 个指定节点").arg(nodes);
    const QStringList regions = strings(spec.value("regions"));
    if (!regions.isEmpty()) source << QStringLiteral("地区 ") + regions.join('/');
    if (spec.value("limit").toInt() > 0) source << QStringLiteral("取前 %1").arg(spec.value("limit").toInt());
    if (spec.value("max_latency_ms").toInt() > 0)
        source << QStringLiteral("≤ %1 ms").arg(spec.value("max_latency_ms").toInt());
    if (spec.value("include_direct").toBool()) source << QStringLiteral("含 DIRECT");
    const QStringList memberGroups = strings(spec.value("group_ids"));
    const QString dialer = g.value("dialer_proxy_group_id").toString();

    QString check = QStringLiteral("不测速, 由你选择成员");
    if (strategy != QLatin1String("manual")) {
        const QString host = QUrl(spec.value("test_url").toString()).host();
        const int interval = spec.value("interval_seconds").toInt();
        check = QStringLiteral("每 %1 秒检测%2").arg(interval > 0 ? interval : 300)
                    .arg(host.isEmpty() ? QString() : QStringLiteral(" ") + host);
    }
    return {{"id", g.value("id").toString()},
            {"name", g.value("name").toString()},
            {"type", g.value("type").toString()},
            {"typeText", typeText(g.value("type").toString())},
            {"strategy", strategy},
            {"strategyText", strategyText(strategy)},
            {"enabled", g.value("enabled").toBool()},
            {"selectable", strategy == QLatin1String("manual")},
            {"sourceText", source.isEmpty() && memberGroups.isEmpty() ? QStringLiteral("没有成员来源") : source.join(QStringLiteral(" · "))},
            {"parallelText", memberGroups.isEmpty() ? QString() : QStringLiteral("并联 ") + listText(namesOf(memberGroups, groups))},
            {"chainText", dialer.isEmpty() ? QString() : QStringLiteral("串联 经 ") + groups.value(dialer, dialer)},
            {"checkText", check}};
}

QVariantMap membersPatch(const QJsonObject &view, const Names &labels) {
    const QStringList names = strings(view.value("members"));
    QVariantList members;
    for (const auto &n : names) members << QVariantMap{{"name", n}, {"label", labels.value(n, n)}};
    const QString now = view.value("now").toString();
    return {{"members", members},
            {"memberCount", view.contains("count") ? view.value("count").toInt() : int(names.size())},
            {"now", now},
            {"nowLabel", labels.value(now, now)}};
}

Names nodeLabels(const QJsonArray &nodes) {
    Names out;
    for (const auto &v : nodes) {
        const QJsonObject n = v.toObject();
        const QString fp = n.value("fingerprint").toString().trimmed();
        if (!fp.isEmpty()) out.insert(QStringLiteral("hx-node-") + fp.left(16), n.value("display_name").toString());
    }
    return out;
}

QJsonObject createBody(const QVariantMap &form) {
    QJsonArray subs, groups;
    for (const auto &v : form.value("subscriptionIds").toList()) subs << v.toString();
    for (const auto &v : form.value("groupIds").toList()) groups << v.toString();
    QJsonObject spec{{"node_ids", QJsonArray{}}, {"include_direct", false}};
    if (!subs.isEmpty()) spec.insert("subscription_ids", subs);
    if (!groups.isEmpty()) spec.insert("group_ids", groups);
    QString strategy = form.value("strategy").toString();
    if (!strategies().contains(strategy)) strategy = QStringLiteral("url-test");
    QJsonObject body{{"name", form.value("name").toString().trimmed()},
                     {"strategy", strategy},
                     {"enabled", true},
                     {"source_spec", spec}};
    const QString dialer = form.value("dialerId").toString();
    if (!dialer.isEmpty()) body.insert("dialer_proxy_group_id", dialer);
    return body;
}

QJsonObject enabledBody(const QJsonObject &g, bool enabled) {
    QJsonObject body{{"version", g.value("version")},
                     {"name", g.value("name")},
                     {"strategy", g.value("strategy")},
                     {"source_spec", g.value("source_spec")},
                     {"enabled", enabled},
                     {"empty_behavior", g.value("empty_behavior")}};
    if (g.contains("dialer_proxy_group_id")) body.insert("dialer_proxy_group_id", g.value("dialer_proxy_group_id"));
    if (g.contains("fallback_target_id")) body.insert("fallback_target_id", g.value("fallback_target_id"));
    return body;
}

QVariantMap aliasRow(const QJsonObject &set, const Names &groups) {
    const QJsonArray rules = set.value("rules").toArray();
    QStringList values;
    for (const auto &r : rules) values << r.toObject().value("value").toString();
    QStringList used;
    for (const auto &r : set.value("routes").toArray()) {
        const QJsonObject route = r.toObject();
        const QString group = groups.value(route.value("proxy_group_id").toString(), route.value("proxy_group_id").toString());
        const QJsonObject action = route.value("action").toObject();
        const QString type = action.value("type").toString();
        const QString to = type == QLatin1String("direct") ? QStringLiteral("直连")
                         : type == QLatin1String("reject") ? QStringLiteral("阻断")
                         : groups.value(action.value("proxy_group_id").toString(), action.value("proxy_group_id").toString());
        used << QStringLiteral("%1 → %2").arg(group, to);
    }
    return {{"id", set.value("id").toString()},
            {"name", set.value("name").toString()},
            {"enabled", set.value("enabled").toBool()},
            {"priority", set.value("priority").toInt()},
            {"ruleCount", int(rules.size())},
            {"matchText", listText(values)},
            {"usedBy", used.isEmpty() ? QStringLiteral("没有代理组引用") : used.join(QStringLiteral(" · "))}};
}

QVariantMap interfaceRow(const QJsonObject &iface, const QString &bound) {
    const QString name = iface.value("name").toString();
    const QString kind = iface.value("kind").toString();
    return {{"id", name},
            {"name", name},
            {"kind", kind},
            {"kindText", kind == QLatin1String("tun") ? QStringLiteral("TUN") : kind == QLatin1String("docker") ? QStringLiteral("Docker") : QStringLiteral("物理")},
            {"up", iface.value("up").toBool()},
            {"addresses", strings(iface.value("addresses")).join(QStringLiteral(", "))},
            {"bound", !bound.isEmpty() && name == bound}};
}

bool clashesWithProfile(const QString &name, const QStringList &profileNames, const QStringList &ownNames) {
    const QString n = name.trimmed();
    return !n.isEmpty() && profileNames.contains(n) && !ownNames.contains(n);
}

}  // namespace exitrows

namespace exitrows {

QString consumerLabel(const relayusage::Consumer &c) {
    if (!c.process.isEmpty()) return c.process;
    if (!c.processPath.isEmpty()) return c.processPath.section(QLatin1Char('/'), -1).section(QLatin1Char('\\'), -1);
    if (!c.sourceIp.isEmpty()) return QStringLiteral("局域网 ") + c.sourceIp;
    return QStringLiteral("未知程序");
}

/*
出口组谁在用: 指向组的监听器 + 守护进程记下的拨入程序, 每个入口一段, 最多列 6 个程序
.agents/notes/implemented/feature/2027-01-01-egress-consumers.md
*/
QVariantMap usersPatch(const QString &groupId, const QJsonArray &listeners, const relayusage::Entries &usage, bool usageKnown) {
    constexpr int kMaxPrograms = 6;
    constexpr int kMaxEntrances = 3;
    QStringList entrances, parts;
    QSet<QString> everyone;
    int shown = 0, hidden = 0;
    for (const auto &v : listeners) {
        const QJsonObject l = v.toObject();
        if (l.value("shared_inbound_aggregate").toBool() || l.value("proxy_group_id").toString() != groupId) continue;
        const QString name = l.value("name").toString();
        entrances << name;
        if (!usageKnown) continue;
        QStringList programs;
        for (const auto &c : usage.value(l.value("id").toString()).consumers) {
            const QString label = consumerLabel(c);
            everyone.insert(label);
            if (programs.contains(label)) continue;
            if (shown >= kMaxPrograms) {
                ++hidden;
                continue;
            }
            programs << label;
            ++shown;
        }
        // a service named "美国落地入口" reads "经 美国落地入口", not "经 美国落地入口 入口"
        const QString via = name.endsWith(QStringLiteral("入口")) ? name : name + QStringLiteral(" 入口");
        if (!programs.isEmpty()) parts << programs.join(QStringLiteral(" · ")) + QStringLiteral(" (经 %1)").arg(via);
    }
    const auto patch = [&everyone](const QString &text) {
        return QVariantMap{{"usersText", text}, {"userCount", int(everyone.size())}};
    };
    if (entrances.isEmpty()) return patch(QStringLiteral("没有代理服务用它"));
    if (!parts.isEmpty())
        return patch(QStringLiteral("谁在用: ") + parts.join(QStringLiteral("; ")) +
                     (hidden > 0 ? QStringLiteral(" · 还有 %1 个").arg(hidden) : QString()));
    QString list = QStringList(entrances.mid(0, kMaxEntrances)).join(QStringLiteral(" · "));
    if (entrances.size() > kMaxEntrances) list += QStringLiteral(" 等 %1 个").arg(entrances.size());
    if (!usageKnown) return patch(QStringLiteral("入口: ") + list);
    return patch(QStringLiteral("谁在用: 守护进程启动后还没有连接 · 入口 ") + list);
}

}  // namespace exitrows

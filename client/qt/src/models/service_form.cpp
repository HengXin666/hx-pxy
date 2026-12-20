#include "models/service_form.h"

#include <QSet>
#include <QUuid>

namespace serviceform {

namespace {
QString str(const QVariantMap &f, const char *key) { return f.value(QLatin1String(key)).toString().trimmed(); }
QStringList list(const QVariantMap &f, const char *key) { return f.value(QLatin1String(key)).toStringList(); }

QJsonArray strings(const QStringList &l) {
    QJsonArray a;
    for (const auto &s : l) a << s;
    return a;
}

QStringList fromJson(const QJsonValue &v) {
    QStringList out;
    for (const auto &s : v.toArray()) out << s.toString();
    return out;
}

bool loopback(const QString &a) {
    return a == QLatin1String("127.0.0.1") || a == QLatin1String("::1") || a == QLatin1String("localhost");
}

// A shared-inbound username has to be unique in its family, so the default is random like the password.
QString randomUser() { return QStringLiteral("hx-") + QUuid::createUuid().toString(QUuid::WithoutBraces).left(8); }
QString randomSecret() { return QUuid::createUuid().toString(QUuid::WithoutBraces); }

QString effectiveStrategy(const QVariantMap &f, const QString &shape) {
    const QStringList allowed = shapeInfo(shape).value("strategies").toStringList();
    const QString s = str(f, "strategy");
    return allowed.contains(s) ? s : allowed.value(0, QStringLiteral("manual"));
}

QJsonObject listenerBase(const QVariantMap &f) {
    const QString kind = str(f, "kind");
    const bool adv = isAdvanced(kind);
    QJsonObject l{{"name", str(f, "name") + QStringLiteral(" 入口")}, {"kind", kind}, {"bind_address", boundAddress(f)},
                  {"port", port(f)}};
    if (adv) l.insert("transport", QJsonObject{{"type", "ws"}, {"ws_path", str(f, "wsPath")}});
    if (!str(f, "publicHost").isEmpty())
        l.insert("public_endpoint", QJsonObject{{"host", str(f, "publicHost")}, {"port", publicPort(f)},
                                                {"tls", adv || f.value("publicTls").toBool()}});
    return l;
}
}  // namespace

QString shapeFor(const QStringList &subs, const QStringList &nodeIds, bool direct, const Classes &classes) {
    if (direct) return QStringLiteral("direct");
    QSet<QString> seen;
    for (const auto &id : subs) {
        const QString c = classes.value(id);
        if (!c.isEmpty()) seen.insert(c);
    }
    if (seen.size() > 1) return QStringLiteral("mixed");
    if (seen.size() == 1) return *seen.begin();
    return nodeIds.isEmpty() ? QStringLiteral("pool") : QStringLiteral("manual");
}

QVariantMap shapeInfo(const QString &shape) {
    auto make = [&](const char *label, const char *detail, bool limit, bool regions, bool latency, QStringList strategies) {
        return QVariantMap{{"shape", shape}, {"label", QString::fromUtf8(label)}, {"detail", QString::fromUtf8(detail)},
                           {"limit", limit}, {"regions", regions}, {"maxLatency", latency}, {"strategies", strategies}};
    };
    if (shape == QLatin1String("direct")) return make("服务器直连", "不经过任何节点, 使用本机网络出口", false, false, false, {"manual"});
    if (shape == QLatin1String("pinned")) return make("指定节点", "出口钉死在单个节点上, 不随测速漂移", false, false, false, {"manual"});
    if (shape == QLatin1String("manual"))
        return make("固定节点组", "成员是手工列出的一批节点, 仍按策略在其中选择", false, false, false,
                    {"url-test", "fallback", "round-robin", "manual"});
    if (shape == QLatin1String("pool"))
        return make("代理池", "成员是消耗品: 活着就用, 失效即弃", true, false, false, {"url-test", "round-robin", "fallback"});
    if (shape == QLatin1String("residential"))
        return make("住宅出口", "少量不可替代的出口, 坏了要人修", true, false, true, {"manual", "fallback", "url-test"});
    if (shape == QLatin1String("subscription"))
        return make("订阅节点", "按地区 / 延迟从订阅里挑可用成员", true, true, true,
                    {"url-test", "fallback", "round-robin", "consistent-hashing", "sticky-sessions", "manual"});
    return make("混合来源", "同时引用多类来源, 按最保守的一类处理", true, false, false, {"url-test", "fallback", "round-robin", "manual"});
}

QString formShape(const QVariantMap &f, const Classes &classes) {
    const QString mode = str(f, "sourceMode");
    if (mode == QLatin1String("pinned") || f.value("pinned").toBool()) return QStringLiteral("pinned");
    if (mode == QLatin1String("residential")) return QStringLiteral("residential");
    const bool rule = mode == QLatin1String("rule");
    return shapeFor(rule ? list(f, "subscriptionIds") : QStringList{}, mode == QLatin1String("manual") ? list(f, "nodeIds") : QStringList{},
                    mode == QLatin1String("direct"), classes);
}

QString strategyText(const QString &s) {
    if (s == QLatin1String("url-test")) return QStringLiteral("自动测速");
    if (s == QLatin1String("fallback")) return QStringLiteral("故障切换");
    if (s == QLatin1String("round-robin")) return QStringLiteral("轮询");
    if (s == QLatin1String("consistent-hashing")) return QStringLiteral("按站点哈希");
    if (s == QLatin1String("sticky-sessions")) return QStringLiteral("会话粘滞");
    if (s == QLatin1String("manual")) return QStringLiteral("手动选择");
    return s;
}

bool matchesRegion(const QString &name, const QString &region) {
    static const QHash<QString, QStringList> aliases{
        {"jp", {"jp", "japan", "日本", "东京", "大阪", "tokyo", "osaka"}},
        {"hk", {"hk", "香港", "hong kong"}},
        {"tw", {"tw", "台湾", "台灣", "taipei"}},
        {"sg", {"sg", "新加坡", "singapore"}},
        {"us", {"us", "美国", "usa", "los angeles"}},
        {"kr", {"kr", "韩国", "korea", "seoul"}}};
    const QString lower = name.toLower();
    for (const auto &a : aliases.value(region, {region}))
        if (lower.contains(a)) return true;
    return false;
}

int estimate(const QVariantMap &f, const QJsonArray &nodes, const Classes &classes) {
    const QString mode = str(f, "sourceMode");
    if (mode == QLatin1String("direct")) return 1;
    if (mode == QLatin1String("pinned")) return str(f, "pinnedNode").isEmpty() ? 0 : 1;
    if (mode == QLatin1String("manual")) return int(list(f, "nodeIds").size());
    if (mode != QLatin1String("rule")) return 0;
    const QVariantMap knobs = shapeInfo(formShape(f, classes));
    const QStringList subs = list(f, "subscriptionIds"), regions = list(f, "regions");
    const int maxLatency = str(f, "maxLatency").toInt();
    int n = 0;
    for (const auto &v : nodes) {
        const QJsonObject node = v.toObject();
        bool from = false;
        for (const auto &s : node.value("sources").toArray()) from = from || subs.contains(s.toObject().value("subscription_id").toString());
        if (!from) continue;
        if (knobs.value("maxLatency").toBool()) {
            const QJsonValue lat = node.value("last_latency_ms");
            if (lat.isNull() || lat.isUndefined() || lat.toInt() > maxLatency) continue;
        }
        if (knobs.value("regions").toBool() && !regions.isEmpty()) {
            bool hit = false;
            for (const auto &r : regions) hit = hit || matchesRegion(node.value("display_name").toString(), r);
            if (!hit) continue;
        }
        ++n;
    }
    const int limit = str(f, "limit").toInt();
    return knobs.value("limit").toBool() && limit > 0 ? std::min(n, limit) : n;
}

QVariantMap newForm(const QJsonObject &shared) {
    return {{"id", QString()},
            {"name", QString()},
            {"sourceMode", QStringLiteral("direct")},
            {"subscriptionIds", QStringList()},
            {"nodeIds", QStringList()},
            {"pinnedNode", QString()},
            {"channelGroupId", QString()},
            {"regions", QStringList()},  // no region = any region (a default region silently built empty groups)
            {"limit", QStringLiteral("5")},
            {"maxLatency", QStringLiteral("2000")},
            {"strategy", QStringLiteral("manual")},
            {"kind", QStringLiteral("mixed")},
            {"bindAddress", shared.value("mixed_bind_address").toString(QStringLiteral("0.0.0.0"))},
            {"authEnabled", true},
            {"username", randomUser()},
            {"password", randomSecret()},
            {"publicHost", QString()},
            {"publicTls", false},
            {"wsPath", QStringLiteral("/__hx-proxy__/hx-pxy")},
            {"shared", shared.value("mode").toString() == QLatin1String("shared")},
            {"sharedBind", shared.value("mixed_bind_address").toString()},
            {"mixedPort", shared.value("mixed_port").toInt()},
            {"wsPort", shared.value("ws_port").toInt()},
            {"mixedPublicPort", shared.value("mixed_public_port").toInt()},
            {"wsPublicPort", shared.value("ws_public_port").toInt()}};
}

QVariantMap editForm(const QJsonObject &l, const QJsonObject &g, const QJsonObject &shared) {
    QVariantMap f = newForm(shared);
    const QJsonObject spec = g.value("source_spec").toObject();
    const QString pin = l.value("node_id").toString();
    const bool pinned = !pin.isEmpty();
    const QStringList subs = fromJson(spec.value("subscription_ids"));
    f.insert("id", l.value("id").toString());
    f.insert("groupId", g.value("id").toString());
    f.insert("listenerVersion", l.value("version").toInt());
    f.insert("groupVersion", g.value("version").toInt());
    f.insert("name", g.value("name").toString());
    f.insert("pinned", pinned);
    f.insert("pin", pin);
    f.insert("currentPin", pin);
    f.insert("sourceMode", pinned                                          ? QStringLiteral("manual")
                           : spec.value("include_direct").toBool()          ? QStringLiteral("direct")
                           : !subs.isEmpty()                                ? QStringLiteral("rule")
                                                                            : QStringLiteral("manual"));
    f.insert("subscriptionIds", subs);
    f.insert("nodeIds", fromJson(spec.value("node_ids")));
    f.insert("groupNodeIds", fromJson(spec.value("node_ids")));
    f.insert("regions", fromJson(spec.value("regions")));
    f.insert("limit", QString::number(spec.value("limit").toInt()));
    f.insert("maxLatency", QString::number(spec.value("max_latency_ms").toInt(2000)));
    f.insert("strategy", g.value("strategy").toString());
    f.insert("kind", l.value("kind").toString());
    f.insert("bindAddress", l.value("bind_address").toString());
    f.insert("listenerPort", l.value("port").toInt());
    f.insert("enabled", l.value("enabled").toBool());
    const QJsonObject pub = l.value("public_endpoint").toObject();
    f.insert("publicHost", pub.value("host").toString());
    f.insert("publicTls", pub.value("tls").toBool());
    f.insert("publicPort", pub.value("port").toInt());
    f.insert("wsPath", l.value("transport").toObject().value("ws_path").toString(QStringLiteral("/__hx-proxy__/hx-pxy")));
    f.insert("authConfigured", l.value("auth_configured").toBool());
    f.insert("replaceAuth", false);
    f.insert("clearAuth", false);
    f.insert("username", QString());  // never read back: only "设置新凭据" sends a pair
    f.insert("password", QString());
    return f;
}

bool isAdvanced(const QString &kind) {
    return kind == QLatin1String("vless") || kind == QLatin1String("vmess") || kind == QLatin1String("trojan");
}

int port(const QVariantMap &f) {
    const bool adv = isAdvanced(str(f, "kind"));
    const bool editing = !str(f, "id").isEmpty();
    if (editing && !f.value("shared").toBool()) return f.value("listenerPort").toInt();
    const int p = adv ? f.value("wsPort").toInt() : f.value("mixedPort").toInt();
    return p > 0 ? p : (adv ? 7891 : 7890);
}

int publicPort(const QVariantMap &f) {
    const bool adv = isAdvanced(str(f, "kind"));
    const bool editing = !str(f, "id").isEmpty();
    if (editing && !f.value("shared").toBool()) return f.value("publicPort").toInt() > 0 ? f.value("publicPort").toInt() : port(f);
    const int p = adv ? f.value("wsPublicPort").toInt() : f.value("mixedPublicPort").toInt();
    return p > 0 ? p : (adv ? 443 : port(f));
}

QString boundAddress(const QVariantMap &f) {
    if (str(f, "id").isEmpty()) return str(f, "bindAddress");
    if (isAdvanced(str(f, "kind"))) return QStringLiteral("127.0.0.1");
    if (f.value("shared").toBool()) return str(f, "sharedBind").isEmpty() ? QStringLiteral("0.0.0.0") : str(f, "sharedBind");
    return str(f, "bindAddress");
}

QString problem(const QVariantMap &f, const Classes &classes, int estimated) {
    const bool editing = !str(f, "id").isEmpty();
    const QString mode = str(f, "sourceMode");
    const QString kind = str(f, "kind");
    const bool adv = isAdvanced(kind);
    if (str(f, "name").isEmpty()) return QStringLiteral("填写服务名称");
    if (str(f, "name").size() > 128) return QStringLiteral("服务名称最多 128 个字符");
    if (f.value("pinned").toBool()) {
        if (str(f, "pin").isEmpty()) return QStringLiteral("选一个要钉住的节点");
    } else if (mode == QLatin1String("pinned")) {
        if (str(f, "pinnedNode").isEmpty()) return QStringLiteral("选一个要钉住的节点");
    } else if (mode == QLatin1String("residential")) {
        if (str(f, "channelGroupId").isEmpty()) return QStringLiteral("选一个可用的住宅渠道");
    } else if (mode == QLatin1String("rule")) {
        if (list(f, "subscriptionIds").isEmpty()) return QStringLiteral("至少选一个订阅");
        // the daemon refuses a group that resolves to one node; 0 is a source not refreshed yet, not one node
        if (!editing && estimated == 1)
            return QStringLiteral("这条规则现在只解析出 1 个节点, 不能建组; 只走一个节点请用「单节点出口」, 或放宽筛选");
    } else if (mode == QLatin1String("manual")) {
        const QStringList ids = list(f, "nodeIds"), was = list(f, "groupNodeIds");
        const bool legacySingle = editing && was.size() == 1 && ids == was;  // an old one-node group may still be renamed
        if (ids.size() < 2 && !legacySingle)
            return QStringLiteral("节点组至少选 2 个节点; 只用一个节点请用「单节点出口」, 不要为每个节点各建一个组");
    }
    if (editing && (port(f) < 1 || port(f) > 65535)) return QStringLiteral("端口无效");
    if (adv && (str(f, "publicHost").isEmpty() || !str(f, "wsPath").startsWith(QLatin1Char('/'))))
        return QStringLiteral("VLESS / VMess / Trojan 需要 Cloudflare 域名与以 / 开头的 WebSocket 路径");
    const QString bind = boundAddress(f);
    const bool nonLoopback = !bind.isEmpty() && !loopback(bind);
    if (editing) {
        const bool replace = f.value("replaceAuth").toBool();
        if (replace && (str(f, "username").isEmpty() || f.value("password").toString().isEmpty()))
            return QStringLiteral("填写新的用户名和密码");
        const bool auth = (f.value("authConfigured").toBool() && !f.value("clearAuth").toBool()) || replace;
        if (nonLoopback && !auth) return QStringLiteral("非环回监听地址 (如 0.0.0.0) 必须设置账号认证");
    } else {
        const bool auth = f.value("authEnabled").toBool() || f.value("shared").toBool() || adv;
        if (nonLoopback && !auth) return QStringLiteral("非环回监听地址 (如 0.0.0.0) 必须启用账号认证");
        if (auth && (str(f, "username").isEmpty() || f.value("password").toString().isEmpty()))
            return QStringLiteral("填写用户名和密码");
    }
    Q_UNUSED(classes);
    return {};
}

QJsonObject createBody(const QVariantMap &f, const Classes &classes) {
    const QString mode = str(f, "sourceMode");
    const QString kind = str(f, "kind");
    QJsonObject l = listenerBase(f);
    if (f.value("authEnabled").toBool() || f.value("shared").toBool() || isAdvanced(kind))
        l.insert("auth", QJsonObject{{"username", str(f, "username")}, {"password", f.value("password").toString()}});
    // reuse a residential channel's group, or pin one node: no group is built, so no group fields go out
    if (mode == QLatin1String("residential")) {
        l.insert("proxy_group_id", str(f, "channelGroupId"));
        return {{"listener", l}};
    }
    if (mode == QLatin1String("pinned")) {
        l.insert("node_id", str(f, "pinnedNode"));
        return {{"listener", l}};
    }
    const QString shape = formShape(f, classes);
    const QVariantMap knobs = shapeInfo(shape);
    QJsonObject spec;
    if (mode == QLatin1String("direct")) {
        spec = {{"node_ids", QJsonArray()}, {"include_direct", true}};
    } else if (mode == QLatin1String("rule")) {
        // only the knobs this shape has: max_latency_ms on a pool would drop every member never measured
        spec = {{"node_ids", QJsonArray()},
                {"subscription_ids", strings(list(f, "subscriptionIds"))},
                {"states", QJsonArray{"candidate", "healthy", "degraded"}},
                {"sort_by", "latency"},
                {"include_direct", false}};
        if (knobs.value("regions").toBool() && !list(f, "regions").isEmpty()) spec.insert("regions", strings(list(f, "regions")));
        if (knobs.value("maxLatency").toBool()) spec.insert("max_latency_ms", str(f, "maxLatency").toInt());
        if (knobs.value("limit").toBool() && str(f, "limit").toInt() > 0) spec.insert("limit", str(f, "limit").toInt());
    } else {
        spec = {{"node_ids", strings(list(f, "nodeIds"))}, {"include_direct", false}};
    }
    return {{"name", str(f, "name")},
            {"strategy", effectiveStrategy(f, shape)},
            {"source_spec", spec},
            {"empty_behavior", mode == QLatin1String("direct") ? "direct" : "fail-closed"},
            {"listener", l}};
}

QJsonObject updateBody(const QVariantMap &f, const QJsonObject &g, const Classes &classes) {
    const bool pinned = f.value("pinned").toBool();
    const QString mode = str(f, "sourceMode");
    const QString shape = formShape(f, classes);
    const QVariantMap knobs = shapeInfo(shape);
    const QJsonObject was = g.value("source_spec").toObject();
    QJsonObject spec;
    if (pinned) {
        spec = was;  // a pinned service's group is a shared anchor: its policy is not this form's to write
    } else if (mode == QLatin1String("direct")) {
        spec = {{"node_ids", QJsonArray()}, {"include_direct", true}};
    } else if (mode == QLatin1String("rule")) {
        spec = was;
        spec.insert("node_ids", QJsonArray());
        spec.insert("subscription_ids", strings(list(f, "subscriptionIds")));
        spec.insert("sort_by", "latency");
        spec.insert("include_direct", false);
        // a knob the shape lacks keeps the group's own value instead of this form's default
        if (knobs.value("maxLatency").toBool()) spec.insert("max_latency_ms", str(f, "maxLatency").toInt());
        if (knobs.value("regions").toBool()) {
            if (list(f, "regions").isEmpty()) spec.remove("regions");
            else spec.insert("regions", strings(list(f, "regions")));
        }
        if (knobs.value("limit").toBool()) {
            if (str(f, "limit").toInt() > 0) spec.insert("limit", str(f, "limit").toInt());
            else spec.remove("limit");
        }
    } else {
        spec = {{"node_ids", strings(list(f, "nodeIds"))}, {"include_direct", false}};
    }
    QJsonObject l = listenerBase(f);
    l.insert("enabled", f.value("enabled").toBool());
    if (f.value("replaceAuth").toBool())
        l.insert("auth", QJsonObject{{"username", str(f, "username")}, {"password", f.value("password").toString()}});
    if (f.value("clearAuth").toBool()) l.insert("clear_auth", true);
    // omitted = keep the stored pin; only a moved pin is sent
    if (pinned && str(f, "pin") != str(f, "currentPin")) l.insert("node_id", str(f, "pin"));
    QJsonObject b{{"group_id", g.value("id")},
                  {"group_version", g.value("version")},
                  {"name", str(f, "name")},
                  {"strategy", pinned || mode == QLatin1String("direct") ? QStringLiteral("manual") : str(f, "strategy")},
                  {"empty_behavior", mode == QLatin1String("direct") && !pinned ? "direct" : "fail-closed"},
                  {"source_spec", spec},
                  {"enabled", g.value("enabled").toBool(true)},
                  {"listener_id", str(f, "id")},
                  {"listener_version", f.value("listenerVersion").toInt()},
                  {"listener", l}};
    // carried through unchanged: omitting them would drop the fallback target or the egress chain
    if (g.contains("fallback_target_id")) b.insert("fallback_target_id", g.value("fallback_target_id"));
    if (g.contains("dialer_proxy_group_id")) b.insert("dialer_proxy_group_id", g.value("dialer_proxy_group_id"));
    return b;
}

}  // namespace serviceform

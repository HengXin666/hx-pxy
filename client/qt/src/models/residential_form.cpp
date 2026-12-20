#include "models/residential_form.h"

#include <QRegularExpression>

namespace resform {

namespace {
QString str(const QVariantMap &f, const char *key) { return f.value(QLatin1String(key)).toString().trimmed(); }

// a whole number in [lo, hi] typed into a field; false for anything else (Web's Number() would send NaN)
bool intIn(const QVariant &v, int lo, int hi, int *out = nullptr) {
    bool ok = false;
    const int n = v.toString().trimmed().toInt(&ok);
    if (!ok || n < lo || n > hi) return false;
    if (out) *out = n;
    return true;
}

QJsonArray strings(const QStringList &l) {
    QJsonArray a;
    for (const auto &s : l) a << s;
    return a;
}

QString joined(const QJsonArray &a) {
    QStringList l;
    for (const auto &v : a) l << v.toString();
    return l.join(QStringLiteral(", "));
}

bool wsKind(const QString &kind) {
    return kind == QLatin1String("vless") || kind == QLatin1String("vmess") || kind == QLatin1String("trojan");
}
}  // namespace

QStringList regionList(const QString &text) {
    QStringList out;
    for (const QString &s : text.split(QRegularExpression(QStringLiteral("[,\\s]+")), Qt::SkipEmptyParts))
        if (!out.contains(s)) out << s;
    return out;
}

bool fetchMode(const QString &m) {
    return m == QLatin1String("api-list") || m == QLatin1String("cf-worker") || m == QLatin1String("hx-cf-wspxy");
}

QStringList protocolChoices(const QString &mode, const QStringList &workerProtocols) {
    if (mode == QLatin1String("cf-worker"))
        return workerProtocols.isEmpty() ? QStringList{QStringLiteral("vless"), QStringLiteral("trojan")} : workerProtocols;
    if (mode == QLatin1String("hx-cf-wspxy")) return {QStringLiteral("http")};
    return {QStringLiteral("http"), QStringLiteral("socks5"), QStringLiteral("https")};
}

QVariantMap providerForm(const QJsonObject &p) {
    if (p.isEmpty()) {
        // Web emptyProviderForm
        return {{"id", QString()}, {"version", 0}, {"name", QString()}, {"vendor", QStringLiteral("bestproxy")},
                {"protocol", QStringLiteral("http")}, {"rotationMode", QStringLiteral("session-template")},
                {"gatewayHost", QString()}, {"gatewayPort", QStringLiteral("2312")}, {"upstreamGroupId", QString()},
                {"apiProxyUrl", QString()}, {"apiUrl", QString()}, {"workerUrl", QString()}, {"username", QString()},
                {"password", QString()}, {"usernameTemplate", QStringLiteral("{user}-session-{session}")},
                {"sessionTtl", QStringLiteral("600")}, {"maxSessions", QStringLiteral("64")},
                {"expiryPolicy", QStringLiteral("rotate")}, {"regionMode", QStringLiteral("fixed")}, {"region", QString()},
                {"randomRegions", QString()}, {"enabled", true}, {"apiUrlConfigured", false},
                {"workerUrlConfigured", false}, {"apiProxyConfigured", false}, {"credentialsConfigured", false}};
    }
    return {{"id", p.value("id").toString()},
            {"version", p.value("version").toInt()},
            {"name", p.value("name").toString()},
            {"vendor", p.value("vendor").toString()},
            {"protocol", p.value("protocol").toString()},
            {"rotationMode", p.value("rotation_mode").toString()},
            {"gatewayHost", p.value("gateway_host").toString()},
            {"gatewayPort", QString::number(p.value("gateway_port").toInt())},
            {"upstreamGroupId", p.value("upstream_proxy_group_id").toString()},
            // write-only: never read back, an empty field keeps the stored value
            {"apiProxyUrl", QString()},
            {"apiUrl", QString()},
            {"workerUrl", QString()},
            {"username", QString()},
            {"password", QString()},
            {"usernameTemplate", p.value("username_template").toString()},
            {"sessionTtl", QString::number(p.value("session_ttl_seconds").toInt())},
            {"maxSessions", QString::number(p.value("max_concurrent_sessions").toInt())},
            {"expiryPolicy", p.value("session_expiry_policy").toString(QStringLiteral("rotate"))},
            {"regionMode", p.value("default_region_mode").toString(QStringLiteral("fixed"))},
            {"region", p.value("default_region").toString()},
            {"randomRegions", joined(p.value("default_random_regions").toArray())},
            {"enabled", p.value("enabled").toBool()},
            {"apiUrlConfigured", p.value("api_url_configured").toBool()},
            {"workerUrlConfigured", p.value("worker_url_configured").toBool()},
            {"apiProxyConfigured", p.value("api_proxy_configured").toBool()},
            {"credentialsConfigured", p.value("credentials_configured").toBool()}};
}

QVariantMap applyPreset(const QVariantMap &form, const QJsonObject &preset, const QString &vendor) {
    QVariantMap f = form;
    if (vendor == QLatin1String("custom") || preset.isEmpty()) {
        f.insert("vendor", vendor);
        return f;
    }
    // Web applyPreset: back to the defaults, then the preset; cf-worker / hx-cf-wspxy presets carry no gateway login
    f = providerForm();
    const QString mode = preset.value("rotation_mode").toString();
    const bool worker = mode == QLatin1String("cf-worker") || mode == QLatin1String("hx-cf-wspxy");
    const QString host = preset.value("gateway_host").toString();
    const int port = preset.value("gateway_port").toInt();
    f.insert("vendor", preset.value("vendor").toString());
    f.insert("protocol", preset.value("protocol").toString());
    f.insert("rotationMode", mode);
    f.insert("gatewayHost", worker ? host : (host.isEmpty() ? QStringLiteral("proxy.bestproxy.com") : host));
    f.insert("gatewayPort", QString::number(port ? port : (worker ? 1 : 2312)));
    f.insert("usernameTemplate", preset.value("username_template").toString());
    f.insert("sessionTtl", QString::number(preset.value("session_ttl_seconds").toInt()));
    const QString v = preset.value("vendor").toString();
    f.insert("region", v == QLatin1String("bestproxy") ? QStringLiteral("US") : v == QLatin1String("rapidproxy") ? QStringLiteral("GLOBAL") : QString());
    return f;
}

QString providerProblem(const QVariantMap &f) {
    const bool editing = !str(f, "id").isEmpty();
    const QString mode = str(f, "rotationMode");
    if (str(f, "name").isEmpty()) return QStringLiteral("填写名称");
    if (!protocolChoices(mode, {}).contains(str(f, "protocol")) && mode != QLatin1String("cf-worker"))
        return QStringLiteral("这种轮换模式不支持协议 %1").arg(str(f, "protocol").toUpper());
    if (mode == QLatin1String("api-list") && str(f, "apiUrl").isEmpty() && !f.value("apiUrlConfigured").toBool())
        return QStringLiteral("填写 API 提取链接");
    if (mode == QLatin1String("hx-cf-wspxy") && str(f, "apiUrl").isEmpty() && !f.value("apiUrlConfigured").toBool())
        return QStringLiteral("填写 HX-CF-WsPxy 控制面地址");
    if (mode == QLatin1String("cf-worker") && str(f, "workerUrl").isEmpty() && !f.value("workerUrlConfigured").toBool())
        return QStringLiteral("填写 CF Worker 面板链接");
    if (!fetchMode(mode)) {
        if (str(f, "gatewayHost").isEmpty()) return QStringLiteral("填写网关地址");
        if (!intIn(f.value("gatewayPort"), 1, 65535)) return QStringLiteral("网关端口是 1 到 65535 的整数");
        const bool user = !f.value("username").toString().isEmpty(), pass = !f.value("password").toString().isEmpty();
        if (!editing && !(user && pass)) return QStringLiteral("账密网关模式需要填写用户名和密码");
        if (user != pass) return QStringLiteral("账号和密码要一起填; 都留空则保留原来的");
    }
    if (!intIn(f.value("sessionTtl"), 0, 1'000'000'000)) return QStringLiteral("会话 TTL 是不小于 0 的整数");
    if (!intIn(f.value("maxSessions"), 0, 1'000'000)) return QStringLiteral("最大并发会话是不小于 0 的整数");
    if (str(f, "regionMode") == QLatin1String("application-random") && regionList(str(f, "randomRegions")).isEmpty())
        return QStringLiteral("应用层随机地区至少填一个候选地区");
    return {};
}

QJsonObject providerBody(const QVariantMap &f) {
    const QString mode = str(f, "rotationMode");
    const bool fetch = fetchMode(mode);
    const QString placeholder = mode == QLatin1String("api-list")      ? QStringLiteral("api-list.invalid")
                              : mode == QLatin1String("hx-cf-wspxy") ? QStringLiteral("hx-cf-wspxy.invalid")
                                                                     : QStringLiteral("cf-worker.invalid");
    const QString vendor = str(f, "vendor");
    QJsonObject b{{"name", str(f, "name")},
                  {"vendor", vendor.isEmpty() ? QStringLiteral("custom") : vendor},
                  {"protocol", str(f, "protocol")},
                  {"gateway_host", fetch ? placeholder : str(f, "gatewayHost")},
                  {"gateway_port", fetch ? 1 : str(f, "gatewayPort").toInt()},
                  {"username_template", fetch ? QString() : str(f, "usernameTemplate")},
                  {"rotation_mode", mode},
                  {"session_ttl_seconds", str(f, "sessionTtl").toInt()},
                  {"max_concurrent_sessions", str(f, "maxSessions").toInt()},
                  {"session_expiry_policy", str(f, "expiryPolicy")},
                  {"default_region_mode", str(f, "regionMode")},
                  {"enabled", f.value("enabled", true).toBool()}};
    if (!str(f, "upstreamGroupId").isEmpty()) b.insert("upstream_proxy_group_id", str(f, "upstreamGroupId"));
    // write-only secrets: only what was typed goes out; an empty field keeps the stored value
    const bool usesApi = mode == QLatin1String("api-list") || mode == QLatin1String("hx-cf-wspxy");
    if (usesApi && !str(f, "apiUrl").isEmpty()) b.insert("api_url", str(f, "apiUrl"));
    if (mode == QLatin1String("cf-worker") && !str(f, "workerUrl").isEmpty()) b.insert("worker_url", str(f, "workerUrl"));
    if (!str(f, "apiProxyUrl").isEmpty()) b.insert("api_proxy_url", str(f, "apiProxyUrl"));
    const QString user = f.value("username").toString(), pass = f.value("password").toString();
    if (!fetch && !user.isEmpty() && !pass.isEmpty()) b.insert("credentials", QJsonObject{{"username", user}, {"password", pass}});
    if (str(f, "regionMode") == QLatin1String("fixed")) {
        if (!str(f, "region").isEmpty()) b.insert("default_region", str(f, "region"));
    } else {
        b.insert("default_random_regions", strings(regionList(str(f, "randomRegions"))));
    }
    if (!str(f, "id").isEmpty()) b.insert("version", f.value("version").toInt());
    return b;
}

QVariantMap channelForm(const QJsonObject &c, const QJsonObject &provider) {
    if (c.isEmpty()) {
        QVariantMap f{{"id", QString()}, {"version", 0}, {"name", QString()}, {"providerId", QString()},
                      {"providerName", QString()}, {"providerIds", QStringList()}, {"mode", QStringLiteral("sticky")},
                      {"protocol", QStringLiteral("vless")}, {"publicHost", QString()}, {"sessionCount", QStringLiteral("3")},
                      {"idleRelease", QStringLiteral("0")}, {"preallocate", false}, {"enabled", true}, {"wsKind", true},
                      {"regionMode", QStringLiteral("fixed")}, {"region", QString()}, {"randomRegions", QString()}};
        return provider.isEmpty() ? f : withProvider(f, provider);
    }
    const QString kind = c.value("endpoint").toObject().value("kind").toString();
    QStringList ids;
    for (const auto &v : c.value("providers").toArray()) ids << v.toObject().value("id").toString();
    return {{"id", c.value("id").toString()},
            {"version", c.value("version").toInt()},
            {"name", c.value("name").toString()},
            {"providerId", c.value("provider_id").toString()},
            {"providerName", c.value("provider_name").toString(c.value("provider_id").toString())},
            {"providerIds", ids},
            {"mode", c.value("mode").toString()},
            {"protocol", wsKind(kind) ? kind : QStringLiteral("vless")},
            {"regionMode", c.value("region_mode").toString(QStringLiteral("fixed"))},
            {"region", c.value("region").toString()},
            {"randomRegions", joined(c.value("random_regions").toArray())},
            {"publicHost", c.value("public_endpoint").toObject().value("host").toString()},
            {"sessionCount", QString::number(c.value("session_count").toInt())},
            {"idleRelease", QString::number(c.value("idle_release_seconds").toInt())},
            {"preallocate", c.value("preallocate").toBool()},
            {"enabled", c.value("enabled").toBool()},
            {"wsKind", wsKind(kind)}};
}

QVariantMap withProvider(const QVariantMap &form, const QJsonObject &p) {
    QVariantMap f = form;
    const QString id = p.value("id").toString();
    f.insert("providerId", id);
    f.insert("providerName", p.value("name").toString());
    QStringList extra = f.value("providerIds").toStringList();
    extra.removeAll(id);  // the primary is not also an aggregated one
    f.insert("providerIds", extra);
    f.insert("regionMode", p.value("default_region_mode").toString(QStringLiteral("fixed")));
    f.insert("region", p.value("default_region").toString());
    f.insert("randomRegions", joined(p.value("default_random_regions").toArray()));
    return f;
}

QString channelProblem(const QVariantMap &f) {
    const bool editing = !str(f, "id").isEmpty();
    const bool sticky = str(f, "mode") == QLatin1String("sticky");
    if (str(f, "name").isEmpty()) return QStringLiteral("填写名称");
    if (str(f, "providerId").isEmpty()) return QStringLiteral("请先选择供应商");
    if (sticky) {
        int n = 0;
        if (!intIn(f.value("sessionCount"), 0, 100000, &n) || n < 1) return QStringLiteral("粘滞渠道至少需要 1 个客户端节点");
        if (!intIn(f.value("idleRelease"), 0, 1'000'000'000)) return QStringLiteral("空闲释放是不小于 0 的秒数");
    }
    if (str(f, "regionMode") == QLatin1String("application-random") && regionList(str(f, "randomRegions")).isEmpty())
        return QStringLiteral("应用层随机地区至少填一个候选地区");
    // a WebSocket channel publishes only through the reverse proxy; a legacy direct channel may leave it blank
    if (str(f, "publicHost").isEmpty() && (!editing || f.value("wsKind").toBool()))
        return QStringLiteral("填写 Cloudflare / 雷池域名");
    return {};
}

QJsonObject channelBody(const QVariantMap &f) {
    const bool editing = !str(f, "id").isEmpty();
    const bool sticky = str(f, "mode") == QLatin1String("sticky");
    QJsonObject b{{"name", str(f, "name")}, {"region_mode", str(f, "regionMode")}, {"enabled", f.value("enabled", true).toBool()}};
    if (str(f, "regionMode") == QLatin1String("fixed")) {
        if (!str(f, "region").isEmpty()) b.insert("region", str(f, "region"));
    } else {
        b.insert("random_regions", strings(regionList(str(f, "randomRegions"))));
    }
    const QString host = str(f, "publicHost");
    if (!host.isEmpty() || !editing) b.insert("public_endpoint", QJsonObject{{"host", host}, {"port", 443}, {"tls", true}});
    if (editing) {
        b.insert("version", f.value("version").toInt());
        if (sticky) {
            b.insert("session_count", str(f, "sessionCount").toInt());
            b.insert("idle_release_seconds", str(f, "idleRelease").toInt());
            b.insert("preallocate", f.value("preallocate").toBool());
        }
        return b;
    }
    b.insert("provider_id", str(f, "providerId"));
    b.insert("provider_ids", strings(f.value("providerIds").toStringList()));
    b.insert("mode", str(f, "mode"));
    b.insert("protocol", str(f, "protocol"));
    b.insert("session_count", sticky ? str(f, "sessionCount").toInt() : 0);
    b.insert("idle_release_seconds", sticky ? str(f, "idleRelease").toInt() : 0);
    b.insert("preallocate", sticky && f.value("preallocate").toBool());
    return b;
}

}  // namespace resform

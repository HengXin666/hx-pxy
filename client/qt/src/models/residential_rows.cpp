#include "models/residential_rows.h"

#include <QJsonArray>
#include <QStringList>

namespace residential {

namespace {
QString regionText(const QString &mode, const QString &region, const QJsonArray &random) {
    if (mode == QLatin1String("application-random")) {
        QStringList r;
        for (const auto &v : random) r << v.toString();
        return QStringLiteral("随机地区") + (r.isEmpty() ? QString() : QStringLiteral(" · ") + r.join(','));
    }
    return QStringLiteral("固定地区") + (region.isEmpty() ? QString() : QStringLiteral(" · ") + region);
}
}  // namespace

QString rotationText(const QString &mode) {
    if (mode == QLatin1String("session-template")) return QStringLiteral("粘滞会话");
    if (mode == QLatin1String("per-request")) return QStringLiteral("每请求轮换");
    if (mode == QLatin1String("api-list")) return QStringLiteral("API 提取");
    if (mode == QLatin1String("cf-worker")) return QStringLiteral("CF Worker");
    if (mode == QLatin1String("hx-cf-wspxy")) return QStringLiteral("HX-CF-WsPxy");
    return mode;
}

QVariantMap providerRow(const QJsonObject &p, const QHash<QString, QString> &groupNames) {
    const QString mode = p.value("rotation_mode").toString();
    QString gateway;
    if (mode == QLatin1String("cf-worker"))
        gateway = p.value("worker_url_configured").toBool() ? QStringLiteral("Worker 已配置") : QStringLiteral("Worker 未配置");
    else if (mode == QLatin1String("hx-cf-wspxy") || mode == QLatin1String("api-list"))
        gateway = p.value("api_url_configured").toBool() ? QStringLiteral("API 已配置") : QStringLiteral("API 未配置");
    else
        gateway = QStringLiteral("%1:%2").arg(p.value("gateway_host").toString()).arg(p.value("gateway_port").toInt());
    const QString upstream = p.value("upstream_proxy_group_id").toString();
    return {{"id", p.value("id").toString()},
            {"name", p.value("name").toString()},
            {"vendor", p.value("vendor").toString()},
            {"protocol", p.value("protocol").toString()},
            {"rotationText", rotationText(mode)},
            {"regionText", regionText(p.value("default_region_mode").toString(), p.value("default_region").toString(),
                                      p.value("default_random_regions").toArray())},
            {"gatewayText", gateway},
            {"upstreamText", upstream.isEmpty() ? QStringLiteral("直连网关") : QStringLiteral("经 ") + groupNames.value(upstream, upstream)},
            {"sessionText", QStringLiteral("最多 %1 · %2").arg(p.value("max_concurrent_sessions").toInt())
                                .arg(p.value("session_expiry_policy").toString() == QLatin1String("rotate") ? QStringLiteral("到期换 IP") : QStringLiteral("到期终止"))},
            {"credentials", p.value("credentials_configured").toBool()},
            {"enabled", p.value("enabled").toBool()},
            {"version", p.value("version").toInt()},
            {"testText", QString()}};
}

QVariantMap channelRow(const QJsonObject &c) {
    QStringList providers;
    for (const auto &v : c.value("providers").toArray()) providers << v.toObject().value("name").toString();
    if (providers.isEmpty()) providers << c.value("provider_name").toString(c.value("provider_id").toString());
    const QJsonObject ep = c.value("endpoint").toObject();
    const QJsonObject pub = c.value("public_endpoint").toObject();
    const QString kind = ep.value("kind").toString();
    const bool ws = kind == QLatin1String("vless") || kind == QLatin1String("vmess") || kind == QLatin1String("trojan");
    const QString host = pub.value("host").toString();
    QString endpoint;
    if (ws) endpoint = host.isEmpty() ? QStringLiteral("未配置公网域名") : QStringLiteral("%1:%2").arg(host).arg(pub.value("port").toInt(443));
    else endpoint = QStringLiteral("%1:%2").arg(ep.value("bind_address").toString()).arg(ep.value("port").toInt());
    const int sessions = c.value("session_count").toInt();
    const int active = c.value("active_session_count").toInt();
    return {{"id", c.value("id").toString()},
            {"name", c.value("name").toString()},
            {"providerText", providers.join(QStringLiteral(", "))},
            {"sticky", c.value("mode").toString() == QLatin1String("sticky")},
            {"modeText", c.value("mode").toString() == QLatin1String("sticky") ? QStringLiteral("粘滞") : QStringLiteral("透传")},
            {"regionText", regionText(c.value("region_mode").toString(), c.value("region").toString(), c.value("random_regions").toArray())},
            {"kindText", kind.toUpper() + (ws ? QStringLiteral(" · WS") : QStringLiteral(" · 直连"))},
            {"endpointText", endpoint},
            {"endpointWarn", ws ? host.isEmpty() : true},
            {"sessionText", sessions > 0 ? QStringLiteral("%1/%2 已分配").arg(active).arg(sessions) : QStringLiteral("%1 个按需").arg(active)},
            {"exitIp", c.value("last_exit_ip").toString()},
            {"rotateCount", c.value("rotate_count").toInt()},
            {"version", c.value("version").toInt()}};
}

QString testText(const QJsonObject &r) {
    if (!r.value("success").toBool()) {
        const QString e = r.value("error").toString(r.value("detail").toString());
        return QStringLiteral("失败") + (e.isEmpty() ? QString() : QStringLiteral(": ") + e);
    }
    QStringList parts{QStringLiteral("可用")};
    if (!r.value("exit_ip").toString().isEmpty()) parts << QStringLiteral("出口 ") + r.value("exit_ip").toString();
    if (r.value("latency_ms").toInt() > 0) parts << QStringLiteral("%1 ms").arg(r.value("latency_ms").toInt());
    return parts.join(QStringLiteral(" · "));
}

QString rotateText(const QJsonObject &r) {
    QStringList parts{QStringLiteral("已轮换")};
    if (!r.value("exit_ip").toString().isEmpty()) parts << QStringLiteral("出口 ") + r.value("exit_ip").toString();
    if (r.value("latency_ms").toInt() > 0) parts << QStringLiteral("%1 ms").arg(r.value("latency_ms").toInt());
    if (r.value("pool_refreshed").toBool()) parts << QStringLiteral("节点池已刷新");
    return parts.join(QStringLiteral(" · "));
}

}  // namespace residential

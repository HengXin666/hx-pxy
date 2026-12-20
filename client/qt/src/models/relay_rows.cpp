#include "models/relay_rows.h"

#include <QDateTime>
#include <QHostAddress>
#include <QRegularExpression>

#include "core/format.h"

namespace relayrows {

namespace {
const QString kAny = QStringLiteral("0.0.0.0");
const QString kLocal = QStringLiteral("127.0.0.1");

bool webSocketKind(const QString &kind) {
    return kind == QLatin1String("vless") || kind == QLatin1String("vmess") || kind == QLatin1String("trojan");
}

bool socksKind(const QString &kind) { return kind == QLatin1String("socks") || kind == QLatin1String("socks5"); }

QString kindText(const QString &kind) {
    if (socksKind(kind)) return QStringLiteral("SOCKS5");
    return kind.toUpper();
}

// user:pass@ of `uri`, percent-encoded as the share export wrote it
QString credentials(const QUrl &uri) {
    if (uri.isEmpty() || (uri.userName().isEmpty() && uri.password().isEmpty())) return {};
    return uri.userName(QUrl::FullyEncoded) + QLatin1Char(':') + uri.password(QUrl::FullyEncoded) + QLatin1Char('@');
}
}  // namespace

bool isLoopback(const QString &address) {
    const QString a = address.trimmed();
    if (a.isEmpty() || a == QLatin1String("localhost")) return true;
    const QHostAddress ip(a);
    return !ip.isNull() && ip.isLoopback();
}

QString hostPort(const QString &host, int port) {
    const QString h = host.contains(QLatin1Char(':')) && !host.startsWith(QLatin1Char('[')) ? QStringLiteral("[%1]").arg(host) : host;
    return QStringLiteral("%1:%2").arg(h).arg(port);
}

bool listed(const QJsonObject &l) { return !l.value("shared_inbound_aggregate").toBool(); }

QString lanRefusal(const QJsonObject &l, bool lan) {
    if (!lan) return {};
    if (webSocketKind(l.value("kind").toString()))
        return QStringLiteral("VLESS / VMess / Trojan 只监听环回, 由反向代理对外");
    if (!l.value("shared_inbound").toString().isEmpty()) return QStringLiteral("共享入口成员跟随共享入口的地址");
    if (!l.value("docker_access_for").toString().isEmpty()) return QStringLiteral("Docker 入口只监听网桥地址");
    if (!l.value("auth_configured").toBool()) return QStringLiteral("没有账号认证, 不能开到局域网; 先在 Web 控制台设置用户名与密码");
    return {};
}

QVariantMap serviceRow(const QJsonObject &l, const Names &groups, const Names &nodes, const QString &sharedBind) {
    const QString kind = l.value("kind").toString();
    const QString shared = l.value("shared_inbound").toString();
    const QString bind = shared.isEmpty() ? l.value("bind_address").toString() : sharedBind;
    const QString node = l.value("node_id").toString();
    const QString group = l.value("proxy_group_id").toString();
    const QString target = !node.isEmpty() ? QStringLiteral("节点 ") + nodes.value(node, node)
                                           : groups.value(group, group.isEmpty() ? QStringLiteral("未绑定") : group);
    return {{"id", l.value("id").toString()},
            {"name", l.value("name").toString()},
            {"kind", kind},
            {"kindText", kindText(kind)},
            {"target", target},
            {"address", hostPort(bind, l.value("port").toInt())},
            // a Docker entry binds a bridge address: open to containers, not to the LAN
            {"lan", !isLoopback(bind) && l.value("docker_access_for").toString().isEmpty()},
            {"lanNote", lanRefusal(l, true)},  // the page still lets an open service be closed
            {"auth", l.value("auth_configured").toBool()},
            {"shared", !shared.isEmpty()},
            {"dockerFor", l.value("docker_access_for").toString()},
            {"hasShare", !l.value("share_path").toString().isEmpty()},
            {"enabled", l.value("enabled").toBool()}};
}

QJsonObject bindBody(const QJsonObject &l, bool lan) {
    QJsonObject body{{"version", l.value("version")},
                     {"name", l.value("name")},
                     {"kind", l.value("kind")},
                     {"bind_address", lan ? kAny : kLocal},
                     {"port", l.value("port")},
                     {"proxy_group_id", l.value("proxy_group_id")},
                     {"enabled", l.value("enabled").toBool()}};
    // Update overwrites these with what the body says, so an omitted pin or membership would be dropped
    for (const char *key : {"node_id", "shared_inbound"})
        if (!l.value(QLatin1String(key)).toString().isEmpty()) body.insert(QLatin1String(key), l.value(QLatin1String(key)));
    if (!l.value("transport").toObject().value("type").toString().isEmpty()) body.insert("transport", l.value("transport"));
    if (!l.value("public_endpoint").toObject().value("host").toString().isEmpty())
        body.insert("public_endpoint", l.value("public_endpoint"));
    return body;
}

QString lanRisk(const QString &address, bool auth) {
    QString text = QStringLiteral("将在所有网卡上监听 %1, 同一局域网 (以及能路由到这台机器的网络) 里的设备都能经它出网")
                       .arg(address);
    text += auth ? QStringLiteral("; 只有知道用户名和密码的人能用, 请确认密码不弱")
                 : QStringLiteral("; 它没有账号认证, 任何人都能用");
    return text + QStringLiteral("。不用时请关掉。");
}

QUrl shareUri(const QString &exportText, const QString &kind) {
    const QStringList schemes = socksKind(kind) ? QStringList{"socks5", "socks5h", "socks"}
                                                : QStringList{"http", "https"};
    for (const QString &line : exportText.split(QLatin1Char('\n'), Qt::SkipEmptyParts)) {
        const QUrl url(line.trimmed(), QUrl::StrictMode);
        if (url.isValid() && schemes.contains(url.scheme())) return url;
    }
    return {};
}

QString dialAddress(const QJsonObject &l, const QString &sharedBind, int sharedPort) {
    const bool member = !l.value("shared_inbound").toString().isEmpty();
    const QString bind = member ? sharedBind : l.value("bind_address").toString();
    const int port = member && sharedPort > 0 ? sharedPort : l.value("port").toInt();
    const QHostAddress ip(bind);
    const bool local = isLoopback(bind) || (!ip.isNull() && (ip == QHostAddress::AnyIPv4 || ip == QHostAddress::AnyIPv6));
    return hostPort(local ? kLocal : bind, port);
}

QString exportCommand(const QString &kind, const QString &address, const QUrl &uri) {
    const QString cred = credentials(uri);
    const QString socks = QStringLiteral("socks5h://%1%2").arg(cred, address);
    const QString noProxy = QStringLiteral(" no_proxy=localhost,127.0.0.1,::1");
    if (socksKind(kind)) return QStringLiteral("export all_proxy=%1").arg(socks) + noProxy;
    const QString http = QStringLiteral("http://%1%2").arg(cred, address);
    QString out = QStringLiteral("export http_proxy=%1 https_proxy=%1").arg(http);
    if (kind == QLatin1String("mixed")) out += QStringLiteral(" all_proxy=") + socks;
    return out + noProxy;
}

QString dockerUrl(const QJsonObject &assessment, const QUrl &uri) {
    if (assessment.value("state").toString() != QLatin1String("ready")) return {};
    const QJsonObject entry = assessment.value("entry").toObject();
    QStringList schemes;
    for (const auto &v : entry.value("schemes").toArray()) schemes << v.toString();
    const QString scheme = schemes.isEmpty() || schemes.contains(QLatin1String("http")) ? QStringLiteral("http") : schemes.first();
    const QString host = entry.value("host").toString();
    if (host.isEmpty() || entry.value("port").toInt() <= 0) return {};
    return QStringLiteral("%1://%2%3").arg(scheme, credentials(uri), hostPort(host, entry.value("port").toInt()));
}

QString dockerText(const QJsonObject &a) {
    const QString state = a.value("state").toString();
    if (state == QLatin1String("needs_entry")) {
        const QJsonObject plan = a.value("plan").toObject();
        const QString at = hostPort(plan.value("bind_address").toString(), plan.value("port").toInt());
        const QString where = plan.value("placement").toString() == QLatin1String("shared")
                                  ? QStringLiteral("复用共享 Mixed 入口 %1, 不新开端口").arg(at)
                                  : QStringLiteral("只监听 Docker 网桥 %1").arg(at);
        return QStringLiteral("为容器建一个专用入口「%1」, 出口与本服务相同: %2, 随机用户名与密码; 容器连 %3")
            .arg(plan.value("name").toString(), where, hostPort(plan.value("dial_host").toString(), plan.value("port").toInt()));
    }
    static const QHash<QString, QString> reasons{
        {"service_disabled", "服务已停用, 启用后再取 Docker 地址"},
        {"websocket_protocol", "VLESS / VMess / Trojan 走反向代理的 WebSocket, 容器不能直接当 HTTP_PROXY"},
        {"loopback_bind", "服务只监听环回, 容器里的 127.0.0.1 是容器自己"},
        {"missing_auth", "服务没有账号认证, 不能对容器网络开放"},
        {"no_share_export", "服务没有可读取的认证信息"},
        {"no_reachable_address", "本机没有容器能连到的地址"},
        {"no_docker_bridge", "本机没有 Docker 网桥 (docker0 或 compose 的 br-*), 先启动 Docker"},
        {"bridge_scan_failed", "守护进程读不到网卡列表, 无法判断 Docker 网桥"},
        {"entry_disabled", "Docker 入口已停用, 在 Web 控制台撤销后重建"},
        {"entry_unreachable", "Docker 入口已连不到 (网桥或地址变了), 在 Web 控制台撤销后重建"},
        {"entry_pending", "数据面还没加载 Docker 入口, 约 30 秒后再试"},
        {"no_free_port", "网桥上 17890–17989 的端口都被占用"},
        {"shared_entry_disabled", "共享入口已关闭, 服务当前不可连接"},
        {"residential_channel", "住宅渠道请在容器里用它的 Clash 订阅"}};
    const QString reason = a.value("reason").toString();
    return reasons.value(reason, reason.isEmpty() ? QStringLiteral("取不到 Docker 地址") : reason);
}

QVariantMap sharedState(const QJsonObject &settings) {
    const QJsonObject s = settings.value("shared_inbound").toObject();
    const QString bind = s.value("mixed_bind_address").toString().isEmpty() ? kAny : s.value("mixed_bind_address").toString();
    const int port = s.value("mixed_port").toInt() > 0 ? s.value("mixed_port").toInt() : 7890;
    return {{"on", s.value("mode").toString() == QLatin1String("shared")},
            {"bind", bind},
            {"port", port},
            {"address", hostPort(bind, port)},
            {"lan", !isLoopback(bind)},
            {"wsPort", s.value("ws_port").toInt() > 0 ? s.value("ws_port").toInt() : 7891}};
}

QJsonObject sharedBindBody(const QJsonObject &settings, bool lan) {
    QJsonObject out = settings;
    QJsonObject s = out.value("shared_inbound").toObject();
    s.insert("mixed_bind_address", lan ? kAny : kLocal);
    out.insert("shared_inbound", s);
    return out;
}

QVariantMap tenantRow(const QJsonObject &t) {
    QStringList pools;
    for (const auto &v : t.value("pools").toArray()) {
        const QString p = v.toString();
        pools << (p == QLatin1String("group") ? QStringLiteral("全部代理组") : p.startsWith(QLatin1String("group:")) ? QStringLiteral("组 ") + p.mid(6) : p);
    }
    const qint64 used = qint64(t.value("resi_used_bytes").toDouble());
    const qint64 quota = qint64(t.value("resi_quota_bytes").toDouble());
    return {{"id", t.value("id").toString()},
            {"name", t.value("name").toString()},
            {"note", t.value("note").toString()},
            {"poolsText", pools.join(QStringLiteral(", "))},
            {"usageText", QStringLiteral("住宅 ") + fmt::bytes(used) + (quota > 0 ? QStringLiteral(" / ") + fmt::bytes(quota) : QString())},
            {"totalText", QStringLiteral("共 ") + fmt::bytes(qint64(t.value("total_bytes").toDouble()))},
            {"enabled", t.value("enabled").toBool()}};
}

QVariantMap slotRow(const QJsonObject &s, const Names &tenants) {
    const QString tenant = s.value("tenant").toString();
    const QString slot = s.value("slot").toString();
    const QJsonObject b = s.value("binding").toObject();
    const QDateTime expires = QDateTime::fromString(b.value("ExpiresAt").toString(), Qt::ISODateWithMs);
    return {{"id", tenant + QLatin1Char('/') + slot},
            {"tenant", tenant},
            {"tenantName", tenants.value(tenant, tenant)},
            {"slot", slot},
            {"node", b.value("NodeID").toString()},
            {"rebinds", b.value("Rebinds").toInt()},
            {"expires", expires.isValid() ? expires.toLocalTime().toString(QStringLiteral("MM-dd HH:mm")) : QString()}};
}

QStringList tenantExamples(const QString &tenant, const QString &secret, const QString &listen, const QJsonArray &pools) {
    QString pool = QStringLiteral("sub");
    for (const auto &v : pools)
        if (!v.toString().startsWith(QLatin1String("group"))) { pool = v.toString(); break; }
    QString address = listen.isEmpty() ? QStringLiteral("127.0.0.1:7880") : listen;
    if (address.startsWith(QLatin1String("0.0.0.0:"))) address.replace(0, 7, kLocal);
    if (address.startsWith(QLatin1String("[::]:"))) address.replace(0, 4, kLocal);
    const QString user = QStringLiteral("%1-pool-%2").arg(tenant, pool);
    const QString cred = user + QLatin1Char(':') + QString::fromLatin1(QUrl::toPercentEncoding(secret)) + QLatin1Char('@');
    return {QStringLiteral("export http_proxy=http://%1%2 https_proxy=http://%1%2 all_proxy=socks5h://%1%2").arg(cred, address),
            QStringLiteral("socks5h://%1%2").arg(cred, address),
            QStringLiteral("http://%1-pool-%2-session-job1-ttl-30:%3@%4").arg(tenant, pool, QString::fromLatin1(QUrl::toPercentEncoding(secret)), address)};
}

QVariantMap tenantForm(const QJsonObject &t) {
    QStringList pools, groups;
    for (const auto &v : t.value("pools").toArray(QJsonArray{"sub", "subresi"})) {
        const QString p = v.toString();
        if (p == QLatin1String("group")) groups << QStringLiteral("*");
        else if (p.startsWith(QLatin1String("group:"))) groups << p.mid(6);
        else pools << p;
    }
    const qint64 quota = qint64(t.value("resi_quota_bytes").toDouble());
    return {{"id", t.value("id").toString()},
            {"version", t.value("version").toInt()},
            {"name", t.value("name").toString()},
            {"note", t.value("note").toString()},
            {"quota", quota > 0 ? QString::number(double(quota) / (1024.0 * 1024 * 1024), 'g', 6) : QString()},
            {"pools", pools},
            {"groups", groups.join(QStringLiteral(", "))}};
}

QString tenantProblem(const QVariantMap &f) {
    static const QRegularExpression name(QStringLiteral("^[A-Za-z0-9_]{1,64}$"));
    if (f.value("id").toString().isEmpty() && !name.match(f.value("name").toString().trimmed()).hasMatch())
        return QStringLiteral("名称只能是 1 到 64 个字母, 数字或下划线 (它就是连接用户名的开头)");
    if (f.value("pools").toStringList().isEmpty()) return QStringLiteral("至少选一个池");
    const QString quota = f.value("quota").toString().trimmed();
    bool ok = true;
    if (!quota.isEmpty() && (quota.toDouble(&ok) < 0 || !ok)) return QStringLiteral("住宅流量上限填 GB 数, 留空为不限");
    return {};
}

QJsonObject tenantBody(const QVariantMap &f) {
    QJsonArray pools;
    for (const auto &p : f.value("pools").toStringList()) pools << p;
    // "a, b" -> group:a, group:b; "*" -> every proxy group
    QStringList names;
    for (const auto &n : f.value("groups").toString().split(QLatin1Char(','))) {
        if (!n.trimmed().isEmpty()) names << n.trimmed();
    }
    if (names.contains(QStringLiteral("*"))) pools << QStringLiteral("group");
    else for (const auto &n : names) pools << QStringLiteral("group:") + n;
    const double gb = f.value("quota").toString().trimmed().toDouble();
    QJsonObject b{{"pools", pools}, {"note", f.value("note").toString().trimmed()},
                  {"resi_quota_bytes", gb > 0 ? double(qRound64(gb * 1024 * 1024 * 1024)) : 0.0}};
    if (f.value("id").toString().isEmpty()) b.insert("name", f.value("name").toString().trimmed());
    else b.insert("version", f.value("version").toInt());
    return b;
}

}  // namespace relayrows

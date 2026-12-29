#include "core/client_status.h"

void ClientStatus::set(const api::Status &s) {
    if (s == m_s) return;
    m_s = s;
    emit changed();
}

void ClientStatus::invalidate() {
    if (!m_s.valid) return;
    m_s = {};
    emit changed();
}

QString ClientStatus::desktopText() const {
    if (m_s.desktop == QLatin1String("kde")) return QStringLiteral("KDE (kioslaverc)");
    if (m_s.desktop == QLatin1String("gnome")) return QStringLiteral("GNOME (gsettings)");
    if (m_s.desktop == QLatin1String("env")) return QStringLiteral("环境变量文件 (新登录生效)");
    return m_s.desktop;
}

QString ClientStatus::reasonText(const QString &reason, const QStringList &foreign) {
    if (reason.isEmpty()) return {};
    if (reason == QLatin1String("no_capability")) return QStringLiteral("Mihomo 没有 CAP_NET_ADMIN, 无法创建 TUN");
    if (reason == QLatin1String("service_role")) return QStringLiteral("服务角色不开 TUN, 切到桌面代理后可用");
    if (reason == QLatin1String("foreign_tun"))
        return QStringLiteral("发现别的 TUN (%1), 先关掉它").arg(foreign.isEmpty() ? QStringLiteral("未知") : foreign.join(", "));
    return reason;
}

QStringList ClientStatus::roleTakeoverText() const {
    QStringList lines;
    for (const auto &code : m_s.roleTakeover) {
        if (code == QLatin1String("verge_gui")) lines << QStringLiteral("退出 Clash Verge 窗口 (它会自己停内核, 还原它的系统代理)");
        else if (code == QLatin1String("verge_core")) lines << QStringLiteral("请 clash-verge-service 停掉 Verge 的内核和它的 TUN");
        else if (code == QLatin1String("verge_autostart")) lines << QStringLiteral("关掉 Clash Verge 的开机自启 (写 Hidden=true, 可还原)");
        else if (code == QLatin1String("foreign_tun")) lines << QStringLiteral("别的 TUN (%1) 占着默认路由, 需先关掉").arg(m_s.foreignTun.join(", "));
        else if (code == QLatin1String("tun")) lines << QStringLiteral("打开 hx-pxy 的 TUN, 接管全部流量");
        else if (code == QLatin1String("system_proxy")) lines << QStringLiteral("把桌面系统代理指向 hx-pxy (:%1)").arg(m_s.mixedPort);
        else lines << code;
    }
    return lines;
}

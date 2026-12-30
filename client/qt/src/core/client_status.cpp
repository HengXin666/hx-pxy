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

QString ClientStatus::desktopText() const { return desktopName(m_s.desktop); }

QString ClientStatus::desktopName(const QString &desktop) {
    if (desktop == QLatin1String("kde")) return QStringLiteral("KDE (kioslaverc)");
    if (desktop == QLatin1String("gnome")) return QStringLiteral("GNOME (gsettings)");
    if (desktop == QLatin1String("env")) return QStringLiteral("环境变量文件 (新登录生效)");
    return desktop;
}

// 概览顶部「已连接 / 未连接 + 原因 + 一个按钮」: 看 /status 的事实 (tun.active, systemProxy.applied), 不看开关 (#192)
ClientStatus::Connection ClientStatus::connectionOf(const api::Status &s) {
    const auto off = [](QString code, QString text, QString action) {
        return Connection{std::move(code), QStringLiteral("error"), QStringLiteral("未连接"), std::move(text), std::move(action)};
    };
    if (!s.valid) return {};
    if (s.role == QLatin1String("service"))
        return {QStringLiteral("service_role"), QStringLiteral("info"), QStringLiteral("服务角色"),
                QStringLiteral("hx-pxy 不接管这台电脑的上网; 程序手动填代理 127.0.0.1:%1 才走代理").arg(s.mixedPort), {}};
    if (s.activeProfile.isEmpty())
        return off(QStringLiteral("no_profile"), QStringLiteral("还没有订阅: 粘贴机场给的订阅链接就能用"), QStringLiteral("add_profile"));
    if (!s.lastApplyError.isEmpty())
        return off(QStringLiteral("apply_error"), QStringLiteral("订阅没能生效: %1").arg(s.lastApplyError), QStringLiteral("checkup"));
    if (!s.dataplaneRunning)
        return off(QStringLiteral("dataplane_down"), QStringLiteral("代理内核 Mihomo 没在运行, 所有程序都在直连"), QStringLiteral("checkup"));
    const bool viaTun = s.tunEnabled && s.tunActive;
    const bool viaProxy = s.systemProxyEnabled && s.systemProxyApplied;
    if (viaTun || viaProxy) {
        if (s.mode == QLatin1String("direct"))
            return {QStringLiteral("direct_mode"), QStringLiteral("warning"), QStringLiteral("直连模式"),
                    QStringLiteral("流量进了 hx-pxy, 但直连模式下全部不走代理"), QStringLiteral("rule")};
        const QString via = viaTun ? QStringLiteral("TUN 接管全部流量") : QStringLiteral("系统代理");
        const QString mode = s.mode == QLatin1String("global") ? QStringLiteral("全局: 全部走代理")
                                                               : QStringLiteral("规则: 国内直连, 国外走代理");
        return {QStringLiteral("connected"), QStringLiteral("success"), QStringLiteral("已连接"), via + QStringLiteral(" · ") + mode, {}};
    }
    if (s.tunEnabled) {
        const QString why = s.tunActiveReason == QLatin1String("withheld") ? QStringLiteral("TUN 被暂缓了 (别的 TUN 或权限问题)")
                          : s.tunActiveReason == QLatin1String("device_down") ? QStringLiteral("TUN 网卡没有起来")
                          : QStringLiteral("TUN 还没生效");
        return off(QStringLiteral("tun_down"), why + QStringLiteral(", 程序都在直连"), QStringLiteral("checkup"));
    }
    if (s.systemProxyEnabled)
        return off(QStringLiteral("system_proxy_not_applied"),
                   QStringLiteral("系统代理开着, 但桌面 (%1) 读回来不是 hx-pxy 的端口, 程序还在直连").arg(desktopName(s.desktop)),
                   QStringLiteral("system_proxy"));
    return {QStringLiteral("not_taken_over"), QStringLiteral("warning"), QStringLiteral("未接管"),
            QStringLiteral("代理已就绪, 但系统代理和 TUN 都没开, 程序还在直连"), QStringLiteral("system_proxy")};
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

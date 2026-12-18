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
    if (reason == QLatin1String("foreign_tun"))
        return QStringLiteral("发现别的 TUN (%1), 先关掉它").arg(foreign.isEmpty() ? QStringLiteral("未知") : foreign.join(", "));
    return reason;
}

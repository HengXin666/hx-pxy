#include "daemon/upgrade_guard.h"

#include <QDir>

namespace hxpxy::daemon {

QStringList regressions(const HealthSnapshot &before, const HealthSnapshot &after) {
    QStringList out;
    if (before.ready && !after.ready) out << QStringLiteral("hx-pxyd 未就绪 (/health/ready)");
    if (before.dataplaneRunning && !after.dataplaneRunning) out << QStringLiteral("Mihomo 没有运行");
    if (before.tunActive && !after.tunActive) out << QStringLiteral("TUN 不再生效");
    if (before.proxyOk && !after.proxyOk) out << QStringLiteral("经代理的请求失败");
    return out;
}

QString describe(const HealthSnapshot &s) {
    return QStringLiteral("ready=%1 mihomo=%2 pid=%3 tun=%4 proxy=%5")
        .arg(int(s.ready))
        .arg(s.dataplaneRunning ? (s.mihomoVersion.isEmpty() ? QStringLiteral("?") : s.mihomoVersion) : QStringLiteral("-"))
        .arg(s.mihomoPid)
        .arg(int(s.tunActive))
        .arg(int(s.proxyOk));
}

QStringList trustedSetcapArgs(const QString &binDir, bool withMihomo) {
    const QDir bin(binDir);
    const QStringList daemon{QStringLiteral("cap_net_admin=+ep"), bin.filePath(QStringLiteral("hx-pxyd"))};
    if (!withMihomo) return daemon;
    return QStringList{QStringLiteral("cap_net_admin,cap_net_bind_service=+ep"), bin.filePath(QStringLiteral("mihomo"))} +
           daemon;
}

} // namespace hxpxy::daemon

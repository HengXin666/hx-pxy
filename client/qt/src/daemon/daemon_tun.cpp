// 启用 TUN 权限 (pkexec setcap) for the client's own hx-pxyd and Mihomo, and the file-capability read it decides
// by. Split out of daemon_launcher.cpp; same class (daemon_launcher.h).
#include "daemon/daemon_launcher.h"

#include <QDir>
#include <QFile>
#include <QtEndian>
#include <cstring>
#include <memory>
#include <sys/xattr.h>

namespace hxpxy::daemon {

namespace {

constexpr unsigned kCapNetAdmin = 12;

// struct vfs_cap_data: a 32-bit magic/version word, then {permitted, inheritable} pairs, low word first
// (internal/dataplane/mihomo/tun_availability.go capabilityPermitted reads it the same way).
bool permits(const QByteArray &raw, unsigned bit) {
    const int offset = 4 + int(bit / 32) * 8;
    if (raw.size() < 12 || raw.size() < offset + 4) return false;
    quint32 permitted = 0;
    std::memcpy(&permitted, raw.constData() + offset, 4);
    return (qFromLittleEndian(permitted) & (1u << (bit % 32))) != 0;
}

} // namespace

bool ProcessRunner::hasNetAdminCapability(const QString &path) {
    QByteArray raw(64, '\0');
    const ssize_t n = ::getxattr(QFile::encodeName(path).constData(), "security.capability", raw.data(), raw.size());
    if (n <= 0) return false;
    raw.truncate(int(n));
    return permits(raw, kCapNetAdmin);
}

// One prompt either way. Mihomo without CAP_NET_ADMIN: setcap both files and restart with the stop marker, since
// Mihomo only gains it when exec'd again. Mihomo already capable (only hx-pxyd lost it, an update replaced its
// copy): setcap hx-pxyd alone and restart hx-pxyd only; Mihomo, its TUN and every connection stay (#109).
void DaemonLauncher::enableTun() {
    if (!m_plan.managed() || m_tunBusy) return;
    m_tunBusy = true;
    emit changed();
    const QString mihomo = QDir(m_plan.binDir).filePath(QStringLiteral("mihomo"));
    // hx-pxyd needs CAP_NET_ADMIN for the TUN bypass ip rules
    const QString daemon = QDir(m_plan.binDir).filePath(QStringLiteral("hx-pxyd"));
    auto daemonOnly = std::make_shared<bool>(false);
    runInWorker(
        [this, mihomo, daemon, daemonOnly]() -> QString {
            *daemonOnly = m_runner->hasNetAdminCapability(mihomo);
            const QStringList args = *daemonOnly
                                         ? QStringList{QStringLiteral("setcap"), QStringLiteral("cap_net_admin=+ep"), daemon}
                                         : QStringList{QStringLiteral("setcap"),
                                                       QStringLiteral("cap_net_admin,cap_net_bind_service=+ep"), mihomo,
                                                       QStringLiteral("cap_net_admin=+ep"), daemon};
            QString out;
            const int rc = m_runner->run(QStringLiteral("pkexec"), args, 180000, &out);
            if (rc != 0)
                return rc == 126 ? QStringLiteral("已取消授权")
                                 : QStringLiteral("pkexec setcap 失败 (%1): %2").arg(rc).arg(out.trimmed().left(300));
            if (!*daemonOnly) requestDataPlaneStop();
            emit restartExpected();
            return launchBlocking(true, true);
        },
        [this, daemonOnly](const QString &error) {
            m_tunBusy = false;
            emit changed();
            emit tunSetupFinished(error.isEmpty(),
                                  !error.isEmpty() ? error
                                  : *daemonOnly    ? QStringLiteral("已授予 TUN 权限, 守护进程已重启 (连接不中断)")
                                                   : QStringLiteral("已授予 TUN 权限, 守护进程已重启"));
        });
}

} // namespace hxpxy::daemon

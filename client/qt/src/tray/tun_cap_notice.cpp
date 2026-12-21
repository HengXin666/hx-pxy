#include "tray/tun_cap_notice.h"

#include <QFileInfo>

namespace tray {

namespace {
const QLatin1String kNoCapability("no_capability");
}

bool bypassCapMissing(const api::Status &s) { return s.tunBypassReason == kNoCapability; }

bool tunCapMissing(const api::Status &s) { return s.tunReason == kNoCapability || bypassCapMissing(s); }

QString daemonBinaryKey(const QString &path) {
    if (path.isEmpty()) return {};
    const QFileInfo fi(path);
    if (!fi.isFile()) return {};
    return QStringLiteral("%1:%2").arg(fi.size()).arg(fi.lastModified().toMSecsSinceEpoch());
}

bool shouldNotifyTunCap(bool managed, const QString &bypassReason, const QString &binaryKey,
                        const QString &notifiedKey) {
    if (!managed || bypassReason != kNoCapability || binaryKey.isEmpty()) return false;
    return binaryKey != notifiedKey;
}

QString tunCapNoticeTitle() { return QStringLiteral("TUN 权限缺失"); }

QString tunCapNoticeText() {
    return QStringLiteral("服务端多半刚更新过, 局域网与直连绕行规则没有生效; 右键托盘「启用 TUN 权限…」重新授权");
}

}  // namespace tray

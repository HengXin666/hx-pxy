// TUN capability lost (issue #89): when the AppImage update replaces the stable copy dataDir/bin/hx-pxyd its file
// capability is gone, /status reports tun.bypassReason == "no_capability" and the LAN / direct bypass ip rules are
// not written. The 概览 banner and the tray's 「启用 TUN 权限…」 offer the existing pkexec setcap
// (DaemonLauncher::enableTun); the tray says so once per daemon binary, keyed in AppSettings (tunCapNoticeKey).
#pragma once

#include <QString>

#include "api/types.h"

namespace tray {

// hx-pxyd lacks CAP_NET_ADMIN: the bypass ip rules cannot be written (tun.bypassReason)
bool bypassCapMissing(const api::Status &s);
// Any missing capability 「启用 TUN 权限…」 fixes: Mihomo cannot create the TUN (tun.reason), or the above
bool tunCapMissing(const api::Status &s);

// Identity of the daemon binary on disk, "<size>:<mtime ms>"; empty when it is not there. The launcher replaces the
// stable copy (new file, new mtime) exactly when its content changed, and setcap leaves the mtime alone.
QString daemonBinaryKey(const QString &path);

// Whether to show the one-time tray notification: our own daemon, missing the capability, and a binary other than
// the one it was last shown for (notifiedKey). An unknown binary (empty key) never notifies.
bool shouldNotifyTunCap(bool managed, const QString &bypassReason, const QString &binaryKey,
                        const QString &notifiedKey);

QString tunCapNoticeTitle();
QString tunCapNoticeText();

}  // namespace tray

// Lossless daemon updates: what the launcher compares before and after it swaps hx-pxyd / Mihomo, and the one
// privileged command it runs on the new files before anything runs them. Pure functions only;
// daemon_update.cpp carries them out.
// Why: a swapped-in binary is a new inode without the setcap, so TUN silently fell back, and nothing noticed a
// worse daemon after a swap (2026-12-27).
#pragma once

#include <QString>
#include <QStringList>

namespace hxpxy::daemon {

// One reading of the daemon of ours, taken before a swap and again after it. A field a reading could not get
// stays at its default, which is the "not working" value.
struct HealthSnapshot {
    bool ready = false;            // GET <base>/health/ready answered 200
    bool dataplaneRunning = false; // client/status dataplane.running
    QString mihomoVersion;         // client/status dataplane.version
    qint64 mihomoPid = 0;          // runtime/mihomo.pid, only while that process exists
    bool tunActive = false;        // client/status tun.active
    int mixedPort = 0;             // client/status ports.mixed
    bool proxyOk = false;          // a request through the mixed port answered 204
};

// What got worse from before to after, in words for the log; empty when nothing did. Only what worked before
// counts: a swap is never blamed for a proxy request that already failed (offline, every node down).
QStringList regressions(const HealthSnapshot &before, const HealthSnapshot &after);
// One line for the log: "ready=1 mihomo=v1.19.29 pid=123 tun=1 proxy=1".
QString describe(const HealthSnapshot &s);

// The setcap arguments, exactly the two command lines HX-ArchGuard's trust.toml allowlists for hx-pxy
// (entries hx-pxy-tun and hx-pxy-tun-daemon), so the polkit agent approves them without a card:
//   withMihomo: cap_net_admin,cap_net_bind_service=+ep <bin>/mihomo cap_net_admin=+ep <bin>/hx-pxyd
//   otherwise:  cap_net_admin=+ep <bin>/hx-pxyd
// They name the final paths, so the new copies are renamed in first (nothing runs them until the grant is
// verified) and renamed back when the grant fails. binDir should be canonical (no symlinks).
QStringList trustedSetcapArgs(const QString &binDir, bool withMihomo);
// The suffixes of the staged copy and of the last good copy kept for a rollback (a hard link: same inode,
// so it keeps its capabilities).
inline constexpr char kStagedSuffix[] = ".new";
inline constexpr char kPreviousSuffix[] = ".old";
// File in the bin dir naming a bundle whose swap was rolled back; that bundle is not swapped in again.
inline constexpr char kRejectedName[] = "update-rejected";

} // namespace hxpxy::daemon

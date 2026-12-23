// Which hx-pxyd the client talks to, and how to start the one bundled in the AppImage. Pure functions only,
// so the decision is unit-tested without processes or sockets; daemon_launcher.h carries it out.
// Why: .agents/notes/implemented/feature/2026-12-19-client-appimage.md
#pragma once

#include <QList>
#include <QPair>
#include <QByteArray>
#include <QString>
#include <functional>
#include <optional>
#include <utility>

namespace hxpxy::daemon {

// The desktop daemon's management port (docs/CLIENT.md「客户端托管守护进程」): other local services (HX-BCP, ...)
// use it, so the client's own unit listens here whenever the port is free (issue #87).
inline constexpr char kDefaultUrl[] = "http://127.0.0.1:19090";
inline constexpr char kDefaultListen[] = "127.0.0.1:19090";
// Fallback only: where the client's unit listens when 19090 is taken by something that is not a client-layer
// hx-pxyd (a server-profile daemon, another program).
inline constexpr char kBundledListen[] = "127.0.0.1:19390";
inline constexpr char kUnitName[] = "hx-pxy-client-daemon.service";
// hx-pxyd leaves Mihomo running when it exits, for the next hx-pxyd to adopt with every connection intact; this
// file in its data dir makes that exit stop Mihomo too (mihomo.StopOnExitMarkerName).
inline constexpr char kStopMarkerName[] = "dataplane.stop-on-exit";

// What a probe of <url>/health/live (1.5 s), then <url>/api/v1/system/info (no token) found. A daemon whose
// system/info lists `features` decides by the "client" feature; an older one (no features, or 401) by
// <url>/api/v1/client/status: 404 is a server.
enum class Backend {
    None,   // no answer / not hx-pxyd
    Server, // live, but without the client layer: useless to this client
    Client, // live and serving the client layer (/api/v1/client/*)
};

struct Probe {
    Probe(Backend b = Backend::None, QString token = {}, bool advertised = false)
        : backend(b), tokenFile(std::move(token)), tokenAdvertised(advertised) {}
    Backend backend;
    QString tokenFile;          // system/info client_token_file, only when this user can read it
    bool tokenAdvertised;       // system/info named a token file (readable or not)
    QString version;            // system/info version as the daemon says it ("client-v0.3.16", "dev"), may be empty
    bool schemaNewer = false;   // system/info schema_newer: its database is newer than it (read-only safe mode)
};

struct Inputs {
    QString urlEnv;        // HX_PXY_URL
    QString tokenFileEnv;  // HX_PXY_CLIENT_TOKEN_FILE (AppSettings reads it itself; here it only counts as "have a token")
    QString settingsUrl;   // 设置 page override
    QString xdgDataHome;   // XDG_DATA_HOME (may be empty)
    QString home;          // $HOME
    QString bundleBinDir;  // $APPDIR/usr/bin, or the executable's directory; where hx-pxyd and mihomo ship
    bool bundleHasDaemon = false; // bundleBinDir/hx-pxyd and bundleBinDir/mihomo both exist
    QString clientVersion; // HXPXY_VERSION: the bundled hx-pxyd is built from the same version (client-v<version>)
};

struct Probes {
    Backend atDefault = Backend::None; // kDefaultUrl
    Backend atBundled = Backend::None; // http://kBundledListen
    QString defaultTokenFile;          // readable token file advertised by kDefaultUrl
    bool defaultTokenAdvertised = false;
    // Nothing listens on kDefaultListen (a bind test). Only consulted when atDefault is None: a port that
    // answers no /health/live but cannot be bound belongs to some other program.
    bool defaultPortFree = true;
    // what the daemon on each port says it is (version, schema_newer), for replaceRule
    QString defaultVersion, bundledVersion;
    bool defaultSchemaNewer = false, bundledSchemaNewer = false;
};

enum class Action {
    UseOverride,    // HX_PXY_URL or the 设置 address: never start anything (外部实例)
    UseExisting,    // an hx-pxyd with the client layer that is not ours already answers on 19090 (外部实例)
    UseBundled,     // our daemon already answers (19090, or the 19390 fallback): unit from an earlier session
    LaunchBundled,  // start it (or move it to 19090 when it still runs on the fallback port)
    Unavailable,    // nothing answers and there is no bundle (source build): behave as before
};

struct Plan {
    Action action = Action::Unavailable;
    QString baseUrl;   // empty: leave AppSettings' own resolution alone
    QString tokenFile; // empty: leave AppSettings' own resolution alone
    QString dataDir;   // bundled daemon's data dir
    QString binDir;    // stable copies: dataDir/bin (survive AppImage remounts and updates)
    QString listen;    // HX_PXY_LISTEN of our daemon: kDefaultListen, or kBundledListen as the fallback
    QString reason;    // one line for the log and the 设置 page
    // UseBundled only: the running daemon is kept as it is (replaceRule said no): no copies, no restart
    bool keepDaemon = false;
    QString daemonVersion; // what the running daemon of ours said it is, empty when unknown
    bool managed() const { return action == Action::UseBundled || action == Action::LaunchBundled; }
};

// For the 设置 page and the connection banner: "managed" (由客户端托管), "external" (外部实例, 不受客户端管理),
// or "none" (nothing usable).
QString ownership(const Plan &plan);
QString ownershipText(const Plan &plan);

// Reads a GET /api/v1/system/info body. nullopt when it does not list `features` (a daemon older than the
// client-unify change): the caller falls back to the client/status probe. "client" in features is a Client
// whose client_token_file is kept only when readable(path) says this user can read it.
std::optional<Probe> probeFromSystemInfo(const QByteArray &body, const std::function<bool(const QString &)> &readable);

// "client-v0.3.16" / "v0.3.16" / "0.3.16" -> "0.3.16"; anything else (dev, empty) as it is.
QString normalizedVersion(const QString &version);
// Whether normalizedVersion is a release (dotted numbers): only those are ordered against each other.
bool isReleaseVersion(const QString &version);

// Whether the bundle may replace the daemon of ours that runs now (#111). Allowed: the copies are refreshed when
// their content differs (a newer release, or the same version with another build: a dev build). The others keep
// the running daemon as it is: it is a newer release than the bundle (never downgrade), or its database is newer
// than it (schema_newer). An unknown running version (dev, a daemon before versions were compared) is Allowed.
enum class Replace { Allowed, KeepNewer, KeepSchemaNewer };
Replace replaceRule(const QString &bundledVersion, const QString &runningVersion, bool schemaNewer);

// $XDG_DATA_HOME/hx-pxy-client, default ~/.local/share/hx-pxy-client
QString dataDirFor(const QString &xdgDataHome, const QString &home);
// Everything the probes do not decide is in Inputs; the only side effect is none.
// Probes are only consulted when there is no override; atBundled only when atDefault is not a client.
Plan decide(const Inputs &in, const Probes &probes);
// Environment for the bundled hx-pxyd (also written into the systemd unit), sorted by key.
QList<QPair<QString, QString>> daemonEnvironment(const Plan &plan);
// The systemd --user unit for the bundled daemon. KillMode=process: a restart or stop signals hx-pxyd only, so
// Mihomo (its own session) keeps serving until hx-pxyd decides otherwise. ExecStop writes the stop marker only
// while the user manager itself is stopping (logout, shutdown), so that exit also stops Mihomo and hx-pxyd
// restores the system proxy; a plain `systemctl --user restart` (lossless update) leaves Mihomo running.
QString unitText(const Plan &plan);
// plan.dataDir/kStopMarkerName
QString stopMarkerPath(const Plan &plan);

} // namespace hxpxy::daemon

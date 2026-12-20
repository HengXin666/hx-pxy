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

// The desktop daemon: the server-profile hx-pxyd with HX_PXY_CLIENT_LAYER=1 (docs/CLIENT_UNIFY.md §4). It
// stays on 19090 because other local services (HX-BCP, ...) already use that management port.
inline constexpr char kDefaultUrl[] = "http://127.0.0.1:19090";
// Fallback only: started when nothing usable answers on 19090.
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
};

struct Inputs {
    QString urlEnv;        // HX_PXY_URL
    QString tokenFileEnv;  // HX_PXY_CLIENT_TOKEN_FILE (AppSettings reads it itself; here it only counts as "have a token")
    QString settingsUrl;   // 设置 page override
    QString xdgDataHome;   // XDG_DATA_HOME (may be empty)
    QString home;          // $HOME
    QString bundleBinDir;  // $APPDIR/usr/bin, or the executable's directory; where hx-pxyd and mihomo ship
    bool bundleHasDaemon = false; // bundleBinDir/hx-pxyd and bundleBinDir/mihomo both exist
};

struct Probes {
    Backend atDefault = Backend::None; // kDefaultUrl
    Backend atBundled = Backend::None; // http://kBundledListen
    QString defaultTokenFile;          // readable token file advertised by kDefaultUrl
    bool defaultTokenAdvertised = false;
};

enum class Action {
    UseOverride,    // HX_PXY_URL or the 设置 address: never start anything
    UseExisting,    // an hx-pxyd with the client layer already answers on 19090
    UseBundled,     // our bundled daemon already answers on 19390 (unit from an earlier session)
    LaunchBundled,  // start it
    Unavailable,    // nothing answers and there is no bundle (source build): behave as before
};

struct Plan {
    Action action = Action::Unavailable;
    QString baseUrl;   // empty: leave AppSettings' own resolution alone
    QString tokenFile; // empty: leave AppSettings' own resolution alone
    QString dataDir;   // bundled daemon's data dir
    QString binDir;    // stable copies: dataDir/bin (survive AppImage remounts and updates)
    QString reason;    // one line for the log and the 设置 page
    bool managed() const { return action == Action::UseBundled || action == Action::LaunchBundled; }
};

// Reads a GET /api/v1/system/info body. nullopt when it does not list `features` (a daemon older than the
// client-unify change): the caller falls back to the client/status probe. "client" in features is a Client
// whose client_token_file is kept only when readable(path) says this user can read it.
std::optional<Probe> probeFromSystemInfo(const QByteArray &body, const std::function<bool(const QString &)> &readable);

// $XDG_DATA_HOME/hx-pxy-client, default ~/.local/share/hx-pxy-client
QString dataDirFor(const QString &xdgDataHome, const QString &home);
// Everything the probes do not decide is in Inputs; the only side effect is none.
// Probes are only consulted when there is no override; atBundled only when atDefault is not a client.
Plan decide(const Inputs &in, const Probes &probes);
// Environment for the bundled hx-pxyd (also written into the systemd unit), sorted by key.
QList<QPair<QString, QString>> daemonEnvironment(const Plan &plan);
// The systemd --user unit for the bundled daemon. KillMode=process: a restart or stop signals hx-pxyd only, so
// Mihomo (its own session) keeps serving until hx-pxyd decides otherwise.
QString unitText(const Plan &plan);
// plan.dataDir/kStopMarkerName
QString stopMarkerPath(const Plan &plan);

} // namespace hxpxy::daemon

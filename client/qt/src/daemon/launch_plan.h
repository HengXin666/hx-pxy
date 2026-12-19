// Which hx-pxyd the client talks to, and how to start the one bundled in the AppImage. Pure functions only,
// so the decision is unit-tested without processes or sockets; daemon_launcher.h carries it out.
// Why: .agents/notes/implemented/feature/2026-12-19-client-appimage.md
#pragma once

#include <QList>
#include <QPair>
#include <QString>

namespace hxpxy::daemon {

inline constexpr char kDefaultUrl[] = "http://127.0.0.1:19090";
// Not 19090: the same machine may already run a server-profile hx-pxyd there.
inline constexpr char kBundledListen[] = "127.0.0.1:19390";
inline constexpr char kUnitName[] = "hx-pxy-client-daemon.service";

// What a probe of <url>/health/live (1.5 s) and <url>/api/v1/client/status (no token) found.
enum class Backend {
    None,   // no answer / not hx-pxyd
    Server, // live, but the client routes 404: a server-profile hx-pxyd, useless to this client
    Client, // live and the client routes exist (401 without the token)
};

struct Inputs {
    QString urlEnv;        // HX_PXY_URL
    QString settingsUrl;   // 设置 page override
    QString xdgDataHome;   // XDG_DATA_HOME (may be empty)
    QString home;          // $HOME
    QString bundleBinDir;  // $APPDIR/usr/bin, or the executable's directory; where hx-pxyd and mihomo ship
    bool bundleHasDaemon = false; // bundleBinDir/hx-pxyd and bundleBinDir/mihomo both exist
};

struct Probes {
    Backend atDefault = Backend::None; // kDefaultUrl
    Backend atBundled = Backend::None; // http://kBundledListen
};

enum class Action {
    UseOverride,    // HX_PXY_URL or the 设置 address: never start anything
    UseExisting,    // a client-profile hx-pxyd already answers on 19090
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

// $XDG_DATA_HOME/hx-pxy-client, default ~/.local/share/hx-pxy-client
QString dataDirFor(const QString &xdgDataHome, const QString &home);
// Everything the probes do not decide is in Inputs; the only side effect is none.
// Probes are only consulted when there is no override; atBundled only when atDefault is not a client.
Plan decide(const Inputs &in, const Probes &probes);
// Environment for the bundled hx-pxyd (also written into the systemd unit), sorted by key.
QList<QPair<QString, QString>> daemonEnvironment(const Plan &plan);
// The systemd --user unit for the bundled daemon.
QString unitText(const Plan &plan);

} // namespace hxpxy::daemon

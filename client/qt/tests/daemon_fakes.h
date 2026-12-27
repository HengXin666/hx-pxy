// Shared fakes for the daemon launcher tests: processes, the port check and the probes are injected, so nothing
// here starts a real process or binds a real port.
#pragma once

#include <QFile>
#include <QMutex>
#include <QRegularExpression>
#include <QStringList>
#include <atomic>
#include <functional>

#include "daemon/daemon_launcher.h"
#include "daemon/launch_plan.h"

namespace hxpxy::daemon::testing {

class FakeRunner : public ProcessRunner {
public:
    mutable QMutex mu;
    QStringList log;          // "program arg arg"
    bool systemd = true;      // systemctl --user show-environment
    bool active = false;      // is-active, flips true on restart
    bool defaultFree = true;  // canListen(127.0.0.1:19090)
    int pkexecCode = 0;
    QString pkexecOutput;
    bool mihomoCapable = false; // hasNetAdminCapability(.../mihomo)
    QString listen;           // HX_PXY_LISTEN of the daemon this fake "started" (unit restart or detached)
    QList<QPair<QString, QString>> detachedEnv;
    QString detachedProgram, detachedWorkdir;

    int run(const QString &program, const QStringList &args, int, QString *output) override {
        QMutexLocker l(&mu);
        log << (program + ' ' + args.join(' '));
        if (output) output->clear();
        if (program == "pkexec") {
            if (output) *output = pkexecOutput;
            return pkexecCode;
        }
        if (args.contains("show-environment")) return systemd ? 0 : 1;
        if (args.contains("is-active")) return active ? 0 : 3;
        if (args.contains("restart")) {
            if (restartFails && restartFails()) {
                active = false;
                if (output) *output = "Job for hx-pxy-client-daemon.service failed";
                return 1;
            }
            active = true;
            QFile unit(DaemonLauncher::unitPath());
            if (unit.open(QIODevice::ReadOnly)) {
                const auto m = QRegularExpression("HX_PXY_LISTEN=([^\"\\n]+)").match(QString::fromUtf8(unit.readAll()));
                listen = m.captured(1);
            }
        }
        if (args.contains("stop")) active = false;
        return 0;
    }
    bool startDetached(const QString &program, const QList<QPair<QString, QString>> &env, const QString &workdir,
                       const QString &, qint64 *pid) override {
        QMutexLocker l(&mu);
        log << ("detached " + program);
        detachedProgram = program;
        detachedEnv = env;
        detachedWorkdir = workdir;
        for (const auto &[k, v] : env)
            if (k == "HX_PXY_LISTEN") listen = v;
        *pid = 4242424;
        return true;
    }
    std::function<bool()> restartFails; // systemctl --user restart fails while this says so (a broken binary)
    bool grantOnSetcap = true;  // a pkexec setcap that returns 0 gives its absolute path arguments the capability
    QStringList granted;
    bool hasNetAdminCapability(const QString &path) override {
        QMutexLocker l(&mu);
        return (path.endsWith("/mihomo") && mihomoCapable) || granted.contains(path);
    }
    // pkexec setcap: logged as "pkexec setcap <args>"; the real one resolves both tools to absolute paths
    int runPrivileged(const QStringList &setcapArgs, int, QString *output) override {
        QMutexLocker l(&mu);
        log << ("pkexec setcap " + setcapArgs.join(' '));
        if (output) *output = pkexecOutput;
        if (pkexecCode == 0 && grantOnSetcap)
            for (const QString &a : setcapArgs)
                if (a.startsWith('/')) granted << a;
        return pkexecCode;
    }
    // readings of the daemon for the post-swap watch; healthy (and unchanged) unless a test says otherwise
    std::function<HealthSnapshot(int reading)> health;
    std::atomic_int healthReadings{0};
    HealthSnapshot readHealth(const QString &, const QString &, const QString &) override {
        const int n = healthReadings++;
        if (health) return health(n);
        HealthSnapshot s;
        s.ready = s.dataplaneRunning = s.tunActive = s.proxyOk = true;
        s.mihomoVersion = "v1.19.29";
        s.mihomoPid = 100;
        return s;
    }
    bool canListen(const QString &hostPort) override {
        return hostPort != QLatin1String(kDefaultListen) || defaultFree;
    }
    bool saw(const QString &needle) const {
        QMutexLocker l(&mu);
        for (const QString &c : log)
            if (c.contains(needle)) return true;
        return false;
    }
    QString startedUrl() const {
        QMutexLocker l(&mu);
        return listen.isEmpty() ? QString() : "http://" + listen;
    }
};

// Probes answer from a table; the address the fake runner started a daemon on turns into a client.
struct FakeProbes {
    Backend atDefault = Backend::None;
    Backend atBundled = Backend::None;
    FakeRunner *runner = nullptr;
    QString defaultToken; // readable token file advertised on 19090
    QString defaultVersion; // system/info version on 19090
    bool defaultSchemaNewer = false;
    int calls = 0;
    Prober prober() {
        return [this](const QString &url, QObject *, std::function<void(Probe)> done) {
            ++calls;
            if (runner && url == runner->startedUrl()) return done(Probe(Backend::Client));
            if (url == QLatin1String(kDefaultUrl)) {
                Probe p(atDefault, defaultToken, !defaultToken.isEmpty());
                p.version = defaultVersion;
                p.schemaNewer = defaultSchemaNewer;
                return done(p);
            }
            done(atBundled);
        };
    }
};

inline QString env(const QList<QPair<QString, QString>> &list, const QString &key) {
    for (const auto &[k, v] : list)
        if (k == key) return v;
    return {};
}

} // namespace hxpxy::daemon::testing

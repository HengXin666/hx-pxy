// Carries out launch_plan.h: probes the backends, copies hx-pxyd and mihomo out of the AppImage into the data
// dir, runs them under a systemd --user unit (or detached when there is no user manager), stops them on
// 退出, and offers the one-time "启用 TUN 权限" (pkexec setcap). Exposed to QML as `daemon`.
#pragma once

#include <QObject>
#include <QStringList>
#include <QThreadPool>
#include <atomic>
#include <functional>
#include <optional>

#include "daemon/launch_plan.h"
#include "daemon/upgrade_guard.h"

namespace hxpxy::daemon {

// Process side effects, injectable for tests. run() blocks (it is called off the GUI thread).
class ProcessRunner {
public:
    virtual ~ProcessRunner() = default;
    // Exit code, or -1 when it could not start / timed out; stdout+stderr into *output.
    virtual int run(const QString &program, const QStringList &args, int timeoutMs, QString *output = nullptr);
    // Detached child with the current environment plus env, cwd workdir, output appended to logFile.
    virtual bool startDetached(const QString &program, const QList<QPair<QString, QString>> &env,
                               const QString &workdir, const QString &logFile, qint64 *pid);
    // Whether "host:port" can be bound right now (bind and release at once; no service is started).
    virtual bool canListen(const QString &hostPort);
    // Whether the file's capability xattr (getcap) permits CAP_NET_ADMIN (daemon_tun.cpp).
    virtual bool hasNetAdminCapability(const QString &path);
    // pkexec <setcap> <setcapArgs...>, both tools by canonical absolute path (daemon_tun.cpp), so the polkit agent
    // sees one exact program and argv it can allowlist.
    virtual int runPrivileged(const QStringList &setcapArgs, int timeoutMs, QString *output = nullptr);
    // One reading of our daemon (daemon_update.cpp): /health/ready, client/status with the token, runtime/mihomo.pid,
    // and a request through the mixed port. Blocking, bounded (about 12 s at worst).
    virtual HealthSnapshot readHealth(const QString &baseUrl, const QString &tokenFile, const QString &runtimeDir);
};

// Probe of one base URL; calls done(result) on the GUI thread.
using Prober = std::function<void(const QString &baseUrl, QObject *context, std::function<void(Probe)> done)>;

class DaemonLauncher : public QObject {
    Q_OBJECT
    Q_PROPERTY(QString state READ state NOTIFY changed) // probing | launching | ready
    Q_PROPERTY(QString message READ message NOTIFY changed)
    Q_PROPERTY(bool managed READ managed NOTIFY changed)
    Q_PROPERTY(bool tunBusy READ tunBusy NOTIFY changed)
    // Set when pkexec found no polkit agent to ask with (none running, e.g. plasma-polkit-agent masked): the same
    // setcap to run in a terminal with sudo, then the restart that applies it. Empty otherwise.
    Q_PROPERTY(QString tunManualCommand READ tunManualCommand NOTIFY changed)
    // managed | external | none, and its words: 由客户端托管 / 外部实例 (不受客户端管理)
    Q_PROPERTY(QString ownership READ ownership NOTIFY changed)
    Q_PROPERTY(QString ownershipText READ ownershipText NOTIFY changed)
    Q_PROPERTY(bool ensuring READ ensuring NOTIFY changed)
    // Why the bundle's daemon is not the one running (authorisation declined, a swap rolled back); empty otherwise.
    Q_PROPERTY(QString updateNote READ updateNote NOTIFY changed)
public:
    // How long the post-swap watch waits (daemon_update.cpp); tests shorten it.
    struct WatchTiming {
        int recoverMs = 30000;        // for the restarted daemon to be as good as before the swap
        int pollMs = 2000;            // between readings while recovering
        int steadyChecks = 3;         // readings that must then stay as good
        int steadyGapMs = 5000;       // between those readings
        int mihomoSwapMs = 660000;    // for hx-pxyd to replace a changed Mihomo (its drain is 10 min)
    };
    // runner: null uses the real one (owned). prober: empty uses defaultProber().
    DaemonLauncher(Inputs in, ProcessRunner *runner = nullptr, Prober prober = {}, QObject *parent = nullptr);
    ~DaemonLauncher() override;

    // HX_PXY_URL, HX_PXY_CLIENT_TOKEN_FILE, XDG_DATA_HOME, HOME, $APPDIR/usr/bin (else the executable's dir).
    static Inputs inputsFromEnvironment(const QString &settingsUrl);
    // GET /health/live within 1.5 s, then GET /api/v1/system/info without a token (features, client_token_file);
    // a daemon without features falls back to GET /api/v1/client/status: 404 means no client layer.
    static Prober defaultProber();
    // $XDG_CONFIG_HOME/systemd/user/hx-pxy-client-daemon.service
    static QString unitPath();

    // Probe, decide, launch when needed, then emit ready(plan) exactly once.
    void start();
    const Plan &plan() const { return m_plan; }
    bool viaSystemd() const { return m_viaSystemd; }

    QString state() const { return m_state; }
    QString message() const { return m_message; }
    bool managed() const { return m_plan.managed(); }
    bool tunBusy() const { return m_tunBusy; }
    QString tunManualCommand() const { return m_tunManualCommand; }
    QString ownership() const { return daemon::ownership(m_plan); }
    QString ownershipText() const { return daemon::ownershipText(m_plan); }
    bool ensuring() const { return m_ensuring; }
    QString updateNote() const { return m_updateNote; }
    void setWatchTiming(const WatchTiming &t) { m_timing = t; }

    // 退出: stop the bundled daemon and its Mihomo when they are ours (managed). Blocking, bounded.
    void stopIfManaged();
    // One time, on request (daemon_tun.cpp): pkexec setcap, then restart hx-pxyd. Mihomo is restarted too only when
    // it lacks CAP_NET_ADMIN itself (it gains it only when exec'd again); otherwise it keeps every connection.
    Q_INVOKABLE void enableTun();
    // The banner's 立即重试 while the daemon is ours: start the unit again when it is not running (refreshing the
    // copies and the unit file), wait for it, then emit ensured. A running, unchanged daemon is left alone.
    Q_INVOKABLE void ensureRunning();

signals:
    void ready(const hxpxy::daemon::Plan &plan);
    void changed();
    // Backend should re-read /status (reconnect) after this.
    void tunSetupFinished(bool ok, const QString &message);
    // After ensureRunning(); Backend should reconnect.
    void ensured(bool ok, const QString &message);
    // The launcher is about to restart the daemon it manages while the UI is connected (emitted from a worker
    // thread; receivers in the GUI thread get it queued): the stream's drop that follows is expected.
    void restartExpected();
    // The watch after a swap ended: ok, or it rolled back to the previous binaries (message says why).
    void updateChecked(bool ok, const QString &message);

private:
    void decideAndRun(const Probes &probes);
    // Worker thread: refresh the stable copies, then start the daemon unless it already runs unchanged.
    // Returns an error message; empty on success. *restarted (optional) is set when it (re)started the daemon.
    QString launchBlocking(bool alreadyRunning, bool forceRestart, bool *restarted = nullptr);
    // The part of launchBlocking after the swap: (re)start the unit, or the detached daemon.
    QString startOrRestart(bool alreadyRunning, bool restart, bool *restarted);
    void runInWorker(std::function<QString()> work, std::function<void(const QString &error)> then);
    // A swap in progress: which binaries were renamed in, and how the daemon was before.
    struct SwapRecord {
        QStringList swapped;
        HealthSnapshot before;
        QByteArray bundleKey;
    };
    // daemon_update.cpp. Stages the bundle's binaries that differ as <bin>/<name>.new, keeps the current ones as
    // <name>.old and renames the new ones in, then grants them the capability the current copies had (one pkexec,
    // the command line HX-ArchGuard allowlists) before anything runs them. *changed when it swapped anything. Declined authorisation or a rejected bundle: swaps nothing, no error.
    QString stageAndSwap(bool alreadyRunning, bool *changed);
    // After a launch job: runs the watch in the pool when that job swapped binaries of a running daemon.
    void startWatchIfSwapped();
    // Worker thread: compares the daemon with record.before and rolls back when it got worse; returns why.
    QString watchSwap(const SwapRecord &record);
    // Waits until nothing regressed, then requires it to stay so; returns the regressions that stuck, or empty.
    QStringList settle(const HealthSnapshot &before);
    void rollback(const SwapRecord &record, bool mihomoReplaced);
    // Renames the kept <name>.old copies back over the swapped ones and records the bundle as rejected.
    void restoreKept(const QStringList &swapped, const QByteArray &bundleKey);
    HealthSnapshot readHealthNow() const;
    QString bundleKey() const;
    bool sleepUnlessCancelled(int ms) const;
    bool systemdAvailable() const;
    bool unitActive() const;
    void stopDetached();
    // pid of our detached hx-pxyd from the pid file when that process still runs our copy; 0 otherwise.
    qint64 detachedPid() const;
    // Asks the next hx-pxyd exit to stop Mihomo too; without it a restart keeps Mihomo and its connections.
    void requestDataPlaneStop() const;
    QString pidFile() const;
    // Probes plan.baseUrl every 500 ms until a client answers; done(false) after attemptsLeft tries.
    void waitHealthy(int attemptsLeft, std::function<void(bool ok)> done);
    QString notReadyMessage() const;
    void setState(const QString &state, const QString &message);
    void finish();

    Inputs m_in;
    ProcessRunner *m_runner;
    bool m_ownsRunner;
    Prober m_prober;
    Plan m_plan;
    QString m_state = QStringLiteral("probing");
    QString m_message;
    bool m_viaSystemd = false;
    bool m_tunBusy = false;
    QString m_tunManualCommand;
    bool m_ensuring = false;
    bool m_emitted = false;
    QString m_updateNote;
    WatchTiming m_timing;
    std::optional<SwapRecord> m_swap; // set by a launch job, taken by startWatchIfSwapped
    QStringList m_lastSwapped;        // what the last stageAndSwap renamed in (worker thread only)
    std::atomic_bool m_cancel{false};
    QThreadPool m_pool; // worker jobs capture this; the destructor waits for them
};

} // namespace hxpxy::daemon

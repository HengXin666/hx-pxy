// Carries out launch_plan.h: probes the backends, copies hx-pxyd and mihomo out of the AppImage into the data
// dir, runs them under a systemd --user unit (or detached when there is no user manager), stops them on
// 退出, and offers the one-time "启用 TUN 权限" (pkexec setcap). Exposed to QML as `daemon`.
#pragma once

#include <QObject>
#include <QStringList>
#include <QThreadPool>
#include <functional>

#include "daemon/launch_plan.h"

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
public:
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

private:
    void decideAndRun(const Probes &probes);
    // Worker thread: refresh the stable copies, then start the daemon unless it already runs unchanged.
    // Returns an error message; empty on success. *restarted (optional) is set when it (re)started the daemon.
    QString launchBlocking(bool alreadyRunning, bool forceRestart, bool *restarted = nullptr);
    void runInWorker(std::function<QString()> work, std::function<void(const QString &error)> then);
    // Copies src to dst atomically when the content differs; true when it changed dst.
    static bool refreshCopy(const QString &src, const QString &dst, QString *error);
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
    QThreadPool m_pool; // worker jobs capture this; the destructor waits for them
};

} // namespace hxpxy::daemon

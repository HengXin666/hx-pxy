// Carries out launch_plan.h: probes the backends, copies hx-pxyd and mihomo out of the AppImage into the data
// dir, runs them under a systemd --user unit (or detached when there is no user manager), stops them on
// 退出 (还原代理), and offers the one-time "启用 TUN 权限" (pkexec setcap). Exposed to QML as `daemon`.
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
};

// Probe of one base URL; calls done(result) on the GUI thread.
using Prober = std::function<void(const QString &baseUrl, QObject *context, std::function<void(Probe)> done)>;

class DaemonLauncher : public QObject {
    Q_OBJECT
    Q_PROPERTY(QString state READ state NOTIFY changed) // probing | launching | ready
    Q_PROPERTY(QString message READ message NOTIFY changed)
    Q_PROPERTY(bool managed READ managed NOTIFY changed)
    Q_PROPERTY(bool tunBusy READ tunBusy NOTIFY changed)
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

    // 退出 (还原代理): stop the bundled daemon and its Mihomo when they are ours (managed). Blocking, bounded.
    void stopIfManaged();
    // One time, on request: pkexec setcap on the data-dir mihomo, then restart the daemon and its Mihomo so mihomo
    // re-execs with the capability.
    Q_INVOKABLE void enableTun();

signals:
    void ready(const hxpxy::daemon::Plan &plan);
    void changed();
    // Backend should re-read /status (reconnect) after this.
    void tunSetupFinished(bool ok, const QString &message);

private:
    void decideAndRun(const Probes &probes);
    // Worker thread: refresh the stable copies, then start the daemon unless it already runs unchanged.
    // Returns an error message; empty on success.
    QString launchBlocking(bool alreadyRunning, bool forceRestart);
    void runInWorker(std::function<QString()> work, std::function<void(const QString &error)> then);
    // Copies src to dst atomically when the content differs; true when it changed dst.
    static bool refreshCopy(const QString &src, const QString &dst, QString *error);
    bool systemdAvailable() const;
    bool unitActive() const;
    void stopDetached();
    // Asks the next hx-pxyd exit to stop Mihomo too; without it a restart keeps Mihomo and its connections.
    void requestDataPlaneStop() const;
    QString pidFile() const;
    void waitHealthy(int attemptsLeft);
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
    bool m_emitted = false;
    QThreadPool m_pool; // worker jobs capture this; the destructor waits for them
};

} // namespace hxpxy::daemon

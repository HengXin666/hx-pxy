#include "daemon/daemon_launcher.h"

#include <QCoreApplication>
#include <QCryptographicHash>
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QFutureWatcher>
#include <QNetworkAccessManager>
#include <QNetworkProxy>
#include <QNetworkReply>
#include <QProcess>
#include <QSaveFile>
#include <QTcpServer>
#include <QThread>
#include <QTimer>
#include <QUrl>
#include <QtConcurrent/QtConcurrentRun>
#include <csignal>
#include <memory>
#include <cstdio>
#include <sys/types.h>

namespace hxpxy::daemon {

namespace {

constexpr int kProbeTimeoutMs = 1500;
constexpr int kHealthAttempts = 30; // × 500 ms
const QStringList kBinaries{QStringLiteral("hx-pxyd"), QStringLiteral("mihomo")};
// AppRun's variables point into the AppImage mount, which goes away; the daemon must not inherit them.
const QStringList kAppImageEnv{QStringLiteral("LD_LIBRARY_PATH"), QStringLiteral("QT_PLUGIN_PATH"),
                               QStringLiteral("QML_IMPORT_PATH"), QStringLiteral("QML2_IMPORT_PATH"),
                               QStringLiteral("APPDIR"), QStringLiteral("APPIMAGE"), QStringLiteral("ARGV0"),
                               QStringLiteral("OWD")};

QByteArray sha256(const QString &path) {
    QFile f(path);
    if (!f.open(QIODevice::ReadOnly)) return {};
    QCryptographicHash h(QCryptographicHash::Sha256);
    h.addData(&f);
    return h.result();
}

QString systemctlError(const QString &what, const QString &out) {
    return QStringLiteral("systemctl --user %1 失败: %2").arg(what, out.trimmed().left(300));
}

} // namespace

int ProcessRunner::run(const QString &program, const QStringList &args, int timeoutMs, QString *output) {
    QProcess p;
    p.setProcessChannelMode(QProcess::MergedChannels);
    p.start(program, args);
    if (!p.waitForStarted(5000)) {
        if (output) *output = p.errorString();
        return -1;
    }
    const bool done = p.waitForFinished(timeoutMs);
    if (output) *output = QString::fromLocal8Bit(p.readAll());
    if (!done) {
        p.kill();
        p.waitForFinished(1000);
        return -1;
    }
    return p.exitStatus() == QProcess::NormalExit ? p.exitCode() : -1;
}

bool ProcessRunner::startDetached(const QString &program, const QList<QPair<QString, QString>> &env,
                                  const QString &workdir, const QString &logFile, qint64 *pid) {
    QProcess p;
    QProcessEnvironment e = QProcessEnvironment::systemEnvironment();
    for (const QString &k : kAppImageEnv) e.remove(k);
    for (const auto &[k, v] : env) e.insert(k, v);
    p.setProgram(program);
    p.setProcessEnvironment(e);
    p.setWorkingDirectory(workdir);
    p.setStandardOutputFile(logFile, QIODevice::Append);
    p.setStandardErrorFile(logFile, QIODevice::Append);
    return p.startDetached(pid);
}

bool ProcessRunner::canListen(const QString &hostPort) {
    const QUrl u(QStringLiteral("tcp://") + hostPort);
    QTcpServer s;
    const bool ok = s.listen(QHostAddress(u.host()), quint16(u.port()));
    s.close();
    return ok;
}

DaemonLauncher::DaemonLauncher(Inputs in, ProcessRunner *runner, Prober prober, QObject *parent)
    : QObject(parent),
      m_in(std::move(in)),
      m_runner(runner ? runner : new ProcessRunner),
      m_ownsRunner(!runner),
      m_prober(prober ? std::move(prober) : defaultProber()) {}

DaemonLauncher::~DaemonLauncher() {
    m_pool.waitForDone();
    if (m_ownsRunner) delete m_runner;
}

Inputs DaemonLauncher::inputsFromEnvironment(const QString &settingsUrl) {
    Inputs in;
    in.urlEnv = qEnvironmentVariable("HX_PXY_URL");
    in.tokenFileEnv = qEnvironmentVariable("HX_PXY_CLIENT_TOKEN_FILE");
    in.settingsUrl = settingsUrl;
    in.xdgDataHome = qEnvironmentVariable("XDG_DATA_HOME");
    in.home = QDir::homePath();
    // HX_PXY_BUNDLE_DIR: a directory with hx-pxyd and mihomo, to try the launcher from a source build
    in.bundleBinDir = qEnvironmentVariable("HX_PXY_BUNDLE_DIR");
    if (in.bundleBinDir.isEmpty() && !qEnvironmentVariableIsEmpty("APPDIR"))
        in.bundleBinDir = QDir(qEnvironmentVariable("APPDIR")).filePath(QStringLiteral("usr/bin"));
    if (in.bundleBinDir.isEmpty()) in.bundleBinDir = QCoreApplication::applicationDirPath();
    in.bundleHasDaemon = true;
    for (const QString &b : kBinaries)
        in.bundleHasDaemon = in.bundleHasDaemon && QFileInfo(QDir(in.bundleBinDir).filePath(b)).isExecutable();
    return in;
}

Prober DaemonLauncher::defaultProber() {
    return [](const QString &base, QObject *context, std::function<void(Probe)> done) {
        auto *nam = new QNetworkAccessManager(context);
        nam->setProxy(QNetworkProxy::NoProxy); // http_proxy may point at the very proxy we are about to start
        const auto request = [base](const QString &path) {
            QNetworkRequest r(QUrl(base + path));
            r.setTransferTimeout(kProbeTimeoutMs);
            return r;
        };
        // Older daemons without `features`: only the bundled port can be a client-profile daemon. An older
        // server profile (e.g. the HX-webx managed one on 19090) answers /api/v1/client/* with 401 from its
        // global auth before routing, which looked like a client and hijacked the app (2026-12-19).
        const bool bundledPort = QUrl(base).port() == QUrl(QStringLiteral("http://") + QLatin1String(kBundledListen)).port();
        const auto legacy = [=] {
            if (!bundledPort) {
                nam->deleteLater();
                return done(Backend::Server);
            }
            QNetworkReply *st = nam->get(request(QStringLiteral("/api/v1/client/status")));
            QObject::connect(st, &QNetworkReply::finished, context, [=] {
                st->deleteLater();
                nam->deleteLater();
                const int code = st->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
                done(code == 404 ? Backend::Server : code > 0 ? Backend::Client : Backend::None);
            });
        };
        QNetworkReply *live = nam->get(request(QStringLiteral("/health/live")));
        QObject::connect(live, &QNetworkReply::finished, context, [=] {
            live->deleteLater();
            if (live->error() != QNetworkReply::NoError ||
                live->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt() != 200) {
                nam->deleteLater();
                return done(Backend::None);
            }
            // A daemon still initialising answers 503 `starting` (#108): it is the same daemon, so ask again
            // shortly instead of judging it by the answer (a 503 would read as an older server profile).
            auto askInfo = std::make_shared<std::function<void(int)>>();
            *askInfo = [=](int triesLeft) {
                QNetworkReply *info = nam->get(request(QStringLiteral("/api/v1/system/info")));
                QObject::connect(info, &QNetworkReply::finished, context, [=] {
                    info->deleteLater();
                    const int code = info->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
                    const QByteArray body = info->readAll();
                    if (code == 503 && body.contains("\"starting\"") && triesLeft > 0) {
                        QTimer::singleShot(250, context, [askInfo, triesLeft] { (*askInfo)(triesLeft - 1); });
                        return;
                    }
                    const std::optional<Probe> probe =
                        code == 200 ? probeFromSystemInfo(body, [](const QString &path) {
                            return QFileInfo(path).isReadable();
                        })
                                    : std::nullopt;
                    *askInfo = nullptr; // break the self-reference
                    if (!probe) return legacy();
                    nam->deleteLater();
                    done(*probe);
                });
            };
            (*askInfo)(40); // up to ~10 s of starting
        });
    };
}

QString DaemonLauncher::unitPath() {
    QString base = qEnvironmentVariable("XDG_CONFIG_HOME");
    if (base.isEmpty()) base = QDir::homePath() + QStringLiteral("/.config");
    return base + QStringLiteral("/systemd/user/") + QLatin1String(kUnitName);
}

QString DaemonLauncher::pidFile() const { return QDir(m_plan.dataDir).filePath(QStringLiteral("hx-pxyd.pid")); }

void DaemonLauncher::setState(const QString &state, const QString &message) {
    m_state = state;
    m_message = message;
    emit changed();
}

void DaemonLauncher::start() {
    const Plan early = decide(m_in, {});
    if (early.action == Action::UseOverride) {
        m_plan = early;
        qInfo("[daemon] %s", qPrintable(m_plan.reason));
        return finish();
    }
    setState(QStringLiteral("probing"), QStringLiteral("正在寻找 hx-pxyd…"));
    // Both probes at once: the bundled port is only consulted when the default is not a client.
    auto probes = std::make_shared<Probes>();
    probes->defaultPortFree = m_runner->canListen(QLatin1String(kDefaultListen));
    auto pending = std::make_shared<int>(2);
    const auto arrived = [this, probes, pending] {
        if (--*pending == 0) decideAndRun(*probes);
    };
    m_prober(QString::fromLatin1(kDefaultUrl), this, [probes, arrived](Probe p) {
        probes->atDefault = p.backend;
        probes->defaultTokenFile = p.tokenFile;
        probes->defaultTokenAdvertised = p.tokenAdvertised;
        arrived();
    });
    m_prober(QStringLiteral("http://") + QLatin1String(kBundledListen), this, [probes, arrived](Probe p) {
        probes->atBundled = p.backend;
        arrived();
    });
}

void DaemonLauncher::decideAndRun(const Probes &probes) {
    m_plan = decide(m_in, probes);
    qInfo("[daemon] %s", qPrintable(m_plan.reason));
    if (!m_plan.managed()) return finish();
    const bool running = m_plan.action == Action::UseBundled;
    setState(QStringLiteral("launching"), running ? m_plan.reason : QStringLiteral("正在启动内置守护进程…"));
    auto restarted = std::make_shared<bool>(false);
    runInWorker([this, running, restarted] { return launchBlocking(running, false, restarted.get()); },
                [this, running, restarted](const QString &error) {
                    if (!error.isEmpty()) {
                        m_plan.reason = error;
                        qWarning("[daemon] %s", qPrintable(error));
                        return finish();
                    }
                    // Running and left alone: ready now. Restarted (a new bundle) or started: only once it answers,
                    // so Backend's first stream does not land in the restart gap (#109).
                    if (running && !*restarted) return finish();
                    if (running) setState(QStringLiteral("launching"), QStringLiteral("正在等待更新后的守护进程就绪…"));
                    waitHealthy(kHealthAttempts, [this](bool ok) {
                        if (!ok) {
                            m_plan.reason = notReadyMessage();
                            qWarning("[daemon] %s", qPrintable(m_plan.reason));
                        }
                        finish();
                    });
                });
}

void DaemonLauncher::runInWorker(std::function<QString()> work, std::function<void(const QString &)> then) {
    auto *watcher = new QFutureWatcher<QString>(this);
    connect(watcher, &QFutureWatcher<QString>::finished, this, [watcher, then] {
        watcher->deleteLater();
        then(watcher->result());
    });
    watcher->setFuture(QtConcurrent::run(&m_pool, std::move(work)));
}

bool DaemonLauncher::refreshCopy(const QString &src, const QString &dst, QString *error) {
    const QFileInfo s(src), d(dst);
    if (d.exists() && s.size() == d.size() && sha256(src) == sha256(dst)) return false;
    // New inode via rename: a running daemon keeps its old file, and setcap is only lost when content changed.
    const QString tmp = dst + QStringLiteral(".new");
    QFile::remove(tmp);
    if (!QFile::copy(src, tmp) ||
        !QFile::setPermissions(tmp, QFile::ReadOwner | QFile::WriteOwner | QFile::ExeOwner | QFile::ReadGroup |
                                        QFile::ExeGroup | QFile::ReadOther | QFile::ExeOther) ||
        ::rename(QFile::encodeName(tmp).constData(), QFile::encodeName(dst).constData()) != 0) {
        QFile::remove(tmp);
        *error = QStringLiteral("无法把 %1 复制到 %2").arg(src, dst);
        return false;
    }
    return true;
}

bool DaemonLauncher::systemdAvailable() const {
    return m_runner->run(QStringLiteral("systemctl"), {QStringLiteral("--user"), QStringLiteral("show-environment")},
                         5000) == 0;
}

bool DaemonLauncher::unitActive() const {
    return m_runner->run(QStringLiteral("systemctl"),
                         {QStringLiteral("--user"), QStringLiteral("is-active"), QStringLiteral("--quiet"),
                          QLatin1String(kUnitName)},
                         5000) == 0;
}

QString DaemonLauncher::launchBlocking(bool alreadyRunning, bool forceRestart, bool *restarted) {
    if (!QDir().mkpath(m_plan.binDir)) return QStringLiteral("无法创建 ") + m_plan.binDir;
    QFile::setPermissions(m_plan.dataDir, QFile::ReadOwner | QFile::WriteOwner | QFile::ExeOwner);
    bool changed = false;
    for (const QString &b : kBinaries) {
        QString error;
        changed |= refreshCopy(QDir(m_in.bundleBinDir).filePath(b), QDir(m_plan.binDir).filePath(b), &error);
        if (!error.isEmpty()) return error;
    }
    const bool restart = forceRestart || changed || !alreadyRunning;
    m_viaSystemd = systemdAvailable();
    if (m_viaSystemd) {
        const bool active = unitActive();
        if (alreadyRunning && !active && !restart) {
            // An earlier session started it detached; leave it unless it must restart.
            m_viaSystemd = false;
            return {};
        }
        // A detached daemon from an earlier session would hold the port and the data plane next to the unit.
        if (!active) stopDetached();
        const QString unit = unitText(m_plan);
        QFile old(unitPath());
        const bool same = old.open(QIODevice::ReadOnly) && QString::fromUtf8(old.readAll()) == unit;
        old.close();
        if (!same) {
            QDir().mkpath(QFileInfo(unitPath()).absolutePath());
            QSaveFile f(unitPath());
            if (!f.open(QIODevice::WriteOnly) || f.write(unit.toUtf8()) < 0 || !f.commit())
                return QStringLiteral("无法写入 ") + unitPath();
            QString out;
            if (m_runner->run(QStringLiteral("systemctl"), {QStringLiteral("--user"), QStringLiteral("daemon-reload")},
                              15000, &out) != 0)
                return systemctlError(QStringLiteral("daemon-reload"), out);
        }
        // A changed unit (another listen port, ...) only applies after a restart.
        if (restart || !active || !same) {
            QString out;
            // a unit that crashed past its start limit refuses a plain restart
            if (!active)
                m_runner->run(QStringLiteral("systemctl"),
                              {QStringLiteral("--user"), QStringLiteral("reset-failed"), QLatin1String(kUnitName)}, 5000);
            if (restarted) *restarted = true;
            if (m_runner->run(QStringLiteral("systemctl"),
                              {QStringLiteral("--user"), QStringLiteral("restart"), QLatin1String(kUnitName)}, 30000,
                              &out) != 0)
                return systemctlError(QStringLiteral("restart ") + QLatin1String(kUnitName), out);
        }
        return {};
    }
    if (!restart) return {};
    if (restarted) *restarted = true;
    stopDetached();
    qint64 pid = 0;
    if (!m_runner->startDetached(QDir(m_plan.binDir).filePath(QStringLiteral("hx-pxyd")), daemonEnvironment(m_plan),
                                 m_plan.dataDir, QDir(m_plan.dataDir).filePath(QStringLiteral("hx-pxyd.log")), &pid))
        return QStringLiteral("无法启动 ") + QDir(m_plan.binDir).filePath(QStringLiteral("hx-pxyd"));
    QFile f(pidFile());
    if (f.open(QIODevice::WriteOnly | QIODevice::Truncate)) f.write(QByteArray::number(pid));
    return {};
}

qint64 DaemonLauncher::detachedPid() const {
    QFile f(pidFile());
    if (!f.open(QIODevice::ReadOnly)) return 0;
    const qint64 pid = f.readAll().trimmed().toLongLong();
    if (pid <= 1) return 0;
    // Only our copy of hx-pxyd counts (pids get reused).
    const QString exe = QFile::symLinkTarget(QStringLiteral("/proc/%1/exe").arg(pid));
    const QString ours = QDir(m_plan.binDir).filePath(QStringLiteral("hx-pxyd"));
    return exe == ours || exe == ours + QStringLiteral(" (deleted)") ? pid : 0;
}

void DaemonLauncher::stopDetached() {
    const qint64 pid = detachedPid();
    QFile::remove(pidFile());
    if (pid <= 1) return;
    ::kill(pid_t(pid), SIGTERM);
    for (int i = 0; i < 100 && QFileInfo::exists(QStringLiteral("/proc/%1").arg(pid)); ++i) QThread::msleep(100);
}

void DaemonLauncher::waitHealthy(int attemptsLeft, std::function<void(bool)> done) {
    m_prober(m_plan.baseUrl, this, [this, attemptsLeft, done](Probe p) {
        if (p.backend == Backend::Client) return done(true);
        if (attemptsLeft <= 1) return done(false);
        QTimer::singleShot(500, this, [this, attemptsLeft, done] { waitHealthy(attemptsLeft - 1, done); });
    });
}

QString DaemonLauncher::notReadyMessage() const {
    return QStringLiteral("内置守护进程 15 秒内没有就绪; 日志: %1")
        .arg(m_viaSystemd ? QStringLiteral("journalctl --user -u ") + QLatin1String(kUnitName)
                          : QDir(m_plan.dataDir).filePath(QStringLiteral("hx-pxyd.log")));
}

void DaemonLauncher::ensureRunning() {
    if (!m_plan.managed() || m_ensuring || m_tunBusy || m_state != QLatin1String("ready")) {
        if (!m_plan.managed()) emit ensured(true, {});
        return;
    }
    m_ensuring = true;
    setState(QStringLiteral("launching"), QStringLiteral("正在启动客户端托管的守护进程…"));
    runInWorker(
        [this] {
            const bool running = systemdAvailable() ? unitActive() : detachedPid() > 0;
            return launchBlocking(running, false);
        },
        [this](const QString &error) {
            const auto done = [this](bool ok, const QString &message) {
                m_ensuring = false;
                setState(QStringLiteral("ready"), ok ? m_plan.reason : message);
                emit ensured(ok, message);
            };
            if (!error.isEmpty()) {
                qWarning("[daemon] %s", qPrintable(error));
                return done(false, error);
            }
            waitHealthy(kHealthAttempts, [this, done](bool ok) { done(ok, ok ? QString() : notReadyMessage()); });
        });
}

void DaemonLauncher::finish() {
    setState(QStringLiteral("ready"), m_plan.reason);
    if (m_emitted) return;
    m_emitted = true;
    emit ready(m_plan);
}

// The tray 退出 and 启用 TUN 权限 are the only exits that take Mihomo down; a restart keeps it (KillMode=process).
void DaemonLauncher::requestDataPlaneStop() const {
    QFile marker(stopMarkerPath(m_plan));
    if (!marker.open(QIODevice::WriteOnly | QIODevice::Truncate))
        qWarning("[daemon] cannot write %s; Mihomo keeps running", qPrintable(marker.fileName()));
}

void DaemonLauncher::stopIfManaged() {
    if (!m_plan.managed()) return;
    requestDataPlaneStop();
    if (unitActive()) {
        m_runner->run(QStringLiteral("systemctl"), {QStringLiteral("--user"), QStringLiteral("stop"), QLatin1String(kUnitName)},
                      20000);
    } else {
        stopDetached();
    }
}

void DaemonLauncher::enableTun() {
    if (!m_plan.managed() || m_tunBusy) return;
    m_tunBusy = true;
    emit changed();
    const QString mihomo = QDir(m_plan.binDir).filePath(QStringLiteral("mihomo"));
    // hx-pxyd needs CAP_NET_ADMIN for the TUN bypass ip rules; one setcap, one prompt, both files
    const QString daemon = QDir(m_plan.binDir).filePath(QStringLiteral("hx-pxyd"));
    runInWorker(
        [this, mihomo, daemon]() -> QString {
            QString out;
            const int rc = m_runner->run(QStringLiteral("pkexec"),
                                         {QStringLiteral("setcap"), QStringLiteral("cap_net_admin,cap_net_bind_service=+ep"), mihomo,
                                          QStringLiteral("cap_net_admin=+ep"), daemon},
                                         180000, &out);
            if (rc != 0)
                return rc == 126 ? QStringLiteral("已取消授权")
                                 : QStringLiteral("pkexec setcap 失败 (%1): %2").arg(rc).arg(out.trimmed().left(300));
            // mihomo only gains the capability when it is exec'd again
            requestDataPlaneStop();
            return launchBlocking(true, true);
        },
        [this](const QString &error) {
            m_tunBusy = false;
            emit changed();
            emit tunSetupFinished(error.isEmpty(), error.isEmpty() ? QStringLiteral("已授予 TUN 权限, 守护进程已重启") : error);
        });
}

} // namespace hxpxy::daemon

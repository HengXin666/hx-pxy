// Which hx-pxyd the client uses and how the bundled one is started: env / 设置 overrides never start
// anything, a server-profile daemon on 19090 is not mistaken for a client, the launch plan carries the right
// environment, the systemd --user path and the detached fallback, stop on 退出, and pkexec setcap.
// Processes and probes are injected; nothing here starts a real process.
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QMutex>
#include <QSignalSpy>
#include <QTemporaryDir>
#include <QTest>

#include "daemon/daemon_launcher.h"
#include "daemon/launch_plan.h"

using namespace hxpxy::daemon;

namespace {

class FakeRunner : public ProcessRunner {
public:
    mutable QMutex mu;
    QStringList log;          // "program arg arg"
    bool systemd = true;      // systemctl --user show-environment
    bool active = false;      // is-active, flips true on restart
    int pkexecCode = 0;
    QList<QPair<QString, QString>> detachedEnv;
    QString detachedProgram, detachedWorkdir;

    int run(const QString &program, const QStringList &args, int, QString *output) override {
        QMutexLocker l(&mu);
        log << (program + ' ' + args.join(' '));
        if (output) output->clear();
        if (program == "pkexec") return pkexecCode;
        if (args.contains("show-environment")) return systemd ? 0 : 1;
        if (args.contains("is-active")) return active ? 0 : 3;
        if (args.contains("restart")) active = true;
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
        *pid = 4242424;
        return true;
    }
    bool saw(const QString &needle) const {
        QMutexLocker l(&mu);
        for (const QString &c : log)
            if (c.contains(needle)) return true;
        return false;
    }
};

// Probes answer from a table; the bundled port turns into a client once the fake "started" it.
struct FakeProbes {
    Backend atDefault = Backend::None;
    Backend atBundled = Backend::None;
    FakeRunner *runner = nullptr;
    int calls = 0;
    Prober prober() {
        return [this](const QString &url, QObject *, std::function<void(Backend)> done) {
            ++calls;
            if (url == QLatin1String(kDefaultUrl)) return done(atDefault);
            const bool started = runner && (runner->saw("restart") || runner->saw("detached"));
            done(started ? Backend::Client : atBundled);
        };
    }
};

QString env(const QList<QPair<QString, QString>> &list, const QString &key) {
    for (const auto &[k, v] : list)
        if (k == key) return v;
    return {};
}

} // namespace

class TestDaemonLauncher : public QObject {
    Q_OBJECT
    QTemporaryDir m_tmp;
    QString m_bundle;

    Inputs inputs() const {
        Inputs in;
        in.home = m_tmp.filePath("home");
        in.xdgDataHome = m_tmp.filePath("data");
        in.bundleBinDir = m_bundle;
        in.bundleHasDaemon = true;
        return in;
    }

private slots:
    void initTestCase() {
        m_bundle = m_tmp.filePath("bundle");
        QDir().mkpath(m_bundle);
        for (const char *b : {"hx-pxyd", "mihomo"}) {
            QFile f(QDir(m_bundle).filePath(b));
            QVERIFY(f.open(QIODevice::WriteOnly));
            f.write(QByteArray("#!/bin/sh\n# fake ") + b + "\n");
        }
        qputenv("XDG_CONFIG_HOME", m_tmp.filePath("config").toUtf8());
    }

    void init() {
        QDir(m_tmp.filePath("data")).removeRecursively();
        QDir(m_tmp.filePath("config")).removeRecursively();
    }

    void dataDir() {
        QCOMPARE(dataDirFor("", "/home/hx"), QString("/home/hx/.local/share/hx-pxy-client"));
        QCOMPARE(dataDirFor("/x/data", "/home/hx"), QString("/x/data/hx-pxy-client"));
    }

    void envOverrideRespected() {
        Inputs in = inputs();
        in.urlEnv = "http://127.0.0.1:1234";
        // even when nothing answers anywhere, an explicit address never starts the bundle
        const Plan p = decide(in, {});
        QCOMPARE(p.action, Action::UseOverride);
        QVERIFY(p.baseUrl.isEmpty() && p.tokenFile.isEmpty());
        QVERIFY(!p.managed());
        in.urlEnv.clear();
        in.settingsUrl = "http://127.0.0.1:5678";
        QCOMPARE(decide(in, {}).action, Action::UseOverride);

        FakeRunner runner;
        FakeProbes probes;
        in.urlEnv = "http://127.0.0.1:1234";
        DaemonLauncher l(in, &runner, probes.prober());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QCOMPARE(ready.size(), 1);
        QCOMPARE(probes.calls, 0);
        QVERIFY(runner.log.isEmpty());
    }

    void decisions() {
        const Inputs in = inputs();
        QCOMPARE(decide(in, {Backend::Client, Backend::None}).action, Action::UseExisting);
        QVERIFY(decide(in, {Backend::Client, Backend::None}).baseUrl.isEmpty());
        // a server-profile daemon on 19090 answers /health/live but is useless to the client
        const Plan launch = decide(in, {Backend::Server, Backend::None});
        QCOMPARE(launch.action, Action::LaunchBundled);
        QCOMPARE(launch.baseUrl, QString("http://127.0.0.1:19390"));
        QCOMPARE(launch.dataDir, m_tmp.filePath("data/hx-pxy-client"));
        QCOMPARE(launch.tokenFile, m_tmp.filePath("data/hx-pxy-client/client-token"));
        QCOMPARE(decide(in, {Backend::None, Backend::None}).action, Action::LaunchBundled);
        QCOMPARE(decide(in, {Backend::None, Backend::Client}).action, Action::UseBundled);
        Inputs noBundle = in;
        noBundle.bundleHasDaemon = false;
        QCOMPARE(decide(noBundle, {Backend::None, Backend::None}).action, Action::Unavailable);
        QVERIFY(decide(noBundle, {Backend::None, Backend::None}).baseUrl.isEmpty());
    }

    void launchEnvironmentAndUnit() {
        Inputs in = inputs();
        in.xdgDataHome = "/home/h x/.data";
        const Plan p = decide(in, {});
        const auto e = daemonEnvironment(p);
        QCOMPARE(env(e, "HX_PXY_PROFILE"), QString("client"));
        QCOMPARE(env(e, "HX_PXY_DATA_DIR"), QString("/home/h x/.data/hx-pxy-client"));
        QCOMPARE(env(e, "HX_PXY_LISTEN"), QString("127.0.0.1:19390"));
        QCOMPARE(env(e, "HX_PXY_MIHOMO"), QString("/home/h x/.data/hx-pxy-client/bin/mihomo"));
        QCOMPARE(env(e, "HX_PXY_CONFIG"), QString("/home/h x/.data/hx-pxy-client/config.yaml"));
        const QString unit = unitText(p);
        QVERIFY(unit.contains("ExecStart=\"/home/h x/.data/hx-pxy-client/bin/hx-pxyd\"\n"));
        QVERIFY(unit.contains("Environment=\"HX_PXY_PROFILE=client\"\n"));
        QVERIFY(unit.contains("Environment=\"HX_PXY_LISTEN=127.0.0.1:19390\"\n"));
        QVERIFY(unit.contains("WorkingDirectory=/home/h x/.data/hx-pxy-client\n"));
        QVERIFY(unit.contains("Restart=on-failure"));
    }

    void healthFailureLaunchesViaSystemd() {
        FakeRunner runner;
        FakeProbes probes{Backend::Server, Backend::None, &runner};
        DaemonLauncher l(inputs(), &runner, probes.prober());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_COMPARE(ready.size(), 1);
        const Plan p = ready.value(0).value(0).value<Plan>();
        QCOMPARE(p.action, Action::LaunchBundled);
        QVERIFY(l.managed() && l.viaSystemd());
        const QString bin = m_tmp.filePath("data/hx-pxy-client/bin");
        QVERIFY(QFileInfo(bin + "/hx-pxyd").isExecutable());
        QVERIFY(QFileInfo(bin + "/mihomo").isExecutable());
        QFile unit(DaemonLauncher::unitPath());
        QVERIFY(unit.open(QIODevice::ReadOnly));
        QCOMPARE(QString::fromUtf8(unit.readAll()), unitText(p));
        QVERIFY(runner.saw("systemctl --user daemon-reload"));
        QVERIFY(runner.saw("systemctl --user restart hx-pxy-client-daemon.service"));
        QVERIFY(!runner.saw("detached"));

        // 退出 (还原代理) stops the unit we manage
        l.stopIfManaged();
        QVERIFY(runner.saw("systemctl --user stop hx-pxy-client-daemon.service"));
    }

    void alreadyRunningUnchangedIsLeftAlone() {
        FakeRunner first;
        FakeProbes p1{Backend::None, Backend::None, &first};
        DaemonLauncher l1(inputs(), &first, p1.prober());
        QSignalSpy r1(&l1, &DaemonLauncher::ready);
        l1.start();
        QTRY_COMPARE(r1.size(), 1);

        // next session: the unit is active and the bundle did not change
        FakeRunner again;
        again.active = true;
        FakeProbes p2{Backend::None, Backend::Client, nullptr};
        DaemonLauncher l2(inputs(), &again, p2.prober());
        QSignalSpy r2(&l2, &DaemonLauncher::ready);
        l2.start();
        QTRY_COMPARE(r2.size(), 1);
        QCOMPARE(l2.plan().action, Action::UseBundled);
        QVERIFY(l2.managed());
        QVERIFY(!again.saw("restart"));
        QVERIFY(!again.saw("daemon-reload"));
    }

    void noSystemdFallsBackToDetached() {
        FakeRunner runner;
        runner.systemd = false;
        FakeProbes probes{Backend::None, Backend::None, &runner};
        DaemonLauncher l(inputs(), &runner, probes.prober());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_COMPARE(ready.size(), 1);
        QVERIFY(!l.viaSystemd());
        const QString data = m_tmp.filePath("data/hx-pxy-client");
        QCOMPARE(runner.detachedProgram, data + "/bin/hx-pxyd");
        QCOMPARE(runner.detachedWorkdir, data);
        QCOMPARE(env(runner.detachedEnv, "HX_PXY_PROFILE"), QString("client"));
        QCOMPARE(env(runner.detachedEnv, "HX_PXY_DATA_DIR"), data);
        QCOMPARE(env(runner.detachedEnv, "HX_PXY_LISTEN"), QString("127.0.0.1:19390"));
        QCOMPARE(env(runner.detachedEnv, "HX_PXY_MIHOMO"), data + "/bin/mihomo");
        QFile pid(data + "/hx-pxyd.pid");
        QVERIFY(pid.open(QIODevice::ReadOnly));
        QCOMPARE(pid.readAll(), QByteArray("4242424"));
        QVERIFY(!QFile::exists(DaemonLauncher::unitPath()));
    }

    void enableTunRunsPkexecSetcapThenRestarts() {
        FakeRunner runner;
        FakeProbes probes{Backend::None, Backend::None, &runner};
        DaemonLauncher l(inputs(), &runner, probes.prober());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_COMPARE(ready.size(), 1);
        runner.log.clear();
        QSignalSpy done(&l, &DaemonLauncher::tunSetupFinished);
        l.enableTun();
        QTRY_COMPARE(done.size(), 1);
        QVERIFY(done.value(0).value(0).toBool());
        QVERIFY(runner.saw("pkexec setcap cap_net_admin,cap_net_bind_service=+ep " +
                           m_tmp.filePath("data/hx-pxy-client/bin/mihomo")));
        QVERIFY(runner.saw("systemctl --user restart"));

        runner.pkexecCode = 126; // dismissed the polkit dialog
        runner.log.clear();
        l.enableTun();
        QTRY_COMPARE(done.size(), 2);
        QVERIFY(!done.value(1).value(0).toBool());
        QVERIFY(!runner.saw("restart"));
    }

    void unmanagedNeverStopsOrSetcaps() {
        FakeRunner runner;
        FakeProbes probes{Backend::Client, Backend::None, &runner};
        DaemonLauncher l(inputs(), &runner, probes.prober());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_COMPARE(ready.size(), 1);
        QCOMPARE(l.plan().action, Action::UseExisting);
        l.stopIfManaged();
        l.enableTun();
        QVERIFY(runner.log.isEmpty());
    }
};

QTEST_GUILESS_MAIN(TestDaemonLauncher)
#include "test_daemon_launcher.moc"

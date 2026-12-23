// Which hx-pxyd the client uses and how the bundled one is started: env / 设置 overrides never start
// anything, a server-profile daemon on 19090 is not mistaken for a client, the launch plan carries the right
// environment, the systemd --user path and the detached fallback, stop on 退出 (Mihomo too), and pkexec setcap.
// Processes and probes are injected; nothing here starts a real process.
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QSignalSpy>
#include <QTemporaryDir>
#include <QTcpServer>
#include <QTcpSocket>
#include <QTest>
#include <memory>
#include <optional>

#include "daemon/daemon_launcher.h"
#include "daemon/launch_plan.h"
#include "daemon_fakes.h"

using namespace hxpxy::daemon;

using namespace hxpxy::daemon::testing;

namespace {

// A pre-`features` server-profile hx-pxyd (e.g. the HX-webx managed one): /health/live 200, no
// /api/v1/system/info, and its global auth answers every /api/v1/* (client routes too) with 401.
class OldServerDaemon : public QTcpServer {
public:
    QStringList paths;
    OldServerDaemon() {
        connect(this, &QTcpServer::newConnection, this, [this] {
            QTcpSocket *s = nextPendingConnection();
            auto buf = std::make_shared<QByteArray>();
            connect(s, &QTcpSocket::readyRead, s, [this, s, buf] {
                *buf += s->readAll();
                if (!buf->contains("\r\n\r\n")) return;
                const QByteArray path = buf->split(' ').value(1);
                paths << QString::fromLatin1(path);
                const QByteArray status = path == "/health/live" ? "200 OK" : "401 Unauthorized";
                s->write("HTTP/1.1 " + status + "\r\nContent-Length: 2\r\nConnection: close\r\n\r\n{}");
                s->disconnectFromHost();
            });
        });
    }
};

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
        QCOMPARE(decide(in, {Backend::None, Backend::None}).baseUrl, QString("http://127.0.0.1:19090"));
        // ours on the fallback port stays there only while 19090 is taken
        Probes fallback{Backend::None, Backend::Client};
        fallback.defaultPortFree = false;
        QCOMPARE(decide(in, fallback).action, Action::UseBundled);
        QCOMPARE(decide(in, fallback).baseUrl, QString("http://127.0.0.1:19390"));
        Inputs noBundle = in;
        noBundle.bundleHasDaemon = false;
        QCOMPARE(decide(noBundle, {Backend::None, Backend::None}).action, Action::Unavailable);
        QVERIFY(decide(noBundle, {Backend::None, Backend::None}).baseUrl.isEmpty());
    }

    // The desktop daemon on 19090 is the server-profile hx-pxyd with the client layer (CLIENT_UNIFY §4).
    void unifiedDaemonOn19090() {
        const Inputs in = inputs();
        Probes found{Backend::Client, Backend::None, QStringLiteral("/srv/rundata/client-token"), true};
        const Plan use = decide(in, found);
        QCOMPARE(use.action, Action::UseExisting);
        QCOMPARE(use.baseUrl, QString("http://127.0.0.1:19090"));
        QCOMPARE(use.tokenFile, QString("/srv/rundata/client-token"));
        QVERIFY(!use.managed());
        // advertised but unreadable (another user's daemon): start the bundled one instead
        Probes unreadable{Backend::Client, Backend::None, QString(), true};
        const Plan fallback = decide(in, unreadable);
        QCOMPARE(fallback.action, Action::LaunchBundled);
        QCOMPARE(fallback.baseUrl, QString("http://127.0.0.1:19390"));
        QVERIFY(fallback.reason.contains("HX_PXY_CLIENT_TOKEN_FILE"));
        // ... unless the user points at a token file
        Inputs withEnv = in;
        withEnv.tokenFileEnv = QStringLiteral("/tmp/token");
        QCOMPARE(decide(withEnv, unreadable).action, Action::UseExisting);
        // an old client-profile daemon that advertises nothing keeps AppSettings' own resolution
        const Plan legacy = decide(in, {Backend::Client, Backend::None});
        QCOMPARE(legacy.action, Action::UseExisting);
        QVERIFY(legacy.baseUrl.isEmpty() && legacy.tokenFile.isEmpty());
    }

    void systemInfoParsing() {
        const auto yes = [](const QString &) { return true; };
        const auto no = [](const QString &) { return false; };
        const QByteArray unified = R"({"profile":"server","features":["client","nodes"],"client_token_file":"/d/client-token"})";
        auto p = probeFromSystemInfo(unified, yes);
        QVERIFY(p.has_value());
        QCOMPARE(p->backend, Backend::Client);
        QCOMPARE(p->tokenFile, QString("/d/client-token"));
        QVERIFY(p->tokenAdvertised);
        p = probeFromSystemInfo(unified, no);
        QVERIFY(p->tokenFile.isEmpty() && p->tokenAdvertised);
        p = probeFromSystemInfo(R"({"profile":"server","features":["nodes"]})", yes);
        QCOMPARE(p->backend, Backend::Server);
        // older daemons list no features: the caller falls back to /api/v1/client/status
        QVERIFY(!probeFromSystemInfo(R"({"application":"HX-Pxy","version":"1"})", yes).has_value());
        QVERIFY(!probeFromSystemInfo("not json", yes).has_value());
    }

    void unifiedDaemonNeedsNoLaunch() {
        FakeRunner runner;
        FakeProbes probes{Backend::Client, Backend::None, &runner, QStringLiteral("/srv/rundata/client-token")};
        DaemonLauncher l(inputs(), &runner, probes.prober());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_COMPARE(ready.size(), 1);
        QCOMPARE(l.plan().action, Action::UseExisting);
        QCOMPARE(l.plan().tokenFile, QString("/srv/rundata/client-token"));
        QVERIFY(runner.log.isEmpty());
    }

    void launchEnvironmentAndUnit() {
        Inputs in = inputs();
        in.xdgDataHome = "/home/h x/.data";
        const Plan p = decide(in, {});
        const auto e = daemonEnvironment(p);
        QCOMPARE(env(e, "HX_PXY_PROFILE"), QString("client"));
        QCOMPARE(env(e, "HX_PXY_DATA_DIR"), QString("/home/h x/.data/hx-pxy-client"));
        QCOMPARE(env(e, "HX_PXY_LISTEN"), QString("127.0.0.1:19090"));
        QCOMPARE(env(e, "HX_PXY_MIHOMO"), QString("/home/h x/.data/hx-pxy-client/bin/mihomo"));
        QCOMPARE(env(e, "HX_PXY_CONFIG"), QString("/home/h x/.data/hx-pxy-client/config.yaml"));
        const QString unit = unitText(p);
        QVERIFY(unit.contains("ExecStart=\"/home/h x/.data/hx-pxy-client/bin/hx-pxyd\"\n"));
        QVERIFY(unit.contains("Environment=\"HX_PXY_PROFILE=client\"\n"));
        QVERIFY(unit.contains("Environment=\"HX_PXY_LISTEN=127.0.0.1:19090\"\n"));
        QVERIFY(unit.contains("WorkingDirectory=/home/h x/.data/hx-pxy-client\n"));
        QVERIFY(unit.contains("Restart=on-failure"));
        QVERIFY(unit.contains("Type=notify\n"));
        // a restart or stop signals hx-pxyd only; Mihomo keeps its connections until hx-pxyd stops it
        QVERIFY(unit.contains("KillMode=process\n"));
        QCOMPARE(stopMarkerPath(p), QString("/home/h x/.data/hx-pxy-client/dataplane.stop-on-exit"));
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

        // a start or restart leaves Mihomo to be adopted
        QVERIFY(!QFile::exists(stopMarkerPath(p)));
        // 退出 stops the unit we manage, and asks it to stop Mihomo too
        l.stopIfManaged();
        QVERIFY(runner.saw("systemctl --user stop hx-pxy-client-daemon.service"));
        QVERIFY(QFile::exists(stopMarkerPath(p)));
    }

    void alreadyRunningUnchangedIsLeftAlone() {
        FakeRunner first;
        FakeProbes p1{Backend::None, Backend::None, &first};
        DaemonLauncher l1(inputs(), &first, p1.prober());
        QSignalSpy r1(&l1, &DaemonLauncher::ready);
        l1.start();
        QTRY_COMPARE(r1.size(), 1);

        // next session: our unit is active on 19090 (it advertises our token) and the bundle did not change
        FakeRunner again;
        again.active = true;
        FakeProbes p2{Backend::Client, Backend::None, nullptr, m_tmp.filePath("data/hx-pxy-client/client-token")};
        DaemonLauncher l2(inputs(), &again, p2.prober());
        QSignalSpy r2(&l2, &DaemonLauncher::ready);
        l2.start();
        QTRY_COMPARE(r2.size(), 1);
        QCOMPARE(l2.plan().action, Action::UseBundled);
        QCOMPARE(l2.plan().baseUrl, QString("http://127.0.0.1:19090"));
        QVERIFY(l2.managed());
        QVERIFY(!again.saw("restart"));
        QVERIFY(!again.saw("daemon-reload"));
    }

    // #109 2.3: our daemon runs, but the bundle changed: the restart is only ready once the new daemon answers.
    void bundleChangeRestartWaitsHealthy() {
        FakeRunner runner;
        runner.active = true;
        const QString token = m_tmp.filePath("data/hx-pxy-client/client-token");
        int afterRestart = 0;
        Prober prober = [&](const QString &url, QObject *, std::function<void(Probe)> done) {
            if (!runner.saw("restart")) {
                if (url == QLatin1String(kDefaultUrl)) return done(Probe(Backend::Client, token, true));
                return done(Probe(Backend::None));
            }
            // the restart gap: twice nothing answers, then the new daemon does
            done(++afterRestart <= 2 ? Probe(Backend::None) : Probe(Backend::Client, token, true));
        };
        DaemonLauncher l(inputs(), &runner, prober);
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_VERIFY(runner.saw("systemctl --user restart"));
        QCOMPARE(l.plan().action, Action::UseBundled);
        QTRY_COMPARE_WITH_TIMEOUT(ready.size(), 1, 5000);
        QCOMPARE(afterRestart, 3);
        QCOMPARE(l.state(), QString("ready"));
    }

    // #111: the bundle replaces our daemon only when it is not older; a newer daemon, or one whose database is
    // newer, is kept as it is. Unknown versions (dev builds, older daemons) keep the sha rule.
    void replaceRuleByVersion() {
        QCOMPARE(replaceRule("0.3.16", "client-v0.3.15", false), Replace::Allowed);
        QCOMPARE(replaceRule("0.3.16", "client-v0.3.16", false), Replace::Allowed); // same: the sha decides
        QCOMPARE(replaceRule("0.3.15", "client-v0.3.16", false), Replace::KeepNewer);
        QCOMPARE(replaceRule("0.3.9", "v0.3.10", false), Replace::KeepNewer);
        QCOMPARE(replaceRule("0.3.16", "client-v0.3.15", true), Replace::KeepSchemaNewer);
        QCOMPARE(replaceRule("0.3.16", "dev", false), Replace::Allowed);
        QCOMPARE(replaceRule("0.3.16", "", false), Replace::Allowed);
        QCOMPARE(normalizedVersion("client-v0.3.16"), QString("0.3.16"));
        QVERIFY(isReleaseVersion("v1.2"));
        QVERIFY(!isReleaseVersion("dev"));
        const QByteArray info =
            R"({"version":"client-v0.3.17","features":["client"],"schema":{"version":48,"supported":46},"client_token_file":"/d/t"})";
        const auto p = probeFromSystemInfo(info, [](const QString &) { return true; });
        QCOMPARE(p->version, QString("client-v0.3.17"));
        QVERIFY(p->schemaNewer);
    }

    void newerDaemonIsNotDowngraded() {
        // an earlier session (a newer AppImage) left copies and a running unit
        FakeRunner first;
        FakeProbes p1{Backend::None, Backend::None, &first};
        DaemonLauncher l1(inputs(), &first, p1.prober());
        QSignalSpy r1(&l1, &DaemonLauncher::ready);
        l1.start();
        QTRY_COMPARE(r1.size(), 1);
        const QString copy = m_tmp.filePath("data/hx-pxy-client/bin/hx-pxyd");
        QFile f(copy);
        QVERIFY(f.open(QIODevice::WriteOnly | QIODevice::Append));
        f.write("# newer build\n");
        f.close();
        const QByteArray newer = [&] {
            QFile g(copy);
            return g.open(QIODevice::ReadOnly) ? g.readAll() : QByteArray();
        }();
        QVERIFY(newer.endsWith("# newer build\n"));

        Inputs in = inputs();
        in.clientVersion = "0.3.15";
        FakeRunner again;
        again.active = true;
        FakeProbes p2{Backend::Client, Backend::None, nullptr, m_tmp.filePath("data/hx-pxy-client/client-token")};
        p2.defaultVersion = "client-v0.3.16";
        DaemonLauncher l2(in, &again, p2.prober());
        QSignalSpy r2(&l2, &DaemonLauncher::ready);
        l2.start();
        QTRY_COMPARE(r2.size(), 1);
        QCOMPARE(l2.plan().action, Action::UseBundled);
        QVERIFY(l2.plan().keepDaemon);
        QVERIFY(l2.plan().reason.contains("client-v0.3.16"));
        QVERIFY(!again.saw("restart"));
        QFile g(copy);
        QVERIFY(g.open(QIODevice::ReadOnly));
        QCOMPARE(g.readAll(), newer); // the newer copy stays

        // the same daemon reporting an older version is replaced as before (the copy differs from the bundle)
        FakeRunner third;
        third.active = true;
        p2.defaultVersion = "client-v0.3.14";
        DaemonLauncher l3(in, &third, p2.prober());
        QSignalSpy r3(&l3, &DaemonLauncher::ready);
        l3.start();
        QTRY_VERIFY(third.saw("systemctl --user restart"));
        QVERIFY(!l3.plan().keepDaemon);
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
        QCOMPARE(env(runner.detachedEnv, "HX_PXY_LISTEN"), QString("127.0.0.1:19090"));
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
                           m_tmp.filePath("data/hx-pxy-client/bin/mihomo") + " cap_net_admin=+ep " +
                           m_tmp.filePath("data/hx-pxy-client/bin/hx-pxyd")));
        QVERIFY(runner.saw("systemctl --user restart"));
        // the restart must re-exec Mihomo for the capability to apply
        QVERIFY(QFile::exists(stopMarkerPath(l.plan())));

        runner.pkexecCode = 126; // dismissed the polkit dialog
        runner.log.clear();
        l.enableTun();
        QTRY_COMPARE(done.size(), 2);
        QVERIFY(!done.value(1).value(0).toBool());
        QVERIFY(!runner.saw("restart"));
    }

    // #109 2.5: only hx-pxyd lost CAP_NET_ADMIN (an update replaced its copy): setcap it alone, restart hx-pxyd only,
    // no stop marker, so Mihomo and its connections stay.
    void enableTunDaemonOnlyKeepsMihomo() {
        FakeRunner runner;
        FakeProbes probes{Backend::None, Backend::None, &runner};
        DaemonLauncher l(inputs(), &runner, probes.prober());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_COMPARE(ready.size(), 1);
        runner.log.clear();
        runner.mihomoCapable = true;
        QSignalSpy expected(&l, &DaemonLauncher::restartExpected);
        QSignalSpy done(&l, &DaemonLauncher::tunSetupFinished);
        l.enableTun();
        QTRY_COMPARE(done.size(), 1);
        QVERIFY(done.value(0).value(0).toBool());
        QVERIFY(runner.saw("pkexec setcap cap_net_admin=+ep " + m_tmp.filePath("data/hx-pxy-client/bin/hx-pxyd")));
        QVERIFY(!runner.saw("/bin/mihomo"));
        QVERIFY(runner.saw("systemctl --user restart"));
        QVERIFY(!QFile::exists(stopMarkerPath(l.plan())));
        QCOMPARE(expected.size(), 1);
    }

    // No polkit agent in the session (plasma-polkit-agent masked, 2026-12-23): pkexec exits 127 without asking.
    // The launcher hands the same setcap back as a sudo command and restarts nothing.
    void enableTunWithoutPolkitAgentOffersCommand() {
        FakeRunner runner;
        FakeProbes probes{Backend::None, Backend::None, &runner};
        DaemonLauncher l(inputs(), &runner, probes.prober());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_COMPARE(ready.size(), 1);
        runner.log.clear();
        runner.mihomoCapable = true;
        runner.pkexecCode = 127;
        runner.pkexecOutput = "Error creating textual authentication agent: Error opening current controlling terminal";
        QSignalSpy done(&l, &DaemonLauncher::tunSetupFinished);
        l.enableTun();
        QTRY_COMPARE(done.size(), 1);
        QVERIFY(!done.value(0).value(0).toBool());
        const QString daemon = m_tmp.filePath("data/hx-pxy-client/bin/hx-pxyd");
        QCOMPARE(l.tunManualCommand(),
                 "sudo setcap cap_net_admin=+ep " + daemon + " && systemctl --user restart hx-pxy-client-daemon.service");
        QVERIFY(!runner.saw("systemctl --user restart"));

        runner.pkexecCode = 0; // later the agent works again: the command goes away
        QSignalSpy done2(&l, &DaemonLauncher::tunSetupFinished);
        l.enableTun();
        QTRY_COMPARE(done2.size(), 1);
        QVERIFY(l.tunManualCommand().isEmpty());
    }

    // Regression 2026-12-19: the legacy /api/v1/client/status probe (401 = client) only runs on the bundled
    // port; any other port without `features` is a Server, so an old 19090 server no longer hijacks the app.
    void defaultProberOldServerIsNotClient() {
        OldServerDaemon srv;
        QVERIFY(srv.listen(QHostAddress::LocalHost));
        QObject ctx;
        std::optional<Backend> got;
        DaemonLauncher::defaultProber()(QStringLiteral("http://127.0.0.1:%1").arg(srv.serverPort()), &ctx,
                                        [&](Probe p) { got = p.backend; });
        QTRY_VERIFY_WITH_TIMEOUT(got.has_value(), 5000);
        QCOMPARE(*got, Backend::Server);
        QVERIFY(!srv.paths.contains("/api/v1/client/status"));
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
        QVERIFY(!QFile::exists(stopMarkerPath(l.plan())));
    }
};

QTEST_GUILESS_MAIN(TestDaemonLauncher)
#include "test_daemon_launcher.moc"

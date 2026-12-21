// Issue #87: the client owns hx-pxyd. Its unit listens on 19090 when the port is free and moves there from the
// 19390 fallback; 19390 only while 19090 is held by something that is not a client-layer hx-pxyd; an external
// daemon (HX_PXY_URL, the 设置 address, someone else's on 19090) is labelled and never started or stopped; the
// banner's retry starts a stopped unit again. Processes, probes and the port check are fakes (daemon_fakes.h).
#include <QDir>
#include <QFile>
#include <QFileInfo>
#include <QSaveFile>
#include <QSignalSpy>
#include <QTemporaryDir>
#include <QTest>

#include "daemon/daemon_launcher.h"
#include "daemon/launch_plan.h"
#include "daemon_fakes.h"

using namespace hxpxy::daemon;
using namespace hxpxy::daemon::testing;

class TestDaemonOwnership : public QObject {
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
    QString ourToken() const { return m_tmp.filePath("data/hx-pxy-client/client-token"); }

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

    void ownPortWhenFree() {
        const Plan p = decide(inputs(), {});
        QCOMPARE(p.action, Action::LaunchBundled);
        QCOMPARE(p.listen, QString("127.0.0.1:19090"));
        QCOMPARE(p.baseUrl, QString("http://127.0.0.1:19090"));
        QCOMPARE(p.tokenFile, ourToken());
        QCOMPARE(ownership(p), QString("managed"));
        QCOMPARE(ownershipText(p), QString("由客户端托管"));
    }

    void ourDaemonOn19090IsManaged() {
        Probes found{Backend::Client, Backend::None, ourToken(), true};
        const Plan p = decide(inputs(), found);
        QCOMPARE(p.action, Action::UseBundled);
        QCOMPARE(p.baseUrl, QString("http://127.0.0.1:19090"));
        QCOMPARE(p.listen, QString("127.0.0.1:19090"));
        QVERIFY(p.managed());
    }

    void externalDaemonIsLabelled() {
        Probes other{Backend::Client, Backend::None, QStringLiteral("/srv/rundata/client-token"), true};
        const Plan p = decide(inputs(), other);
        QCOMPARE(p.action, Action::UseExisting);
        QCOMPARE(ownership(p), QString("external"));
        QCOMPARE(ownershipText(p), QString("外部实例 (不受客户端管理)"));
        Inputs over = inputs();
        over.urlEnv = "http://127.0.0.1:1234";
        QCOMPARE(ownershipText(decide(over, {})), QString("外部实例 (不受客户端管理)"));
        Inputs none = inputs();
        none.bundleHasDaemon = false;
        QCOMPARE(ownership(decide(none, {})), QString("none"));
    }

    // The 设置 field set to the default address (with or without a slash) is where our own unit listens.
    void settingsDefaultAddressIsNoOverride() {
        Inputs in = inputs();
        in.settingsUrl = "http://127.0.0.1:19090/";
        QCOMPARE(decide(in, {}).action, Action::LaunchBundled);
        in.settingsUrl = "http://127.0.0.1:19091";
        QCOMPARE(decide(in, {}).action, Action::UseOverride);
    }

    void fallbackOnlyWhen19090Taken() {
        const Inputs in = inputs();
        // a server-profile hx-pxyd holds 19090
        Plan p = decide(in, {Backend::Server, Backend::None});
        QCOMPARE(p.listen, QString("127.0.0.1:19390"));
        QVERIFY(p.reason.contains("没有客户端层"));
        // some other program holds it: no /health/live, but the port cannot be bound
        Probes busy;
        busy.defaultPortFree = false;
        p = decide(in, busy);
        QCOMPARE(p.action, Action::LaunchBundled);
        QCOMPARE(p.listen, QString("127.0.0.1:19390"));
        QCOMPARE(p.baseUrl, QString("http://127.0.0.1:19390"));
        QVERIFY(p.reason.contains("占用"));
        // ours already runs on the fallback and 19090 is still taken: keep it
        busy.atBundled = Backend::Client;
        QCOMPARE(decide(in, busy).action, Action::UseBundled);
        // 19090 freed up: move ours there
        Probes freed{Backend::None, Backend::Client};
        p = decide(in, freed);
        QCOMPARE(p.action, Action::LaunchBundled);
        QCOMPARE(p.listen, QString("127.0.0.1:19090"));
        QVERIFY(p.reason.contains("移到"));
        QCOMPARE(env(daemonEnvironment(p), "HX_PXY_LISTEN"), QString("127.0.0.1:19090"));
    }

    // Logout / shutdown stop Mihomo and restore the network; a restart (lossless update) does not (issue #87 c3).
    void unitWritesStopMarkerOnlyOnManagerShutdown() {
        Inputs in = inputs();
        in.xdgDataHome = "/home/h x/.data";
        const QString unit = unitText(decide(in, {}));
        const QString execStop =
            "ExecStop=-/bin/sh -c 'case \"$$(systemctl --user is-system-running 2>/dev/null)\" in stopping) "
            ": > \"$$1\";; esac' sh \"/home/h x/.data/hx-pxy-client/dataplane.stop-on-exit\"\n";
        QVERIFY2(unit.contains(execStop), qPrintable(unit));
        // ExecStop runs first, then KillMode=process still signals hx-pxyd alone
        QVERIFY(unit.contains("KillMode=process\n"));
        QVERIFY(unit.indexOf("ExecStop=") > unit.indexOf("ExecStart="));
        // the script never writes the marker unconditionally (a restart must keep Mihomo)
        QCOMPARE(unit.count("dataplane.stop-on-exit"), 1);
        QVERIFY(!unit.contains("ExecStopPost="));
    }

    // ExecStart= / ExecStop= expand $VAR: a $ in the data dir is written as $$; % is a specifier everywhere.
    void unitEscapesDollarAndPercent() {
        Inputs in = inputs();
        in.xdgDataHome = "/d/a$b%c";
        const QString unit = unitText(decide(in, {}));
        QVERIFY2(unit.contains("ExecStart=\"/d/a$$b%%c/hx-pxy-client/bin/hx-pxyd\"\n"), qPrintable(unit));
        QVERIFY(unit.contains("sh \"/d/a$$b%%c/hx-pxy-client/dataplane.stop-on-exit\"\n"));
        // Environment= takes no $ expansion
        QVERIFY(unit.contains("Environment=\"HX_PXY_DATA_DIR=/d/a$b%%c/hx-pxy-client\"\n"));
    }

    void portTakenLaunchesOnFallback() {
        FakeRunner runner;
        runner.defaultFree = false;
        FakeProbes probes{Backend::None, Backend::None, &runner};
        DaemonLauncher l(inputs(), &runner, probes.prober());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_COMPARE(ready.size(), 1);
        QCOMPARE(l.plan().listen, QString("127.0.0.1:19390"));
        QCOMPARE(runner.listen, QString("127.0.0.1:19390"));
        QCOMPARE(l.ownership(), QString("managed"));
    }

    // A unit from before #87 (listening on 19390) is rewritten for 19090 and restarted (lossless: KillMode=process).
    void migratesUnitFromFallback() {
        Inputs in = inputs();
        Probes old;
        old.defaultPortFree = false;
        const Plan before = decide(in, old);
        QCOMPARE(before.listen, QString("127.0.0.1:19390"));
        QDir().mkpath(QFileInfo(DaemonLauncher::unitPath()).absolutePath());
        {
            QSaveFile f(DaemonLauncher::unitPath());
            QVERIFY(f.open(QIODevice::WriteOnly));
            f.write(unitText(before).toUtf8());
            QVERIFY(f.commit());
        }
        FakeRunner runner;
        runner.active = true;
        FakeProbes probes{Backend::None, Backend::Client, &runner};
        DaemonLauncher l(in, &runner, probes.prober());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_COMPARE(ready.size(), 1);
        QCOMPARE(l.plan().action, Action::LaunchBundled);
        QVERIFY(runner.saw("systemctl --user daemon-reload"));
        QVERIFY(runner.saw("systemctl --user restart hx-pxy-client-daemon.service"));
        QCOMPARE(runner.listen, QString("127.0.0.1:19090"));
        // a restart keeps Mihomo: no stop marker
        QVERIFY(!QFile::exists(stopMarkerPath(l.plan())));
    }

    void retryStartsStoppedUnit() {
        FakeRunner runner;
        FakeProbes probes{Backend::None, Backend::None, &runner};
        DaemonLauncher l(inputs(), &runner, probes.prober());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_COMPARE(ready.size(), 1);
        QSignalSpy ensured(&l, &DaemonLauncher::ensured);

        // running and unchanged: nothing to start, still tells the banner to reconnect
        runner.log.clear();
        l.ensureRunning();
        QTRY_COMPARE(ensured.size(), 1);
        QVERIFY(ensured.value(0).value(0).toBool());
        QVERIFY(!runner.saw("restart"));

        // the unit went down (crashed past its start limit, or stopped by hand): start it again
        runner.active = false;
        runner.log.clear();
        l.ensureRunning();
        QVERIFY(l.ensuring());
        QTRY_COMPARE(ensured.size(), 2);
        QVERIFY(ensured.value(1).value(0).toBool());
        QVERIFY(runner.saw("systemctl --user reset-failed hx-pxy-client-daemon.service"));
        QVERIFY(runner.saw("systemctl --user restart hx-pxy-client-daemon.service"));
        QVERIFY(!l.ensuring());
        QCOMPARE(l.state(), QString("ready"));
    }

    void retryOnExternalOnlyReconnects() {
        FakeRunner runner;
        FakeProbes probes{Backend::Client, Backend::None, &runner, QStringLiteral("/srv/rundata/client-token")};
        DaemonLauncher l(inputs(), &runner, probes.prober());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_COMPARE(ready.size(), 1);
        QCOMPARE(l.ownership(), QString("external"));
        QSignalSpy ensured(&l, &DaemonLauncher::ensured);
        l.ensureRunning();
        QCOMPARE(ensured.size(), 1);
        QVERIFY(runner.log.isEmpty());
    }
};

QTEST_GUILESS_MAIN(TestDaemonOwnership)
#include "test_daemon_ownership.moc"

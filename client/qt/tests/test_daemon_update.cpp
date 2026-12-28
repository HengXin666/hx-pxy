// Lossless daemon updates (daemon_update.cpp): a bundle that changed is staged and renamed in, the new files get
// the capability the current ones have (one pkexec with the exact argv HX-ArchGuard allowlists) before anything runs
// them, declined authorisation renames the old copies back and keeps the running version, and the watch after the swap rolls back to the kept copies when the daemon is worse than it was
// before the swap, without retrying that bundle. Processes, probes and health readings are injected.
#include <QDir>
#include <QFile>
#include <QSignalSpy>
#include <QTemporaryDir>
#include <QTest>

#include "daemon/daemon_launcher.h"
#include "daemon/launch_plan.h"
#include "daemon/upgrade_guard.h"
#include "daemon_fakes.h"

using namespace hxpxy::daemon;
using namespace hxpxy::daemon::testing;

namespace {

HealthSnapshot healthy(qint64 pid = 100) {
    HealthSnapshot s;
    s.ready = s.dataplaneRunning = s.tunActive = s.proxyOk = true;
    s.mihomoVersion = QStringLiteral("v1.19.29");
    s.mihomoPid = pid;
    return s;
}

QByteArray readAll(const QString &path) {
    QFile f(path);
    return f.open(QIODevice::ReadOnly) ? f.readAll() : QByteArray();
}

void writeFile(const QString &path, const QByteArray &content) {
    QDir().mkpath(QFileInfo(path).absolutePath());
    QFile f(path);
    QVERIFY(f.open(QIODevice::WriteOnly | QIODevice::Truncate));
    f.write(content);
}

} // namespace

class TestDaemonUpdate : public QObject {
    Q_OBJECT
    QTemporaryDir m_tmp;

    QString bin(const QString &name = {}) const { return m_tmp.filePath("data/hx-pxy-client/bin/") + name; }
    QString bundle(const QString &name = {}) const { return m_tmp.filePath("bundle/") + name; }
    QString token() const { return m_tmp.filePath("data/hx-pxy-client/client-token"); }

    Inputs inputs() const {
        Inputs in;
        in.home = m_tmp.filePath("home");
        in.xdgDataHome = m_tmp.filePath("data");
        in.bundleBinDir = bundle();
        in.bundleHasDaemon = true;
        return in;
    }
    // installed copies of version "old" running; the bundle carries mihomo/hx-pxyd contents given here
    void setUp(const QByteArray &bundleDaemon, const QByteArray &bundleMihomo) {
        writeFile(bin("hx-pxyd"), "old hx-pxyd");
        writeFile(bin("mihomo"), "old mihomo");
        writeFile(bundle("hx-pxyd"), bundleDaemon);
        writeFile(bundle("mihomo"), bundleMihomo);
    }
    // our unit runs and answers on 19090 with our token
    Prober runningProber() const {
        const QString t = token();
        return [t](const QString &url, QObject *, std::function<void(Probe)> done) {
            done(url == QLatin1String(kDefaultUrl) ? Probe(Backend::Client, t, true) : Probe(Backend::None));
        };
    }
    static DaemonLauncher::WatchTiming fast() { return {200, 20, 2, 20, 1000}; }

private slots:
    void initTestCase() { qputenv("XDG_CONFIG_HOME", m_tmp.filePath("config").toUtf8()); }
    void init() {
        QDir(m_tmp.filePath("data")).removeRecursively();
        QDir(m_tmp.filePath("bundle")).removeRecursively();
    }

    // The two command lines HX-ArchGuard's trust.toml allowlists (hx-pxy-tun, hx-pxy-tun-daemon), argument by argument.
    void setcapArgvMatchesTrustEntries() {
        const QString b = "/home/hx/.local/share/hx-pxy-client/bin";
        QCOMPARE(trustedSetcapArgs(b, true),
                 QStringList({"cap_net_admin,cap_net_bind_service=+ep", b + "/mihomo", "cap_net_admin=+ep", b + "/hx-pxyd"}));
        QCOMPARE(trustedSetcapArgs(b, false), QStringList({"cap_net_admin=+ep", b + "/hx-pxyd"}));
    }

    void regressionsOnlyCountWhatWorkedBefore() {
        HealthSnapshot before = healthy();
        before.proxyOk = false; // offline before the swap: not the swap's fault afterwards
        HealthSnapshot after = healthy(200);
        after.proxyOk = false;
        QVERIFY(regressions(before, after).isEmpty()); // a new Mihomo pid / version is expected
        after.tunActive = false;
        QCOMPARE(regressions(before, after), QStringList{"TUN 不再生效"});
        QVERIFY(regressions(HealthSnapshot{}, HealthSnapshot{}).isEmpty());
    }

    // TUN in use, only hx-pxyd changed: it is renamed in, granted with the daemon-only command line before the
    // restart; the old copy is kept as a hard link, nothing staged is left behind, and the healthy watch keeps it.
    void capableUpdateGrantsBeforeRestart() {
        setUp("new hx-pxyd", "old mihomo");
        FakeRunner runner;
        runner.active = true;
        runner.mihomoCapable = true;
        DaemonLauncher l(inputs(), &runner, runningProber());
        l.setWatchTiming(fast());
        QSignalSpy checked(&l, &DaemonLauncher::updateChecked);
        l.start();
        QTRY_VERIFY(runner.saw("systemctl --user restart"));
        const QString grant = "pkexec setcap " + trustedSetcapArgs(QFileInfo(bin()).canonicalFilePath(), false).join(' ');
        QVERIFY(runner.saw(grant));
        QVERIFY(runner.log.indexOf(grant) < runner.log.indexOf(QRegularExpression(".*systemctl --user restart.*")));
        QCOMPARE(readAll(bin("hx-pxyd")), QByteArray("new hx-pxyd"));
        QCOMPARE(readAll(bin("hx-pxyd.old")), QByteArray("old hx-pxyd"));
        QVERIFY(!QFile::exists(bin("mihomo.old")));
        QVERIFY(!QFile::exists(bin("hx-pxyd.new")) && !QFile::exists(bin("mihomo.new")));
        QTRY_COMPARE_WITH_TIMEOUT(checked.size(), 1, 5000);
        QVERIFY(checked.value(0).value(0).toBool());
        QVERIFY(!QFile::exists(bin(kRejectedName)));
        QVERIFY(!QFile::exists(stopMarkerPath(l.plan())));
    }

    // The kept copy (.old, same inode as the copy that ran before) exists for every reading the watch takes after
    // the restart and is still there after a good verdict, so a rollback is always possible while the watch runs.
    void oldCopyKeptThroughTheWatch() {
        setUp("new hx-pxyd", "new mihomo");
        FakeRunner runner;
        runner.active = true;
        runner.mihomoCapable = true;
        int afterRestart = 0, keptEachTime = 0;
        runner.health = [&](int n) {
            if (runner.saw("systemctl --user restart")) {
                ++afterRestart;
                if (QFile::exists(bin("hx-pxyd.old")) && QFile::exists(bin("mihomo.old"))) ++keptEachTime;
            }
            return healthy(n < 4 ? 100 : 200); // hx-pxyd replaces Mihomo once drained (new pid)
        };
        DaemonLauncher l(inputs(), &runner, runningProber());
        l.setWatchTiming(fast());
        QSignalSpy checked(&l, &DaemonLauncher::updateChecked);
        l.start();
        QTRY_COMPARE_WITH_TIMEOUT(checked.size(), 1, 5000);
        QVERIFY(checked.value(0).value(0).toBool());
        QVERIFY(afterRestart > 0);
        QCOMPARE(keptEachTime, afterRestart);
        QCOMPARE(readAll(bin("hx-pxyd.old")), QByteArray("old hx-pxyd"));
        QCOMPARE(readAll(bin("mihomo.old")), QByteArray("old mihomo"));
        QVERIFY(!QFile::exists(bin(kRejectedName)));
    }

    // Known gap: the watch lives in the GUI. A GUI that quits (or is taken over by --replace) mid-watch leaves no
    // verdict: no rollback, no update-rejected, the new copies stay live and the .old copies stay for a manual
    // rollback.
    void watchCancelledByQuitLeavesKeptCopiesAndNoVerdict() {
        setUp("new hx-pxyd", "old mihomo");
        FakeRunner runner;
        runner.active = true;
        runner.health = [&](int) {
            HealthSnapshot s = healthy();
            if (runner.saw("systemctl --user restart")) s.tunActive = false; // worse: would roll back
            return s;
        };
        {
            DaemonLauncher l(inputs(), &runner, runningProber());
            l.setWatchTiming({5000, 50, 2, 50, 5000});
            l.start();
            QTRY_VERIFY(runner.saw("systemctl --user restart"));
            QTRY_VERIFY(runner.healthReadings.load() >= 2); // the watch has taken a reading after the restart
        } // the GUI quits while the watch waits for the daemon to recover
        QCOMPARE(readAll(bin("hx-pxyd")), QByteArray("new hx-pxyd"));
        QCOMPARE(readAll(bin("hx-pxyd.old")), QByteArray("old hx-pxyd"));
        QVERIFY(!QFile::exists(bin(kRejectedName)));
    }

    // Declined (or failed) authorisation of a changed Mihomo (full command line): the old copies are renamed back,
    // nothing is restarted and nothing staged or kept is left behind.
    void declinedAuthorisationKeepsRunningVersion() {
        setUp("new hx-pxyd", "new mihomo");
        FakeRunner runner;
        runner.active = true;
        runner.mihomoCapable = true;
        runner.pkexecCode = 126;
        DaemonLauncher l(inputs(), &runner, runningProber());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_COMPARE(ready.size(), 1);
        QVERIFY(runner.saw("pkexec setcap " + trustedSetcapArgs(QFileInfo(bin()).canonicalFilePath(), true).join(' ')));
        QVERIFY(!runner.saw("systemctl --user restart"));
        QCOMPARE(readAll(bin("hx-pxyd")), QByteArray("old hx-pxyd"));
        QCOMPARE(readAll(bin("mihomo")), QByteArray("old mihomo"));
        for (const char *f : {"hx-pxyd.new", "mihomo.new", "hx-pxyd.old", "mihomo.old"}) QVERIFY2(!QFile::exists(bin(f)), f);
        QVERIFY(!l.updateNote().isEmpty());
    }

    // pkexec reports success but the new file still has no capability: treated like a decline.
    void grantNotVisibleRollsBackBeforeRestart() {
        setUp("new hx-pxyd", "old mihomo");
        FakeRunner runner;
        runner.active = true;
        runner.mihomoCapable = true;
        runner.grantOnSetcap = false;
        DaemonLauncher l(inputs(), &runner, runningProber());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_COMPARE(ready.size(), 1);
        QVERIFY(runner.saw("pkexec setcap"));
        QVERIFY(!runner.saw("systemctl --user restart"));
        QCOMPARE(readAll(bin("hx-pxyd")), QByteArray("old hx-pxyd"));
        QVERIFY(!QFile::exists(bin("hx-pxyd.old")));
        QVERIFY(!l.updateNote().isEmpty());
    }

    // No capability on the current copies (TUN never enabled): no prompt, plain swap.
    void withoutCapabilityNoPrompt() {
        setUp("new hx-pxyd", "old mihomo");
        FakeRunner runner;
        runner.active = true;
        DaemonLauncher l(inputs(), &runner, runningProber());
        l.setWatchTiming(fast());
        QSignalSpy checked(&l, &DaemonLauncher::updateChecked);
        l.start();
        QTRY_COMPARE_WITH_TIMEOUT(checked.size(), 1, 5000);
        QVERIFY(!runner.saw("pkexec"));
        QCOMPARE(readAll(bin("hx-pxyd")), QByteArray("new hx-pxyd"));
    }

    // After the restart TUN never comes back: the watch renames the old copy back, restarts, and remembers the
    // bundle, so the next start keeps the old version instead of swapping again.
    void worseAfterSwapRollsBackAndRemembers() {
        setUp("new hx-pxyd", "old mihomo");
        FakeRunner runner;
        runner.active = true;
        runner.health = [&](int) {
            HealthSnapshot s = healthy();
            // worse while the new hx-pxyd is in place
            if (readAll(bin("hx-pxyd")) == "new hx-pxyd" && runner.saw("systemctl --user restart")) s.tunActive = false;
            return s;
        };
        DaemonLauncher l(inputs(), &runner, runningProber());
        l.setWatchTiming(fast());
        QSignalSpy checked(&l, &DaemonLauncher::updateChecked);
        l.start();
        QTRY_COMPARE_WITH_TIMEOUT(checked.size(), 1, 5000);
        QVERIFY(!checked.value(0).value(0).toBool());
        QVERIFY(checked.value(0).value(1).toString().contains("TUN"));
        QCOMPARE(readAll(bin("hx-pxyd")), QByteArray("old hx-pxyd"));
        QVERIFY(QFile::exists(bin(kRejectedName)));
        QVERIFY(!QFile::exists(stopMarkerPath(l.plan()))); // Mihomo was never replaced: it keeps serving

        FakeRunner next;
        next.active = true;
        DaemonLauncher again(inputs(), &next, runningProber());
        QSignalSpy ready(&again, &DaemonLauncher::ready);
        again.start();
        QTRY_COMPARE(ready.size(), 1);
        QVERIFY(!next.saw("systemctl --user restart"));
        QCOMPARE(readAll(bin("hx-pxyd")), QByteArray("old hx-pxyd"));
        QVERIFY(!again.updateNote().isEmpty());
    }

    // The new hx-pxyd does not even start (the unit fails): the old copy is renamed back and started at once,
    // the bundle is remembered, and the daemon is not left crash-looping on the new binary.
    void newDaemonThatFailsToStartRollsBackAtOnce() {
        setUp("broken hx-pxyd", "old mihomo");
        FakeRunner runner;
        runner.active = true;
        runner.restartFails = [&] { return readAll(bin("hx-pxyd")) == "broken hx-pxyd"; };
        DaemonLauncher l(inputs(), &runner, runningProber());
        l.setWatchTiming(fast());
        QSignalSpy ready(&l, &DaemonLauncher::ready);
        l.start();
        QTRY_COMPARE(ready.size(), 1);
        QCOMPARE(readAll(bin("hx-pxyd")), QByteArray("old hx-pxyd"));
        QVERIFY(QFile::exists(bin(kRejectedName)));
        QVERIFY(runner.active);
        QVERIFY(l.updateNote().contains("回滚"));
    }

    // A changed Mihomo is judged again once hx-pxyd replaced it (new pid); worse then: roll back with the stop
    // marker so the old Mihomo binary is exec'd again.
    void replacedMihomoWorseRollsBackWithStop() {
        setUp("old hx-pxyd", "new mihomo");
        FakeRunner runner;
        runner.active = true;
        runner.health = [&](int n) {
            if (n < 4) return healthy(100);
            HealthSnapshot s = healthy(200); // the drained replacement
            s.proxyOk = readAll(bin("mihomo")) != "new mihomo";
            return s;
        };
        DaemonLauncher l(inputs(), &runner, runningProber());
        l.setWatchTiming(fast());
        QSignalSpy checked(&l, &DaemonLauncher::updateChecked);
        l.start();
        QTRY_COMPARE_WITH_TIMEOUT(checked.size(), 1, 5000);
        QVERIFY(!checked.value(0).value(0).toBool());
        QCOMPARE(readAll(bin("mihomo")), QByteArray("old mihomo"));
        QVERIFY(QFile::exists(stopMarkerPath(l.plan())));
    }
};

QTEST_GUILESS_MAIN(TestDaemonUpdate)
#include "test_daemon_update.moc"

// The window state one client process hands to the next (self-update restart, a newer build taking over): it
// round-trips, is read once, an old or foreign file is ignored, and the restart keeps --hidden but not --page.
#include <QFile>
#include <QTemporaryDir>
#include <QTest>

#include "app/handover_state.h"

class TestHandover : public QObject {
    Q_OBJECT
private slots:
    void roundTripAndTakeOnce() {
        QTemporaryDir tmp;
        const QString path = tmp.filePath("hx-pxy-handover.json");
        HandoverState h;
        h.page = 9;
        h.hidden = true;
        h.geometry = QRect(10, 20, 1300, 820);
        h.remoteTarget = "r1";
        h.fromVersion = "0.3.15";
        h.writtenAtMs = 1000000;
        QVERIFY(h.save(path));
        QCOMPARE(QFile(path).permissions() & (QFile::ReadGroup | QFile::ReadOther), QFile::Permissions());
        const auto got = HandoverState::take(path, 1000000 + 3000);
        QVERIFY(got.has_value());
        QCOMPARE(got->page, 9);
        QVERIFY(got->hidden);
        QCOMPARE(got->geometry, QRect(10, 20, 1300, 820));
        QCOMPARE(got->remoteTarget, QString("r1"));
        QCOMPARE(got->fromVersion, QString("0.3.15"));
        // read once: the next start is a plain start
        QVERIFY(!QFile::exists(path));
        QVERIFY(!HandoverState::take(path, 1000000 + 4000).has_value());
    }

    void staleOrBrokenIsIgnored() {
        QTemporaryDir tmp;
        const QString path = tmp.filePath("h.json");
        HandoverState h;
        h.page = 3;
        h.writtenAtMs = 1000;
        QVERIFY(h.save(path));
        QVERIFY(!HandoverState::take(path, 1000 + 10 * 60 * 1000).has_value());
        QVERIFY(!QFile::exists(path)); // still consumed
        QFile f(path);
        QVERIFY(f.open(QIODevice::WriteOnly));
        f.write("not json");
        f.close();
        QVERIFY(!HandoverState::take(path, 2000).has_value());
        // no geometry stays empty, so the window manager places the window
        HandoverState g;
        g.writtenAtMs = 5;
        QVERIFY(!HandoverState::fromJson(g.toJson())->geometry.isValid());
    }

    void restartKeepsHiddenDropsPage() {
        QCOMPARE(restartArguments({"--hidden", "--page", "9", "--theme", "dark"}), QStringList({"--hidden", "--theme", "dark"}));
        QCOMPARE(restartArguments({"--page=3", "--replace"}), QStringList());
        QCOMPARE(restartArguments({}), QStringList());
    }
};

QTEST_GUILESS_MAIN(TestHandover)
#include "test_handover.moc"

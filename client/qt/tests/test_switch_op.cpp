// SwitchOp: a toggle shows the asked-for state at once and takes one change at a time (issue #174).
#include <QSignalSpy>
#include <QTest>

#include "core/switch_op.h"

class TestSwitchOp : public QObject {
    Q_OBJECT

private slots:
    void showsTheTargetUntilTheDaemonAnswers() {
        SwitchOp op;
        QSignalSpy changed(&op, &SwitchOp::changed);
        QVERIFY(op.shown(true) && !op.shown(false));  // idle: the daemon's state
        QVERIFY(op.begin(true));
        QVERIFY(op.pending());
        QVERIFY(op.shown(false));            // on at once, before the daemon says so
        op.finish();
        QVERIFY(!op.pending());
        QVERIFY(!op.shown(false));           // the daemon refused: back to its state
        QCOMPARE(changed.count(), 2);
    }

    void dropsClicksWhileInFlight() {
        SwitchOp op;
        QVERIFY(op.begin(true));
        QVERIFY(!op.begin(false));            // a second click while the Apply runs
        QVERIFY(op.target());
        op.finish();
        op.finish();                          // a late duplicate answer changes nothing
        QVERIFY(op.begin(false));
    }
};

QTEST_GUILESS_MAIN(TestSwitchOp)
#include "test_switch_op.moc"

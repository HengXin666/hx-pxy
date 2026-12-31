// 改钉预览: parsing GET /listeners/repin, the default ticks, and which ids each write sends.
#include <QSignalSpy>
#include <QTest>

#include "core/listener_repin.h"

namespace {
const QByteArray kPlan = R"({"items":[
 {"listener_id":"l-d","listener_name":"harklane-04","old_node_id":"n-jp","old_node_name":"🇯🇵 日本 63","old_state":"retired","region":"JP","reason":"no_live_node_in_region"},
 {"listener_id":"l-a","listener_name":"pq7965","old_node_id":"n-us","old_node_name":"🇺🇸 美国 33","old_state":"retired","region":"US","new_node_id":"n9","new_node_name":"🇺🇸 United States 004"},
 {"listener_id":"l-g","listener_name":"ghost","old_node_id":"n-gone","old_state":"missing","reason":"region_unknown"},
 {"listener_id":"l-c","listener_name":"pq7966","old_node_id":"n-us2","old_node_name":"https 38.28.193.39 [US]","old_state":"disabled","region":"US","new_node_id":"n8","new_node_name":"美国极速07-rl"}
]})";
}  // namespace

class TestListenerRepin : public QObject {
    Q_OBJECT
private slots:
    void parsesRepinnableRowsFirst() {
        const auto rows = ListenerRepin::parse(kPlan);
        QCOMPARE(rows.size(), 4);
        QCOMPARE(rows[0].id, QString("l-a"));
        QCOMPARE(rows[1].id, QString("l-c"));
        QVERIFY(rows[1].repinnable());
        QVERIFY(!rows[2].repinnable());
        QCOMPARE(rows[3].oldNode, QString("n-gone"));  // a deleted node has no name left; its id stands in
        QCOMPARE(ListenerRepin::reasonLabel(rows[2].reason), QString("同地区没有能用的节点"));
        QCOMPARE(ListenerRepin::stateLabel("missing"), QString("已删除"));
    }

    void ticksRepinnableRowsByDefaultAndNeverStrandedOnes() {
        ListenerRepin repin(nullptr);
        repin.apply(ListenerRepin::parse(kPlan));
        QCOMPARE(repin.repinnableCount(), 2);
        QCOMPARE(repin.strandedCount(), 2);
        QCOMPARE(repin.checkedIds(true), QStringList({"l-a", "l-c"}));
        QVERIFY(repin.checkedIds(false).isEmpty());
        QCOMPARE(repin.checkedDeleteCount(), 0);
    }

    void eachWriteSendsOnlyItsOwnTickedRows() {
        ListenerRepin repin(nullptr);
        repin.apply(ListenerRepin::parse(kPlan));
        QSignalSpy changed(&repin, &ListenerRepin::changed);
        repin.setChecked("l-c", false);
        repin.setChecked("l-d", true);
        QCOMPARE(changed.count(), 2);
        repin.setChecked("l-d", true);  // no change, no signal
        QCOMPARE(changed.count(), 2);
        QCOMPARE(repin.checkedIds(true), QStringList({"l-a"}));
        QCOMPARE(repin.checkedIds(false), QStringList({"l-d"}));
        QCOMPARE(repin.checkedDeleteNames(), QStringList({"harklane-04"}));
        repin.checkAllStranded(true);
        QCOMPARE(repin.checkedIds(false), QStringList({"l-d", "l-g"}));
        repin.checkAllRepinnable(false);
        QVERIFY(repin.checkedIds(true).isEmpty());
        QCOMPARE(repin.rows().size(), 4);
    }

    void aFreshPlanResetsTheTicks() {
        ListenerRepin repin(nullptr);
        repin.apply(ListenerRepin::parse(kPlan));
        repin.setChecked("l-d", true);
        repin.apply(ListenerRepin::parse(kPlan));
        QVERIFY(repin.checkedIds(false).isEmpty());
    }
};

QTEST_GUILESS_MAIN(TestListenerRepin)
#include "test_listener_repin.moc"

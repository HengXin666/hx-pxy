// groups.delta (#145): a snapshot opens the stream, deltas carry only what changed; GroupsFeed hands the model the
// same list a whole `groups` payload would, and asks for a fresh stream when a version does not follow on.
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTest>

#include "core/groups_feed.h"

namespace {
QJsonObject member(const QString &name, int delay) {
    return {{"name", name}, {"type", "vless"}, {"udp", true}, {"delay", delay}, {"alive", delay > 0}};
}

QJsonObject group(const QString &name, const QString &now, const QJsonArray &all) {
    return {{"name", name}, {"type", "select"}, {"now", now}, {"hidden", false}, {"userHidden", false}, {"icon", ""},
            {"all", all}};
}

QByteArray json(const QJsonObject &o) { return QJsonDocument(o).toJson(QJsonDocument::Compact); }

QByteArray snapshot() {
    return json({{"version", 1},
                 {"groups", QJsonArray{group("pool", "a", {member("a", 10), member("b", 0), member("c", 30)}),
                                       group("GLOBAL", "pool", {member("pool", 10)})}}});
}

// b measured, pool switches to c, a new group goes first
QByteArray delta(int from) {
    return json({{"from", from},
                 {"version", from + 1},
                 {"order", QJsonArray{"fresh", "pool", "GLOBAL"}},
                 {"groups", QJsonArray{QJsonObject{{"name", "pool"},
                                                   {"head", QJsonObject{{"type", "select"}, {"now", "c"}}},
                                                   {"members", QJsonArray{member("b", 55)}}},
                                       QJsonObject{{"name", "fresh"},
                                                   {"head", QJsonObject{{"type", "url-test"}, {"now", "x"}}},
                                                   {"all", QJsonArray{member("x", 5)}}}}}});
}

// a measured again, on top of delta(1)
QByteArray delta2(int from) {
    return json({{"from", from},
                 {"version", from + 1},
                 {"groups", QJsonArray{QJsonObject{{"name", "pool"}, {"members", QJsonArray{member("a", 99)}}}}}});
}

QList<api::Group> lastList(const QSignalSpy &spy) { return spy.last().at(0).value<QList<api::Group>>(); }

QList<api::Group> expected() {
    return api::groupsFromJson(QJsonArray{
        QJsonObject{{"name", "fresh"}, {"type", "url-test"}, {"now", "x"}, {"all", QJsonArray{member("x", 5)}}},
        group("pool", "c", {member("a", 10), member("b", 55), member("c", 30)}),
        group("GLOBAL", "pool", {member("pool", 10)})});
}
}  // namespace

class TestGroupsFeed : public QObject {
    Q_OBJECT
private slots:
    void initTestCase() { qRegisterMetaType<QList<api::Group>>(); }

    void deltasRebuildTheWholeList() {
        GroupsFeed feed;
        QSignalSpy parsed(&feed, &GroupsFeed::parsed);
        feed.snapshot(snapshot());
        QVERIFY(parsed.wait(2000));
        QCOMPARE(lastList(parsed).size(), 2);
        feed.delta(delta(1));
        QTRY_COMPARE_WITH_TIMEOUT(parsed.size(), 2, 2000);
        QVERIFY(lastList(parsed) == expected());
    }

    void deltasBehindAParsingSnapshotWait() {
        GroupsFeed feed;
        QSignalSpy parsed(&feed, &GroupsFeed::parsed);
        QSignalSpy lost(&feed, &GroupsFeed::outOfSync);
        feed.snapshot(snapshot());
        feed.delta(delta(1));  // the snapshot is still parsing on the pool
        QVERIFY(parsed.wait(2000));
        QVERIFY(lastList(parsed) == expected());
        QCOMPARE(lost.size(), 0);
    }

    void aVersionGapAsksForANewStream() {
        GroupsFeed feed;
        QSignalSpy parsed(&feed, &GroupsFeed::parsed);
        QSignalSpy lost(&feed, &GroupsFeed::outOfSync);
        feed.snapshot(snapshot());
        QVERIFY(parsed.wait(2000));
        feed.delta(delta(7));
        QCOMPARE(lost.size(), 1);
        feed.delta(delta(1));  // nothing follows on until a new snapshot
        QCOMPARE(lost.size(), 2);
    }

    void hiddenHoldsChangesForTheLongInterval() {
        GroupsFeed feed;
        QSignalSpy parsed(&feed, &GroupsFeed::parsed);
        feed.snapshot(snapshot());
        QVERIFY(parsed.wait(2000));
        feed.setShown(false);
        QTest::qWait(GroupsFeed::kShownIntervalMs + 100);
        feed.delta(delta(1));
        QCOMPARE(parsed.size(), 2);  // the first change after a quiet spell shows at once (the tray menu)
        feed.delta(delta2(2));
        QTest::qWait(GroupsFeed::kShownIntervalMs * 2);
        QCOMPARE(parsed.size(), 2);  // held: off screen only the tray reads groups
        feed.setShown(true);         // back on screen it shows at once
        QCOMPARE(parsed.size(), 3);
        QCOMPARE(lastList(parsed).at(1).all.at(0).delay, 99);
    }
};

QTEST_GUILESS_MAIN(TestGroupsFeed)
#include "test_groups_feed.moc"

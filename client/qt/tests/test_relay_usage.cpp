// 中转页「最近使用」: parsing GET /listeners/usage, the row text, and the idle filters matching the daemon's re-check.
#include <QTest>

#include "models/relay_usage.h"

namespace {
const QByteArray kUsage = R"({"shared_member_tracked_since":"2026-12-30T12:00:00Z","items":[
 {"listener_id":"old-idle","upload_bytes":1048576,"download_bytes":2097152,"connections":42,"active_connections":0,"last_used_at":"2026-11-20T12:00:00Z","tracked_since":"2026-10-01T00:00:00Z"},
 {"listener_id":"recent","upload_bytes":10,"download_bytes":20,"connections":1,"active_connections":0,"last_used_at":"2027-01-01T09:00:00Z","tracked_since":"2026-10-01T00:00:00Z"},
 {"listener_id":"busy","active_connections":3,"last_used_at":"2026-11-01T00:00:00Z","tracked_since":"2026-10-01T00:00:00Z"},
 {"listener_id":"never-old","last_used_at":null,"tracked_since":"2026-10-01T00:00:00Z"},
 {"listener_id":"member-new","last_used_at":null,"tracked_since":"2026-12-30T12:00:00Z"}
]})";
const QDateTime kNow = QDateTime::fromString("2027-01-01T12:00:00Z", Qt::ISODate);
}  // namespace

class TestRelayUsage : public QObject {
    Q_OBJECT
private slots:
    void rowText() {
        const auto usage = relayusage::parse(kUsage);
        QCOMPARE(usage.size(), 5);
        QCOMPARE(relayusage::fields(usage["old-idle"], kNow).value("lastUsed").toString(), QString("42 天前"));
        QCOMPARE(relayusage::fields(usage["recent"], kNow).value("lastUsed").toString(), QString("3 小时前"));
        QCOMPARE(relayusage::fields(usage["busy"], kNow).value("lastUsed").toString(), QString("使用中"));
        const auto never = relayusage::fields(usage["member-new"], kNow);
        QCOMPARE(never.value("lastUsed").toString(), QString("从未"));
        QVERIFY(never.value("lastUsedTip").toString().contains("记账 2 天"));
        QVERIFY(relayusage::fields(usage["old-idle"], kNow).value("lastUsedTip").toString().contains("42 次连接"));
        // never-used sorts as the oldest, so 久未使用 lists it first
        QVERIFY(relayusage::fields(usage["never-old"], kNow).value("lastUsedSort").toLongLong() >
                relayusage::fields(usage["old-idle"], kNow).value("lastUsedSort").toLongLong());
    }

    void filtersFollowTheDaemonsRule() {
        const auto usage = relayusage::parse(kUsage);
        using F = relayusage::Filter;
        QVERIFY(relayusage::matches(usage["old-idle"], F::Idle30, kNow));
        QVERIFY(!relayusage::matches(usage["old-idle"], F::Never, kNow));  // it was used, just long ago
        QVERIFY(!relayusage::matches(usage["recent"], F::Idle30, kNow));
        QVERIFY(!relayusage::matches(usage["busy"], F::Idle30, kNow));  // an open connection outranks an old last use
        QVERIFY(relayusage::matches(usage["never-old"], F::Never, kNow));
        QVERIFY(relayusage::matches(usage["never-old"], F::Idle30, kNow));
        // a member counted for two days is "never" but cannot be "30 days unused" yet
        QVERIFY(relayusage::matches(usage["member-new"], F::Never, kNow));
        QVERIFY(!relayusage::matches(usage["member-new"], F::Idle30, kNow));
        QCOMPARE(relayusage::idleDays(relayusage::filterOf("idle30")), 30);
        QCOMPARE(relayusage::idleDays(relayusage::filterOf("never")), 0);
        QVERIFY(relayusage::filterOf("bogus") == F::All);
    }

    void confirmNamesYoungRows() {
        const QString text = relayusage::confirmText(relayusage::Filter::Never, {"a", "b"}, {"b"});
        QVERIFY(text.contains("这 2 个代理服务"));
        QVERIFY(text.contains("1 个记账还不满 7 天 (b)"));
    }
};

QTEST_GUILESS_MAIN(TestRelayUsage)
#include "test_relay_usage.moc"

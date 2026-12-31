// 被谁使用 (#233): GET /usage?window=24h into the 使用者 of 出口组 (by Mihomo group name) and 节点池 nodes (by
// hx-node-<fingerprint[:16]>): live users first, the rest of the window after them, each once; chips carry the caller
// and the call chain; a lookup with nothing behind it is empty.
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTest>

#include "core/used_by.h"

namespace {
QByteArray body() {
    const QJsonObject webx{{"key", "app:python3@svc:hark2api"}, {"kind", "app"}, {"label", "hark2api"}, {"process", "python3"},
                           {"caller", "hark2api"}, {"service", "hark2api"}, {"pid", 4242},
                           {"chain", QJsonArray{"webx 服务 hark2api", "hx-app-svc-hark2api-1a2b3c.service", "python3 (pid 4242)"}}};
    const QJsonObject firefox{{"key", "app:firefox"}, {"kind", "app"}, {"label", "Firefox"}, {"process", "firefox"},
                              {"caller", "Firefox"}, {"chain", QJsonArray{"firefox"}}};
    const QJsonObject bob{{"key", "service:hx-in-relay/bob"}, {"kind", "service"}, {"label", "中转服务 · bob"}, {"user", "bob"}};
    const QJsonObject group{{"name", "美国落地"},
                            {"consumers", QJsonArray{"app:python3@svc:hark2api"}},
                            {"recent", QJsonArray{"service:hx-in-relay/bob", "app:python3@svc:hark2api", "app:firefox"}}};
    const QJsonObject node{{"name", "hx-node-00000000000000a5"},
                           {"consumers", QJsonArray{}},
                           {"recent", QJsonArray{"app:firefox"}}};
    return QJsonDocument(QJsonObject{{"window", "24h"},
                                     {"consumers", QJsonArray{webx, firefox, bob}},
                                     {"groups", QJsonArray{group}},
                                     {"nodes", QJsonArray{node}}})
        .toJson();
}
}  // namespace

class TestUsedBy : public QObject {
    Q_OBJECT
private slots:
    void groupListsLiveUsersFirstEachOnce() {
        UsedBy used(nullptr);
        QSignalSpy changed(&used, &UsedBy::changed);
        QVERIFY(!used.available());
        used.apply(body());
        QCOMPARE(changed.count(), 1);
        QVERIFY(used.available());
        QCOMPARE(used.groupCount("美国落地"), 3);
        const QVariantList chips = used.group("美国落地");
        QCOMPARE(chips.size(), 3);
        QCOMPARE(chips.at(0).toMap().value("label").toString(), QStringLiteral("hark2api"));
        QCOMPARE(chips.at(0).toMap().value("live").toBool(), true);
        QCOMPARE(chips.at(1).toMap().value("label").toString(), QStringLiteral("中转服务 · bob"));
        QCOMPARE(chips.at(1).toMap().value("live").toBool(), false);
        QCOMPARE(chips.at(1).toMap().value("user").toString(), QStringLiteral("bob"));
        QCOMPARE(chips.at(2).toMap().value("key").toString(), QStringLiteral("app:firefox"));
    }

    void limitCutsTheChipsNotTheCount() {
        UsedBy used(nullptr);
        used.apply(body());
        QCOMPARE(used.group("美国落地", 1).size(), 1);
        QCOMPARE(used.groupCount("美国落地"), 3);
    }

    void chipCarriesCallerAndChain() {
        UsedBy used(nullptr);
        used.apply(body());
        const QVariantMap webx = used.group("美国落地").at(0).toMap();
        QCOMPARE(webx.value("caller").toString(), QStringLiteral("hark2api"));
        QCOMPARE(webx.value("chainText").toString(),
                 QStringLiteral("webx 服务 hark2api → hx-app-svc-hark2api-1a2b3c.service → python3 (pid 4242)"));
        // a chain of the process alone repeats the label: no second tooltip line
        const QVariantMap firefox = used.group("美国落地").at(2).toMap();
        QCOMPARE(firefox.value("chainText").toString(), QString());
    }

    void nodeMatchesOnTheFingerprintPrefix() {
        UsedBy used(nullptr);
        used.apply(body());
        QCOMPARE(UsedBy::nodeName(" 00000000000000a5ffff "), QStringLiteral("hx-node-00000000000000a5"));
        QCOMPARE(used.nodeCount("00000000000000a5ffff"), 1);
        const QVariantList chips = used.node("00000000000000a5ffff");
        QCOMPARE(chips.size(), 1);
        QCOMPARE(chips.at(0).toMap().value("label").toString(), QStringLiteral("Firefox"));
        QCOMPARE(chips.at(0).toMap().value("live").toBool(), false);
    }

    void unknownNamesAreEmpty() {
        UsedBy used(nullptr);
        used.apply(body());
        QVERIFY(used.group("兜底").isEmpty());
        QCOMPARE(used.groupCount("兜底"), 0);
        QVERIFY(used.node("ffffffffffffffff").isEmpty());
        QVERIFY(used.node("").isEmpty());
    }

    void aNewReplyReplacesTheOld() {
        UsedBy used(nullptr);
        used.apply(body());
        const int before = used.revision();
        used.apply(R"({"consumers":[],"groups":[],"nodes":[]})");
        QCOMPARE(used.revision(), before + 1);
        QCOMPARE(used.groupCount("美国落地"), 0);
    }
};

QTEST_MAIN(TestUsedBy)
#include "test_used_by.moc"

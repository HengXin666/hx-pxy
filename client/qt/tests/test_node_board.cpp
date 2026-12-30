// 节点看板 (#164): a GET /board/nodes page into rows with protocol, region and consumer icons; group health and the
// subscription line; /usage consumers; the filter's query string; selection by page, by name and by the whole filter.
#include <QDateTime>
#include <QJsonArray>
#include <QJsonObject>
#include <QTest>
#include <QUrlQuery>

#include "core/node_board.h"

namespace {
QJsonObject consumers() {
    return QJsonObject{
        {"app:/usr/bin/telegram-desktop", QJsonObject{{"kind", "app"}, {"label", "Telegram"}, {"icon", "telegram"}, {"process", "telegram-desktop"}}},
        {"agent:hxe-hub|claude", QJsonObject{{"kind", "agent"}, {"label", "统一入口 · claude"}}},
        {"service:hx-in-relay/alice", QJsonObject{{"kind", "service"}, {"label", "家宽出口服务"}, {"user", "alice"}}}};
}

QJsonObject page() {
    const QJsonObject hk{{"name", "🇭🇰 HK 01"}, {"type", "vless"}, {"region", "HK"}, {"state", "alive"}, {"delay", 90},
                         {"testedAt", "2026-12-30T10:00:00Z"}, {"groups", QJsonArray{"节点选择", "香港", "自动"}}, {"groupCount", 3},
                         {"tags", QJsonArray{"常用"}}, {"ip", QJsonObject{{"grade", "A"}, {"tags", QJsonArray{"住宅"}}}},
                         {"connections", 4}, {"rate", QJsonObject{{"up", 100}, {"down", 1948}}}, {"bytes", QJsonObject{{"up", 1024}, {"down", 0}}},
                         {"consumers", QJsonArray{"app:/usr/bin/telegram-desktop", "agent:hxe-hub|claude"}},
                         {"recent", QJsonArray{"agent:hxe-hub|claude", "service:hx-in-relay/alice"}}};
    const QJsonObject dead{{"name", "JP 02"}, {"type", "hysteria2"}, {"region", ""}, {"state", "dead"}, {"delay", 0},
                           {"groups", QJsonArray{}}, {"groupCount", 0}, {"tags", QJsonArray{}}, {"ip", QJsonValue::Null},
                           {"consumers", QJsonArray{}}, {"recent", QJsonArray{}}};
    const QJsonObject facets{{"regions", QJsonArray{QJsonObject{{"key", "HK"}, {"label", "香港"}, {"count", 1}},
                                                    QJsonObject{{"key", "-"}, {"label", "未知"}, {"count", 1}}}},
                             {"types", QJsonArray{QJsonObject{{"key", "vless"}, {"count", 1}}}},
                             {"states", QJsonArray{QJsonObject{{"key", "dead"}, {"count", 1}}}},
                             {"tags", QJsonArray{}}, {"inUse", 1}};
    return QJsonObject{{"total", 7000}, {"matched", 250}, {"offset", 0}, {"limit", 100},
                       {"items", QJsonArray{hk, dead}}, {"facets", facets}, {"consumers", consumers()}};
}
}  // namespace

class TestNodeBoard : public QObject {
    Q_OBJECT
private slots:
    void nodeRowsCarryIconsAndLabels() {
        NodeBoard b;
        b.applyNodes(page());
        QCOMPARE(b.total(), 7000);
        QCOMPARE(b.matched(), 250);
        const QVariantList rows = b.nodes();
        QCOMPARE(rows.size(), 2);
        const QVariantMap hk = rows[0].toMap();
        QCOMPARE(hk["protocol"].toString(), QString("VLESS"));
        QCOMPARE(hk["regionName"].toString(), QString("香港"));
        QCOMPARE(hk["stateLabel"].toString(), QString("可用"));
        QCOMPARE(hk["groupText"].toString(), QString("节点选择 · 香港 等 3 个"));
        QCOMPARE(hk["ipGrade"].toString(), QString("A"));
        QCOMPARE(hk["rateText"].toString(), QString("2.00 KB/s"));
        const QVariantList chips = hk["consumers"].toList();
        QCOMPARE(chips.size(), 3);  // live first, recent ones without repeats
        QCOMPARE(chips[0].toMap()["iconName"].toString(), QString("monitor"));
        QCOMPARE(chips[0].toMap()["brand"].toString(), QString("telegram"));
        QVERIFY(chips[0].toMap()["live"].toBool());
        QCOMPARE(chips[1].toMap()["iconName"].toString(), QString("sparkles"));
        QCOMPARE(chips[2].toMap()["iconName"].toString(), QString("send"));
        QVERIFY(!chips[2].toMap()["live"].toBool());
        const QVariantMap dead = rows[1].toMap();
        QCOMPARE(dead["protocol"].toString(), QString("Hysteria2"));
        QCOMPARE(dead["regionName"].toString(), QString("未知"));
        QCOMPARE(dead["stateTone"].toString(), QString("danger"));
        QCOMPARE(dead["delay"].toInt(), 0);
        QCOMPARE(b.facets()["types"].toList()[0].toMap()["label"].toString(), QString("VLESS"));
        QCOMPARE(b.facets()["states"].toList()[0].toMap()["label"].toString(), QString("不通"));
    }

    void unknownConsumerFallsBackToItsKey() {
        const QVariantMap chip = NodeBoard::consumerChip("device:192.168.1.23", QJsonObject{});
        QCOMPARE(chip["kind"].toString(), QString("device"));
        QCOMPARE(chip["iconName"].toString(), QString("wifi"));
        QCOMPARE(chip["label"].toString(), QString("192.168.1.23"));
        QCOMPARE(NodeBoard::kindIcon("local"), QString("house"));
    }

    void groupHealthAndSubscription() {
        NodeBoard b;
        const QJsonObject health{{"size", 10}, {"alive", 6}, {"dead", 2}, {"untested", 2}, {"p50", 120}, {"p90", 400}};
        b.applyGroups(QJsonObject{
            {"groups", QJsonArray{QJsonObject{{"name", "自动"}, {"type", "url-test"}, {"now", "HK 01"}, {"health", health},
                                              {"consumers", QJsonArray{}}, {"recent", QJsonArray{"agent:hxe-hub|claude"}}},
                                  QJsonObject{{"name", "GLOBAL"}, {"type", "select"}}}},
            {"consumers", consumers()},
            {"subscription", QJsonObject{{"name", "良心云"}, {"type", "remote"}, {"lastError", "502"}}}});
        QCOMPARE(b.groups().size(), 1);  // GLOBAL is not a group the user made
        const QVariantMap g = b.groups()[0].toMap();
        QCOMPARE(g["typeLabel"].toString(), QString("自动测速"));
        QCOMPARE(g["aliveRatio"].toDouble(), 0.75);
        QCOMPARE(g["consumers"].toList()[0].toMap()["kind"].toString(), QString("agent"));
        QCOMPARE(b.subscription()["lastError"].toString(), QString("502"));
        QCOMPARE(b.subscription()["updatedText"].toString(), QString("从未"));
        QCOMPARE(b.subscription()["nextText"].toString(), QString("自动更新已关"));

        const qint64 now = QDateTime::fromString("2026-12-30T12:00:00Z", Qt::ISODate).toSecsSinceEpoch();
        const QVariantMap s = NodeBoard::subscriptionView(
            QJsonObject{{"name", "x"}, {"type", "remote"}, {"updatedAt", "2026-12-30T10:00:00Z"}, {"autoUpdateMinutes", 720},
                        {"nextUpdateAt", "2026-12-30T22:00:00Z"}, {"usage", QJsonObject{{"upload", 0}, {"download", 1024}, {"total", 2048}}}},
            now);
        QCOMPARE(s["updatedText"].toString(), QString("2h00m前"));
        QCOMPARE(s["nextText"].toString(), QString("10h00m后自动更新"));
        QCOMPARE(s["usageText"].toString(), QString("1.00 KB / 2.00 KB"));
    }

    void usageConsumers() {
        NodeBoard b;
        b.applyUsage(QJsonObject{{"consumers", QJsonArray{
            QJsonObject{{"key", "service:hx-in-relay/alice"}, {"kind", "service"}, {"label", "家宽出口服务"}, {"user", "alice"},
                        {"connections", 3}, {"groups", QJsonArray{"节点选择"}}, {"nodes", QJsonArray{"a", "b", "c", "d"}}},
            QJsonObject{{"key", "~other"}, {"kind", "local"}}}}});
        QCOMPARE(b.consumers().size(), 1);
        const QVariantMap c = b.consumers()[0].toMap();
        QCOMPARE(c["kindLabel"].toString(), QString("代理服务"));
        QCOMPARE(c["user"].toString(), QString("alice"));
        QCOMPARE(c["nodeText"].toString(), QString("a · b · c"));
        QCOMPARE(c["nodeCount"].toInt(), 4);
    }

    void filterQueryString() {
        const QString path = NodeBoard::nodesPath({{"region", "HK"}, {"inUse", true}, {"q", "家宽 01"}, {"state", ""}}, 200, 100);
        QVERIFY(path.startsWith("/board/nodes?"));
        const QUrlQuery q(path.section('?', 1));
        QCOMPARE(q.queryItemValue("region"), QString("HK"));
        QCOMPARE(q.queryItemValue("inUse"), QString("1"));
        QCOMPARE(q.queryItemValue("q", QUrl::FullyDecoded), QString("家宽 01"));
        QCOMPARE(q.queryItemValue("offset"), QString("200"));
        QVERIFY(!q.hasQueryItem("state"));
    }

    void selection() {
        NodeBoard b;
        b.applyNodes(page());
        b.toggle("JP 02");
        QCOMPARE(b.selectedCount(), 1);
        QVERIFY(b.nodes()[1].toMap()["selected"].toBool());
        b.selectAllMatched();
        QVERIFY(b.allMatched());
        QCOMPARE(b.selectedCount(), 250);  // every match, not just this page
        b.toggle("JP 02");                 // leaving select-all keeps the page minus this one
        QVERIFY(!b.allMatched());
        QCOMPARE(b.selectedCount(), 1);
        b.setFilter("region", "HK");  // a new filter no longer names the same nodes
        QVERIFY(!b.allMatched());
        QCOMPARE(b.filter()["region"].toString(), QString("HK"));
        b.clearSelection();
        QCOMPARE(b.selectedCount(), 0);
        QCOMPARE(NodeBoard::actionText("disable", 12, ""), QString("已停用 12 个节点, 可在 订阅 → 增强 撤销"));
    }
};

QTEST_MAIN(TestNodeBoard)
#include "test_node_board.moc"

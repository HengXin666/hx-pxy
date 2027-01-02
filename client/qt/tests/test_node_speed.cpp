// 网速 (#253, #259, #261): a board row's speed cell, the stored results of the history popover, 测一下 against a fake
// daemon (light by default, one at a time, the toast line), the sampler's view with monthly and daily budgets and
// the keys its writes send, and the switch-close mode of /status with the body PUT /close-on-switch takes;
// the write-only IP audit source keys (#264).
#include <QDateTime>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTest>
#include <QUrlQuery>

#include "api/api_client.h"
#include "api/types.h"
#include "core/ip_audit_keys.h"
#include "core/node_board.h"
#include "core/node_speed.h"
#include "fake_daemon.h"

namespace {
const qint64 kNow = QDateTime::fromString("2027-01-02T12:00:00Z", Qt::ISODate).toSecsSinceEpoch();

QJsonObject speed(double median, const QString &band, const QString &source, const QString &at) {
    return QJsonObject{{"medianBytesPerSec", median}, {"minBytesPerSec", median / 2}, {"videoMinBytesPerSec", median / 3},
                       {"videoBand", band}, {"source", source}, {"testedAt", at}};
}

QJsonObject result(double median, const QString &band, const QString &source, const QString &at) {
    QJsonObject r = speed(median, band, source, at);
    r.insert("totalBytes", 12000000);
    r.insert("tested", 3);
    r.insert("failed", 1);
    r.insert("destinations", QJsonArray{
        QJsonObject{{"id", "cloudflare"}, {"label", "Cloudflare"}, {"kind", "cdn"}, {"avgBytesPerSec", 2097152}, {"error", ""}},
        QJsonObject{{"id", "netflix"}, {"label", "Netflix Open Connect"}, {"kind", "video"}, {"error", "HTTP 403"}}});
    return r;
}

QString queryOf(const QByteArray &request, const QString &key) {
    const QByteArray line = request.left(request.indexOf("\r\n"));
    const QByteArray target = line.split(' ').value(1);
    return QUrlQuery(QUrl::fromEncoded(target)).queryItemValue(key, QUrl::FullyDecoded);
}
}  // namespace

class TestNodeSpeed : public QObject {
    Q_OBJECT
private slots:
    void speedCellFromBoardRow() {
        const QVariantMap c = NodeSpeed::speedCell(speed(12582912, "1080p", "auto", "2027-01-02T09:00:00Z"), kNow);
        QVERIFY(c["hasSpeed"].toBool());
        QCOMPARE(c["speedText"].toString(), QString("12.0 MB/s"));
        QCOMPARE(c["videoBandLabel"].toString(), QString("1080p"));
        QCOMPARE(c["videoBandTone"].toString(), QString("info"));
        QCOMPARE(c["speedAgo"].toString(), QString("3h00m前"));
        QVERIFY(c["speedTip"].toString().contains("自动测"));
        QVERIFY(c["speedTip"].toString().contains("视频 1080p"));
        // never tested: the board sends null
        const QVariantMap none = NodeSpeed::speedCell(QJsonValue::Null, kNow);
        QVERIFY(!none["hasSpeed"].toBool());
        QCOMPARE(none["speedTip"].toString(), QString("还没测过网速"));
        // a test that reached no video destination shows no band badge
        QVERIFY(NodeSpeed::speedCell(speed(1048576, "unknown", "manual", ""), kNow)["videoBandLabel"].toString().isEmpty());
    }

    void boardRowCarriesSpeed() {
        QJsonObject n{{"name", "JP 01"}, {"type", "vless"}, {"state", "alive"}, {"delay", 80},
                      {"speed", speed(4194304, "4k", "manual", "2027-01-02T11:00:00Z")}};
        const QVariantMap row = NodeBoard::nodeRow(n, {}, {});
        QVERIFY(row["hasSpeed"].toBool());
        QCOMPARE(row["speedText"].toString(), QString("4.00 MB/s"));
        QCOMPARE(row["videoBand"].toString(), QString("4k"));
        n.insert("speed", QJsonValue::Null);
        QVERIFY(!NodeBoard::nodeRow(n, {}, {})["hasSpeed"].toBool());
    }

    void sortPathCarriesSpeed() {
        QVERIFY(NodeBoard::nodesPath({{"sort", "speed"}}, 0, 100).contains("sort=speed"));
        QVERIFY(NodeBoard::nodesPath({{"sort", "video"}}, 0, 100).contains("sort=video"));
    }

    void historyRowsScaleToFastest() {
        const QJsonArray results{result(2097152, "720p", "manual", "2027-01-02T11:30:00Z"),
                                 result(8388608, "4k", "auto", "2027-01-01T12:00:00Z")};
        const QVariantList rows = NodeSpeed::historyRows(results, kNow);
        QCOMPARE(rows.size(), 2);
        const QVariantMap a = rows[0].toMap(), b = rows[1].toMap();
        QCOMPARE(a["sourceLabel"].toString(), QString("手动"));
        QCOMPARE(b["sourceLabel"].toString(), QString("自动"));
        QCOMPARE(a["medianText"].toString(), QString("2.00 MB/s"));
        QCOMPARE(a["ratio"].toDouble(), 0.25);
        QCOMPARE(b["ratio"].toDouble(), 1.0);
        QCOMPARE(a["when"].toString(), QString("30m前"));
        QCOMPARE(a["failText"].toString(), QString("1 个目的地失败"));
        QCOMPARE(a["totalText"].toString(), QString("11.4 MB"));
        const QVariantList dests = a["destinations"].toList();
        QCOMPARE(dests.size(), 2);
        QCOMPARE(dests[0].toMap()["speedText"].toString(), QString("2.00 MB/s"));
        QCOMPARE(dests[1].toMap()["error"].toString(), QString("HTTP 403"));
        QVERIFY(dests[1].toMap()["speedText"].toString().isEmpty());
    }

    void resultTextForToast() {
        const QJsonObject done{{"node", "JP 01"}, {"summary", QJsonObject{{"tested", 4}, {"failed", 0}, {"totalBytes", 12582912},
                                                                          {"medianBytesPerSec", 5242880}, {"minBytesPerSec", 1048576},
                                                                          {"videoBand", "1080p"}}}};
        QCOMPARE(NodeSpeed::resultText("JP 01", done), QString("「JP 01」中位 5.00 MB/s, 最慢 1.00 MB/s, 视频 1080p · 用了 12.0 MB"));
        QJsonObject ledger = done;  // bytesUsed counts failed destinations too
        ledger.insert("bytesUsed", 2000000);
        QVERIFY(NodeSpeed::resultText("JP 01", ledger).endsWith("用了 1.91 MB"));
        const QJsonObject failed{{"summary", QJsonObject{{"tested", 0}, {"failed", 4}}}};
        QCOMPARE(NodeSpeed::resultText("JP 01", failed), QString("「JP 01」没测到网速: 目的地都失败了"));
    }

    void pathsEncodeNodeNames() {
        const QString p = NodeSpeed::testPath("🇯🇵 日本/01 & x", false);
        QVERIFY(p.startsWith("/speed/test?node="));
        QVERIFY(p.contains("mode=light"));
        QVERIFY(!p.contains(' '));
        // the name comes back whole ('&' and '+' encoded, '/' may stay: it is legal in a query)
        const QUrlQuery q(QUrl(QStringLiteral("http://x") + p, QUrl::StrictMode));
        QCOMPARE(q.queryItemValue("node", QUrl::FullyDecoded), QString("🇯🇵 日本/01 & x"));
        QCOMPARE(q.queryItemValue("mode"), QString("light"));
        QVERIFY(NodeSpeed::testPath("a", true).contains("mode=full"));
        QVERIFY(NodeSpeed::historyPath("a b").startsWith("/speed/history?node=a%20b"));
    }

    void testNowPostsLightOneAtATime() {
        FakeDaemon daemon(this);
        daemon.answer = [](const QByteArray &req) -> FakeDaemon::Answer {
            if (req.startsWith("POST /api/v1/client/speed/test"))
                return {200, R"({"node":"JP 01","destinations":[],"summary":{"tested":2,"failed":0,"totalBytes":6000000,
                               "medianBytesPerSec":3145728,"minBytesPerSec":2097152,"videoBand":"720p"}})"};
            if (req.startsWith("GET /api/v1/client/speed/history"))
                return {200, R"({"node":"JP 01","results":[{"source":"manual","medianBytesPerSec":3145728,"videoBand":"720p",
                               "testedAt":"2027-01-02T11:59:00Z","totalBytes":6000000,"tested":2,"failed":0,"destinations":[]}]})"};
            return {404, R"({"error":{"code":"not_found","message":"no"}})"};
        };
        api::ApiClient api;
        api.setBaseUrl(daemon.url());
        api.setToken("tkn");
        NodeSpeed ns;
        ns.setApi(&api);
        QSignalSpy tested(&ns, &NodeSpeed::tested);
        ns.loadHistory("JP 01");
        QTRY_COMPARE_WITH_TIMEOUT(ns.history().size(), 1, 5000);
        ns.test("JP 01");
        QCOMPARE(ns.testing(), QString("JP 01"));
        ns.test("HK 02");  // ignored while one runs
        QTRY_COMPARE_WITH_TIMEOUT(tested.count(), 1, 5000);
        QCOMPARE(tested[0][0].toString(), QString("JP 01"));
        QVERIFY(tested[0][2].toBool());
        QVERIFY(tested[0][1].toString().startsWith("「JP 01」中位 3.00 MB/s"));
        QVERIFY(ns.testing().isEmpty());
        const auto posts = daemon.all("POST /api/v1/client/speed/test");
        QCOMPARE(posts.size(), 1);
        QCOMPARE(queryOf(posts[0], "node"), QString("JP 01"));
        QCOMPARE(queryOf(posts[0], "mode"), QString("light"));
        QVERIFY(FakeDaemon::header(posts[0], "If-Match").isEmpty());
        // the open history of the tested node reloads
        QTRY_COMPARE_WITH_TIMEOUT(daemon.all("GET /api/v1/client/speed/history").size(), 2, 5000);
    }

    void testBusyIsAnError() {
        FakeDaemon daemon(this);
        daemon.answer = [](const QByteArray &) -> FakeDaemon::Answer {
            return {409, R"({"error":{"code":"probe_busy","message":"busy"}})"};
        };
        api::ApiClient api;
        api.setBaseUrl(daemon.url());
        api.setToken("tkn");
        NodeSpeed ns;
        ns.setApi(&api);
        QSignalSpy tested(&ns, &NodeSpeed::tested);
        ns.test("JP 01");
        QTRY_COMPARE_WITH_TIMEOUT(tested.count(), 1, 5000);
        QVERIFY(!tested[0][2].toBool());
        QVERIFY(tested[0][1].toString().contains("正在进行"));
    }

    void samplerViewMonthly() {
        // monthlyMB 0: 1% of the subscription's quota (CLIENT_API §3.14)
        const QJsonObject st{{"auto", true}, {"metered", false}, {"monthlyMB", 0},
                             {"budget", QJsonObject{{"bytes", 1000000000}, {"source", "subscription"}, {"quotaBytes", 100000000000LL}}},
                             {"usedMonthBytes", 250000000}, {"state", "idle"},
                             {"traffic", QJsonObject{{"todayBytes", 3900000}, {"monthBytes", 40000000}, {"autoMonthBytes", 12000000},
                                                     {"manualMonthBytes", 28000000}}},
                             {"last", QJsonObject{{"node", "JP 01"}, {"at", "2027-01-02T11:46:00Z"}, {"medianBytesPerSec", 6291456}}}};
        const QVariantMap v = SpeedSampler::viewOf(st, kNow);
        QVERIFY(v["on"].toBool());
        QVERIFY(v["monthly"].toBool());
        QCOMPARE(v["budgetMB"].toInt(), 0);
        const QVariantList choices = v["budgetChoices"].toList();
        QCOMPARE(choices.size(), 5);
        QCOMPARE(choices[0].toMap()["label"].toString(), QString("按订阅"));
        QCOMPARE(choices[3].toMap()["label"].toString(), QString("1 GB"));
        QCOMPARE(v["budgetNote"].toString(), QString("按订阅额度的 1%: 1 GB (订阅每月 100 GB)"));
        QCOMPARE(v["usedRatio"].toDouble(), 0.25);
        QCOMPARE(v["usedText"].toString(), QString("本月自动抽样用了 250 MB / 1 GB"));
        QCOMPARE(v["trafficText"].toString(), QString("本月所有测速共下载 40 MB: 自动抽样 12 MB, 手动测 28 MB; 今天 3.9 MB"));
        QCOMPARE(v["stateText"].toString(), QString("上次 14m前 测了「JP 01」: 中位 6.00 MB/s"));
        // the user's own budget
        const QJsonObject set{{"auto", false}, {"monthlyMB", 300}, {"budget", QJsonObject{{"bytes", 300000000}, {"source", "setting"}}}};
        QCOMPARE(SpeedSampler::viewOf(set, kNow)["budgetMB"].toInt(), 300);
        QVERIFY(SpeedSampler::viewOf(set, kNow)["budgetNote"].toString().isEmpty());
    }

    void samplerViewDailyFromOlderDaemon() {
        const QJsonObject st{{"auto", true}, {"metered", true}, {"dailyMB", 300}, {"dailyBudgetBytes", 300000000},
                             {"usedTodayBytes", 0}, {"state", "waiting"}, {"reason", "metered"}};
        const QVariantMap v = SpeedSampler::viewOf(st, kNow);
        QVERIFY(!v["monthly"].toBool());
        QCOMPARE(v["budgetMB"].toInt(), 300);
        QVERIFY(v["usedText"].toString().startsWith("今天"));
        QCOMPARE(v["budgetChoices"].toList().size(), 4);  // no 按订阅 before the monthly budget
        QVERIFY(v["trafficText"].toString().isEmpty());
        QCOMPARE(v["stateText"].toString(), QString("已标按流量计费, 自动抽样暂停"));
        QCOMPARE(SpeedSampler::stateText(QJsonObject{{"auto", false}}, kNow), QString("已关闭; 看板的网速只来自你手动测"));
        QCOMPARE(SpeedSampler::stateText(QJsonObject{{"auto", true}, {"monthlyMB", 300}, {"state", "waiting"}, {"reason", "budget"}}, kNow),
                 QString("本月预算用完, 下个月再测"));
        QCOMPARE(SpeedSampler::stateText(QJsonObject{{"auto", true}, {"state", "running"}, {"current", "HK 02"}}, kNow),
                 QString("正在测「HK 02」"));
    }

    void samplerWritesUseReportedKeys() {
        FakeDaemon daemon(this);
        QJsonObject state{{"auto", false}, {"metered", false}, {"monthlyMB", 0}, {"budget", QJsonObject{{"bytes", 1000000000}}}, {"state", "off"}};
        daemon.answer = [&](const QByteArray &req) -> FakeDaemon::Answer {
            if (req.startsWith("PUT")) {
                const QJsonObject b = FakeDaemon::body(req);
                for (auto it = b.begin(); it != b.end(); ++it) state.insert(it.key(), it.value());
            }
            return {200, QJsonDocument(state).toJson(QJsonDocument::Compact)};
        };
        api::ApiClient api;
        api.setBaseUrl(daemon.url());
        api.setToken("tkn");
        SpeedSampler s;
        s.setApi(&api);
        s.load();
        QTRY_VERIFY_WITH_TIMEOUT(s.loaded(), 5000);
        QVERIFY(!s.view()["on"].toBool());  // off by default
        s.setOn(true);
        QTRY_VERIFY_WITH_TIMEOUT(s.view()["on"].toBool(), 5000);
        QCOMPARE(FakeDaemon::body(daemon.last("PUT /api/v1/client/speed/sampler")), QJsonObject({{"auto", true}}));
        s.setBudgetMB(1000);
        QTRY_COMPARE_WITH_TIMEOUT(s.view()["budgetMB"].toInt(), 1000, 5000);
        QCOMPARE(FakeDaemon::body(daemon.last("PUT /api/v1/client/speed/sampler")), QJsonObject({{"monthlyMB", 1000}}));
        s.setMetered(true);
        QTRY_VERIFY_WITH_TIMEOUT(s.view()["metered"].toBool(), 5000);
        QCOMPARE(FakeDaemon::body(daemon.last("PUT /api/v1/client/speed/sampler")), QJsonObject({{"metered", true}}));
    }

    void samplerMissingOnOlderDaemonStaysHidden() {
        FakeDaemon daemon(this);
        daemon.answer = [](const QByteArray &) -> FakeDaemon::Answer { return {404, "404 page not found\n"}; };
        api::ApiClient api;
        api.setBaseUrl(daemon.url());
        api.setToken("tkn");
        SpeedSampler s;
        s.setApi(&api);
        s.load();
        QTRY_COMPARE_WITH_TIMEOUT(daemon.requests.size(), 1, 5000);
        QTest::qWait(50);
        QVERIFY(!s.loaded());
        QVERIFY(s.error().isEmpty());
    }

    void ipAuditKeysRowsAndWrites() {
        // fixed order, only the keys the daemon lists, never a key value
        const QVariantList rows = IpAuditKeys::rows({{"abuseipdb", true}, {"ipdata", false}, {"ipqualityscore", false}});
        QCOMPARE(rows.size(), 3);
        QCOMPARE(rows[0].toMap()["id"].toString(), QString("ipqualityscore"));
        QCOMPARE(rows[1].toMap()["id"].toString(), QString("ipdata"));
        QVERIFY(rows[2].toMap()["set"].toBool());
        FakeDaemon daemon(this);
        QJsonObject state{{"ipqualityscore", false}, {"ipdata", true}};
        daemon.answer = [&](const QByteArray &req) -> FakeDaemon::Answer {
            if (req.startsWith("PUT")) {
                const QJsonObject b = FakeDaemon::body(req);
                if (b.contains("ipqualityscore")) state.insert("ipqualityscore", true);
                for (const auto &c : b.value("clear").toArray()) state.insert(c.toString(), false);
            }
            return {200, QJsonDocument(state).toJson(QJsonDocument::Compact)};
        };
        api::ApiClient api;
        api.setBaseUrl(daemon.url());
        api.setToken("tkn");
        IpAuditKeys keys;
        keys.setApi(&api);
        QSignalSpy saved(&keys, &IpAuditKeys::saved);
        keys.load();
        QTRY_VERIFY_WITH_TIMEOUT(keys.loaded(), 5000);
        keys.setKey("ipqualityscore", "  ");  // blank: nothing sent
        keys.setKey("ipqualityscore", " sk-123 ");
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 1, 5000);
        QCOMPARE(daemon.all("PUT").size(), 1);
        QCOMPARE(FakeDaemon::body(daemon.last("PUT")), QJsonObject({{"ipqualityscore", "sk-123"}}));
        QVERIFY(keys.sources()[0].toMap()["set"].toBool());
        QVERIFY(!QJsonDocument(QJsonArray::fromVariantList(keys.sources())).toJson().contains("sk-123"));
        QTRY_VERIFY_WITH_TIMEOUT(!keys.busy(), 5000);
        keys.clearKey("ipdata");
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 2, 5000);
        QCOMPARE(FakeDaemon::body(daemon.last("PUT")), QJsonObject({{"clear", QJsonArray{"ipdata"}}}));
        QTRY_VERIFY_WITH_TIMEOUT(!keys.sources()[1].toMap()["set"].toBool(), 5000);
    }

    void switchCloseModes() {
        const api::Status smart = api::Status::fromJson({{"mode", "rule"}, {"closeOnSwitch", true}, {"switchClose", "smart"}});
        QCOMPARE(smart.switchClose, QString("smart"));
        QCOMPARE(smart.switchCloseBody("all"), QJsonObject({{"mode", "all"}}));
        QCOMPARE(api::Status::fromJson({{"mode", "rule"}, {"switchClose", "all"}}).switchClose, QString("all"));
        // a daemon before the modes: closeOnSwitch only, read as smart / off, written as {"enabled"}
        const api::Status old = api::Status::fromJson({{"mode", "rule"}, {"closeOnSwitch", false}});
        QCOMPARE(old.switchClose, QString("off"));
        QCOMPARE(old.switchCloseBody("all"), QJsonObject({{"enabled", true}}));
        QCOMPARE(old.switchCloseBody("off"), QJsonObject({{"enabled", false}}));
        QCOMPARE(api::Status::fromJson({{"mode", "rule"}}).switchClose, QString("smart"));
    }
};

QTEST_GUILESS_MAIN(TestNodeSpeed)
#include "test_node_speed.moc"

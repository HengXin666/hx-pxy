// 智能选配 (#263) and 失效节点清理 (#260) without a daemon: GET /smart-pick -> one entry per purpose with its region
// rows (reason text, score parts, best only when it is another node, pending, last switch), the toggle and unpin
// round trips against a local fake daemon (path, body, no If-Match, the list read again); the cleanup plan's default
// ticks (every `remove` entry, no source delete), 源头删除 refused where the source cannot delete, the confirm body,
// the per-entry results and the tombstones with restore.
#include <QJsonArray>
#include <QSignalSpy>
#include <QTest>

#include "api/api_client.h"
#include "core/node_cleanup.h"
#include "core/smart_pick.h"
#include "fake_daemon.h"

namespace {

const QByteArray kView = R"({"weights":{"latency":0.35,"speed":0.4,"purity":0.25},"switchMargin":1.2,"confirmRounds":2,
  "slotsPerRound":4,"nextAt":"2030-01-01T00:00:00Z","slots":[
  {"id":"ai:US","purpose":"ai","purposeLabel":"AI","region":"US","regionLabel":"美国","group":"CLAUDE","enabled":true,
   "pinned":false,"current":"US-03","candidates":6,"reason":"confirming",
   "score":{"node":"US-03","delayMs":182,"medianBytesPerSec":2100000,"speedKnown":true,"band":"fair","latency":0.86,"speed":0.61,"purity":0.5,"total":66.5},
   "best":{"node":"US-05","delayMs":151,"medianBytesPerSec":7800000,"speedKnown":true,"band":"native-residential","latency":0.89,"speed":0.89,"purity":1,"total":91.7},
   "pending":{"node":"US-05","rounds":1},
   "lastSwitch":{"from":"US-01","to":"US-03","reason":"autopick","at":"2027-01-02T10:00:00Z"},"roundAt":"2027-01-02T11:56:00Z"},
  {"id":"ai:any","purpose":"ai","purposeLabel":"AI","region":"any","regionLabel":"任意地区","group":"CLAUDE","enabled":false,
   "pinned":false,"current":"","candidates":9,"reason":"disabled"},
  {"id":"default:any","purpose":"default","purposeLabel":"默认出口","region":"any","regionLabel":"任意地区","group":"漏网之鱼",
   "enabled":true,"pinned":true,"current":"HK-02","candidates":18,"reason":"pinned",
   "score":{"node":"HK-02","delayMs":46,"medianBytesPerSec":0,"speedKnown":false,"band":"unknown","latency":1,"speed":0.5,"purity":0.3,"total":62.5},
   "best":{"node":"HK-02","delayMs":46,"medianBytesPerSec":0,"speedKnown":false,"band":"unknown","latency":1,"speed":0.5,"purity":0.3,"total":62.5}}]})";

const QByteArray kPlan = R"({"dry_run":false,"plan_id":"cp-7","expires_at":"2030-01-01T00:10:00Z","scanned":312,
  "truncated":false,"removable":3,"items":[
  {"node_id":"n_sg","display_name":"SG-04","protocol":"hysteria2","reason":"probe_failed","consecutive_failures":9,
   "sources":[{"subscription_name":"良心云"}],"referenced_by":["美国落地"],"referenced_by_listeners":[],"origin":"subscription",
   "source":{"kind":"subscription","deletable":false},"source_deletable":false,"action":"skip_referenced"},
  {"node_id":"n_hk","display_name":"HK-07","protocol":"trojan","reason":"probe_failed","consecutive_failures":12,
   "sources":[{"subscription_name":"良心云"},{"subscription_name":"良心云"}],"referenced_by":[],"referenced_by_listeners":[],
   "origin":"subscription","source":{"kind":"subscription","deletable":false},"source_deletable":false,"action":"remove"},
  {"node_id":"n_cf","display_name":"CF-sfo2","protocol":"vless","reason":"probe_failed","consecutive_failures":31,
   "sources":[],"referenced_by":[],"referenced_by_listeners":[],"origin":"subscription",
   "source":{"kind":"cf_worker","deletable":true,"detail":"hx-fleet-sfo2"},"source_deletable":true,"action":"remove"},
  {"node_id":"n_jp","display_name":"JP-03","protocol":"vmess","reason":"retired","consecutive_failures":0,
   "sources":[],"referenced_by":[],"referenced_by_listeners":[],"origin":"residential",
   "source":{"kind":"residential","deletable":false},"source_deletable":false,"action":"remove"}]})";

// the request line with %3A and friends decoded: slot ids carry a colon, which the client percent-encodes
QByteArray lineOf(const QByteArray &req) { return QByteArray::fromPercentEncoding(req.left(req.indexOf("\r\n"))); }
QByteArray lastDecoded(const FakeDaemon &d, const QByteArray &startsWith) {
    QByteArray hit;
    for (const auto &r : d.requests)
        if (lineOf(r).startsWith(startsWith)) hit = r;
    return hit;
}

QVariantMap slotOf(const SmartPick &p, int purpose, int slot) {
    return p.purposes().at(purpose).toMap().value("slots").toList().at(slot).toMap();
}

}  // namespace

class TestSmartPick : public QObject {
    Q_OBJECT
private slots:
    void slotsGroupByPurpose() {
        SmartPick p(nullptr);
        p.apply(QJsonDocument::fromJson(kView).object(), QDateTime::fromString("2027-01-02T12:00:00Z", Qt::ISODate));
        QCOMPARE(p.purposes().size(), 2);
        QCOMPARE(p.slotCount(), 3);
        QCOMPARE(p.enabledCount(), 2);
        QVERIFY(p.rulesText().contains(QStringLiteral("延迟 35%")));
        QVERIFY(p.rulesText().contains(QStringLiteral("高 20%")));
        const QVariantMap ai = p.purposes().at(0).toMap();
        QCOMPARE(ai.value("purposeLabel").toString(), QStringLiteral("AI"));
        QCOMPARE(ai.value("enabledRegion").toString(), QStringLiteral("美国"));
        QCOMPARE(ai.value("pinned").toBool(), false);
        // the any-region slot comes first
        QCOMPARE(slotOf(p, 0, 0).value("id").toString(), QStringLiteral("ai:any"));
        QCOMPARE(slotOf(p, 0, 0).value("reasonText").toString(), QStringLiteral("未打开"));
        const QVariantMap us = slotOf(p, 0, 1);
        QCOMPARE(us.value("reasonText").toString(), SmartPick::reasonText("confirming"));
        QCOMPARE(us.value("score").toMap().value("total").toInt(), 67);
        QCOMPARE(us.value("score").toMap().value("delayText").toString(), QStringLiteral("182 ms"));
        QCOMPARE(us.value("score").toMap().value("bandText").toString(), QStringLiteral("一般"));
        const QVariantList parts = us.value("score").toMap().value("parts").toList();
        QCOMPARE(parts.size(), 3);
        QCOMPARE(parts.at(1).toMap().value("label").toString(), QStringLiteral("网速"));
        QCOMPARE(parts.at(1).toMap().value("weight").toInt(), 40);
        QVERIFY(us.value("hasBest").toBool());
        QCOMPARE(us.value("best").toMap().value("node").toString(), QStringLiteral("US-05"));
        QCOMPARE(us.value("pendingText").toString(), QStringLiteral("US-05 · 已领先 1 轮"));
        QCOMPARE(us.value("lastSwitchText").toString(), QStringLiteral("US-01 → US-03 · 智能选配 · 2 小时前"));
        QCOMPARE(us.value("roundText").toString(), QStringLiteral("4 分钟前"));
        // pinned purpose; the best is the current node, so it is not shown twice; unknown speed says so
        const QVariantMap def = p.purposes().at(1).toMap();
        QVERIFY(def.value("pinned").toBool());
        const QVariantMap any = slotOf(p, 1, 0);
        QVERIFY(!any.value("hasBest").toBool());
        QCOMPARE(any.value("score").toMap().value("speedText").toString(), QStringLiteral("没测过"));
        QCOMPARE(any.value("score").toMap().value("bandText").toString(), QStringLiteral("未验货"));
    }

    void toggleAndUnpinRoundTrip() {
        FakeDaemon daemon(this);
        bool aiAnyOn = false;
        daemon.answer = [&](const QByteArray &raw) -> FakeDaemon::Answer {
            const QByteArray req = lineOf(raw);
            if (req.startsWith("GET /api/v1/client/smart-pick")) {
                QJsonObject v = QJsonDocument::fromJson(kView).object();
                if (aiAnyOn) {
                    QJsonArray slots = v.value("slots").toArray();
                    QJsonObject us = slots.at(0).toObject(), any = slots.at(1).toObject();
                    us["enabled"] = false;
                    any["enabled"] = true;
                    slots[0] = us;
                    slots[1] = any;
                    v["slots"] = slots;
                }
                return {200, QJsonDocument(v).toJson(), "5"};
            }
            if (req.startsWith("PUT /api/v1/client/smart-pick/slots/ai:any")) {
                aiAnyOn = FakeDaemon::body(raw).value("enabled").toBool();
                return {200, R"({"id":"ai:any","enabled":true,"reason":"waiting"})", "5"};
            }
            if (req.startsWith("POST /api/v1/client/smart-pick/slots/default:any/unpin"))
                return {200, R"({"id":"default:any","pinned":false,"reason":"keep_best"})", "5"};
            if (req.startsWith("PUT /api/v1/client/smart-pick/slots/xx:zz"))
                return {400, R"({"error":{"code":"invalid_request","message":"未知用途"}})", "5"};
            return {404, "{}", "5"};
        };
        api::ApiClient api;
        api.setBaseUrl(daemon.url());
        api.setToken("tkn");
        api.setRevision(3);  // stale on purpose: the toggle must not send If-Match
        SmartPick p(&api);
        p.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(p.loaded(), 5000);
        QCOMPARE(p.purposes().at(0).toMap().value("enabledRegion").toString(), QStringLiteral("美国"));

        QSignalSpy done(&p, &SmartPick::done);
        p.setEnabled("ai:any", true);
        QCOMPARE(p.busy(), QStringLiteral("ai:any"));
        QTRY_COMPARE_WITH_TIMEOUT(done.count(), 1, 5000);
        QCOMPARE(done.at(0).at(1).toBool(), false);
        const QByteArray put = lastDecoded(daemon, "PUT /api/v1/client/smart-pick/slots/ai:any");
        QCOMPARE(FakeDaemon::body(put).value("enabled").toBool(), true);
        QVERIFY(FakeDaemon::header(put, "If-Match").isEmpty());
        // the list is read again: the purpose's US slot went off with it
        QTRY_COMPARE_WITH_TIMEOUT(p.purposes().at(0).toMap().value("enabledRegion").toString(), QStringLiteral("任意地区"), 5000);
        QCOMPARE(p.busy(), QString());

        p.unpin("default:any");
        QTRY_COMPARE_WITH_TIMEOUT(done.count(), 2, 5000);
        QVERIFY(!lastDecoded(daemon, "POST /api/v1/client/smart-pick/slots/default:any/unpin").isEmpty());

        p.setEnabled("xx:zz", true);
        QTRY_COMPARE_WITH_TIMEOUT(done.count(), 3, 5000);
        QCOMPARE(done.at(2).at(1).toBool(), true);
    }

    void planTicksAndConfirmBody() {
        NodeCleanup c(nullptr);
        c.applyPlan(QJsonDocument::fromJson(kPlan).object(), QDateTime::fromString("2027-01-02T12:00:00Z", Qt::ISODate));
        QVERIFY(c.hasPlan());
        QCOMPARE(c.entries().size(), 4);
        QCOMPARE(c.removableCount(), 3);
        // removable first, the referenced one last
        QCOMPARE(c.entries().at(0).toMap().value("id").toString(), QStringLiteral("n_hk"));
        QCOMPARE(c.entries().at(3).toMap().value("id").toString(), QStringLiteral("n_sg"));
        const QVariantMap sg = c.entries().at(3).toMap();
        QCOMPARE(sg.value("actionText").toString(), QStringLiteral("被引用, 不清"));
        QVERIFY(!sg.value("checked").toBool());
        QVERIFY(sg.value("detail").toString().contains(QStringLiteral("被组 美国落地 引用")));
        const QVariantMap hk = c.entries().at(0).toMap();
        QVERIFY(hk.value("checked").toBool());
        QCOMPARE(hk.value("detail").toString(), QStringLiteral("连续失败 12 次 · 来自 良心云"));
        QCOMPARE(c.entries().at(2).toMap().value("originText").toString(), QStringLiteral("住宅"));
        QCOMPARE(c.checkedCount(), 3);
        QCOMPARE(c.sourceDeleteCount(), 0);
        QVERIFY(c.planText().contains(QStringLiteral("可清理 3 个")));

        // a held-back entry cannot be ticked into the body; source delete only where deletable
        c.setChecked("n_sg", true);
        c.setSourceDelete("n_hk", true);
        QCOMPARE(c.sourceDeleteCount(), 0);
        c.setChecked("n_cf", false);
        c.setSourceDelete("n_cf", true);  // ticks the entry too
        QCOMPARE(c.checkedCount(), 3);
        QCOMPARE(c.sourceDeleteNames(), QStringList{QStringLiteral("CF-sfo2")});
        QJsonObject body = c.confirmBody();
        QCOMPARE(body.value("confirm").toBool(), true);
        QCOMPARE(body.value("node_ids").toArray().size(), 3);
        QCOMPARE(body.value("source_delete").toArray(), QJsonArray{"n_cf"});
        // unticking the entry drops its source delete from the body
        c.setChecked("n_cf", false);
        body = c.confirmBody();
        QCOMPARE(body.value("node_ids").toArray().size(), 2);
        QCOMPARE(body.value("source_delete").toArray().size(), 0);
        c.checkAll(false);
        QCOMPARE(c.checkedCount(), 0);
        c.checkAll(true);
        QCOMPARE(c.checkedCount(), 3);
    }

    void confirmAndRestoreRoundTrip() {
        FakeDaemon daemon(this);
        bool restored = false;
        daemon.answer = [&](const QByteArray &req) -> FakeDaemon::Answer {
            if (req.startsWith("POST /api/v1/nodes/cleanup-plan")) return {200, kPlan, "1"};
            if (req.startsWith("POST /api/v1/nodes/cleanup/cp-7/confirm"))
                return {200, R"({"plan_id":"cp-7","deleted":2,"skipped":1,"source_deleted":0,"items":[
                    {"node_id":"n_hk","local":"deleted","source":"not_requested"},
                    {"node_id":"n_cf","local":"deleted","source":"failed","error":"timeout"},
                    {"node_id":"n_jp","local":"skipped_recovered","source":"skipped"}]})", "1"};
            if (req.startsWith("GET /api/v1/nodes/tombstones"))
                return {200, restored ? R"({"items":[]})"
                                      : R"({"items":[{"node_id":"n_hk","display_name":"HK-07","protocol":"trojan",
                                           "origin":"subscription","reason":"probe_failed","source_result":"not_requested",
                                           "deleted_at":"2027-01-02T12:00:00Z"}]})", "1"};
            if (req.startsWith("POST /api/v1/nodes/tombstones/n_hk/restore")) {
                restored = true;
                return {200, R"({"node_id":"n_hk","restored":true})", "1"};
            }
            return {404, "{}", "1"};
        };
        api::ApiClient main;
        main.setBaseUrl(daemon.url());
        main.setToken("tkn");
        NodeCleanup c(&main);
        c.makePlan();
        QTRY_VERIFY_WITH_TIMEOUT(c.hasPlan(), 5000);
        c.setSourceDelete("n_cf", true);
        QSignalSpy done(&c, &NodeCleanup::done);
        c.confirm();
        QTRY_COMPARE_WITH_TIMEOUT(done.count(), 1, 5000);
        QCOMPARE(done.at(0).at(1).toBool(), false);
        const QJsonObject sent = FakeDaemon::body(daemon.last("POST /api/v1/nodes/cleanup/cp-7/confirm"));
        QCOMPARE(sent.value("confirm").toBool(), true);
        QCOMPARE(sent.value("source_delete").toArray(), QJsonArray{"n_cf"});
        QVERIFY(c.confirmed());
        QCOMPARE(c.resultText(), QStringLiteral("删除 2 个 · 跳过 1 个"));
        const QVariantMap cf = c.entries().at(1).toMap();
        QCOMPARE(cf.value("localText").toString(), QStringLiteral("已删除"));
        QCOMPARE(cf.value("sourceText").toString(), QStringLiteral("源头删除失败"));
        QCOMPARE(cf.value("sourceTone").toString(), QStringLiteral("danger"));
        QCOMPARE(cf.value("error").toString(), QStringLiteral("timeout"));
        QCOMPARE(c.entries().at(2).toMap().value("localText").toString(), QStringLiteral("已恢复, 跳过"));
        // a used plan takes no more ticks
        c.setChecked("n_hk", false);
        QCOMPARE(c.checkedCount(), 3);
        QTRY_COMPARE_WITH_TIMEOUT(c.tombstones().size(), 1, 5000);
        QCOMPARE(c.tombstones().at(0).toMap().value("reasonText").toString(), QStringLiteral("连续探测失败"));

        c.restore("n_hk");
        QTRY_COMPARE_WITH_TIMEOUT(done.count(), 2, 5000);
        QCOMPARE(done.at(1).at(0).toString(), QStringLiteral("已恢复, 节点回到待检测"));
        QTRY_COMPARE_WITH_TIMEOUT(c.tombstones().size(), 0, 5000);
    }

    void expiredPlanSaysSo() {
        FakeDaemon daemon(this);
        daemon.answer = [&](const QByteArray &req) -> FakeDaemon::Answer {
            if (req.startsWith("POST /api/v1/nodes/cleanup-plan")) return {200, kPlan, "1"};
            if (req.startsWith("POST /api/v1/nodes/cleanup/"))
                return {409, R"({"error":{"code":"cleanup_plan_expired","message":"expired"}})", "1"};
            return {404, "{}", "1"};
        };
        api::ApiClient main;
        main.setBaseUrl(daemon.url());
        main.setToken("tkn");
        NodeCleanup c(&main);
        c.makePlan();
        QTRY_VERIFY_WITH_TIMEOUT(c.hasPlan(), 5000);
        QSignalSpy done(&c, &NodeCleanup::done);
        c.confirm();
        QTRY_COMPARE_WITH_TIMEOUT(done.count(), 1, 5000);
        QVERIFY(done.at(0).at(1).toBool());
        QVERIFY(c.error().contains(QStringLiteral("重新生成")));
        QVERIFY(!c.confirmed());
    }
};

QTEST_GUILESS_MAIN(TestSmartPick)
#include "test_smart_pick.moc"

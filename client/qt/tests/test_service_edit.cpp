// 中转 page dialogs without a daemon: the proxy service's shape and the knobs it allows, the node estimate of a
// rule source, the Web console's checks (one-node groups, LAN without auth, WebSocket kinds), create bodies for each
// source, edit bodies that carry the untouched group fields and never a stored credential, and the tenant form.
// With HXPXY_MOCK_URL / HXPXY_MOCK_TOKEN_FILE set (see test_backend_live) the last case creates and edits a service
// and a tenant against the mock daemon.
// JSON fixtures escape "/" as "\/": moc reads "//" inside a raw string as a comment and skips the class
#include <QFile>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTest>

#include "api/api_client.h"
#include "core/server_entry.h"
#include "core/server_relay.h"
#include "core/server_services.h"
#include "models/relay_rows.h"
#include "models/service_form.h"

namespace {
QJsonArray arr(const char *json) { return QJsonDocument::fromJson(json).array(); }
QJsonObject obj(const char *json) { return QJsonDocument::fromJson(json).object(); }

const serviceform::Classes kClasses{{"s1", "subscription"}, {"s2", "pool"}, {"s3", "residential"}};
const char *kNodes = R"([
 {"id":"n1","display_name":"🇯🇵东京 01","last_latency_ms":80,"sources":[{"subscription_id":"s1"}]},
 {"id":"n2","display_name":"🇯🇵大阪 02","last_latency_ms":3000,"sources":[{"subscription_id":"s1"}]},
 {"id":"n3","display_name":"🇭🇰香港 01","last_latency_ms":120,"sources":[{"subscription_id":"s1"}]},
 {"id":"n4","display_name":"pool-1","sources":[{"subscription_id":"s2"}]},
 {"id":"n5","display_name":"pool-2","sources":[{"subscription_id":"s2"}]}])";
const char *kShared = R"({"mode":"shared","mixed_bind_address":"0.0.0.0","mixed_port":7890,"ws_port":7891,"ws_public_port":443})";
const char *kGroup = R"({"id":"g1","name":"日本","strategy":"url-test","enabled":true,"version":4,"empty_behavior":"fail-closed",
 "dialer_proxy_group_id":"g9","fallback_target_id":"g8",
 "source_spec":{"node_ids":[],"subscription_ids":["s2"],"max_latency_ms":900,"limit":5,"include_direct":false,"test_url":"http:\/\/t"}})";
const char *kListener = R"({"id":"l1","name":"日本 入口","kind":"mixed","bind_address":"127.0.0.1","port":20101,"proxy_group_id":"g1",
 "auth_configured":true,"transport":{"type":""},"public_endpoint":{"host":"","port":0,"tls":false},"enabled":true,"version":7})";

QVariantMap named(QVariantMap f, const char *name) {
    f.insert("name", QString::fromUtf8(name));
    return f;
}
}  // namespace

class TestServiceEdit : public QObject {
    Q_OBJECT
private slots:
    void shapesAndTheirKnobs() {
        using serviceform::shapeFor;
        QCOMPARE(shapeFor({"s1"}, {}, false, kClasses), QString("subscription"));
        QCOMPARE(shapeFor({"s1", "s2"}, {}, false, kClasses), QString("mixed"));
        QCOMPARE(shapeFor({}, {"n1"}, false, kClasses), QString("manual"));
        QCOMPARE(shapeFor({}, {}, false, kClasses), QString("pool"));
        QCOMPARE(shapeFor({"s1"}, {}, true, kClasses), QString("direct"));
        const QVariantMap pool = serviceform::shapeInfo("pool");
        QVERIFY(pool.value("limit").toBool() && !pool.value("maxLatency").toBool() && !pool.value("regions").toBool());
        QVERIFY(!pool.value("strategies").toStringList().contains("sticky-sessions"));
        QVERIFY(serviceform::shapeInfo("subscription").value("regions").toBool());
        QVERIFY(serviceform::matchesRegion("🇯🇵大阪 02", "jp"));
        QVERIFY(!serviceform::matchesRegion("🇭🇰香港 01", "jp"));
    }

    void estimateFollowsTheShapesKnobs() {
        QVariantMap f = serviceform::newForm(obj(kShared));
        f.insert("sourceMode", "rule");
        f.insert("subscriptionIds", QStringList{"s1"});
        f.insert("maxLatency", "2000");
        f.insert("limit", "0");
        QCOMPARE(serviceform::estimate(f, arr(kNodes), kClasses), 2);  // 大阪 is over 2000 ms
        f.insert("regions", QStringList{"jp"});
        QCOMPARE(serviceform::estimate(f, arr(kNodes), kClasses), 1);
        QVERIFY(serviceform::problem(named(f, "x"), kClasses, 1).contains("1 个节点"));
        f.insert("subscriptionIds", QStringList{"s2"});  // a pool has no latency or region knob: never-measured members count
        QCOMPARE(serviceform::estimate(f, arr(kNodes), kClasses), 2);
        f.insert("limit", "1");
        QCOMPARE(serviceform::estimate(f, arr(kNodes), kClasses), 1);
    }

    void createChecksAndBodies() {
        QVariantMap f = serviceform::newForm(obj(kShared));
        QVERIFY(f.value("username").toString().startsWith("hx-"));
        QVERIFY(!f.value("password").toString().isEmpty());
        QCOMPARE(serviceform::problem(f, kClasses, 1), QString("填写服务名称"));
        f = named(f, "直连");
        QVERIFY(serviceform::problem(f, kClasses, 1).isEmpty());
        QJsonObject b = serviceform::createBody(f, kClasses);
        QCOMPARE(b.value("source_spec").toObject().value("include_direct").toBool(), true);
        QCOMPARE(b.value("empty_behavior").toString(), QString("direct"));
        QCOMPARE(b.value("strategy").toString(), QString("manual"));
        const QJsonObject l = b.value("listener").toObject();
        QCOMPARE(l.value("name").toString(), QString("直连 入口"));
        QCOMPARE(l.value("port").toInt(), 7890);
        QCOMPARE(l.value("bind_address").toString(), QString("0.0.0.0"));
        QVERIFY(l.value("auth").toObject().contains("password"));

        // not shared: 0.0.0.0 without an account is refused locally
        QVariantMap own = named(serviceform::newForm({}), "开放");
        own.insert("authEnabled", false);
        QVERIFY(serviceform::problem(own, kClasses, 1).contains("非环回"));
        own.insert("bindAddress", "127.0.0.1");
        QVERIFY(serviceform::problem(own, kClasses, 1).isEmpty());
        QVERIFY(!serviceform::createBody(own, kClasses).value("listener").toObject().contains("auth"));

        QVariantMap manual = named(f, "组");
        manual.insert("sourceMode", "manual");
        manual.insert("nodeIds", QStringList{"n1"});
        QVERIFY(serviceform::problem(manual, kClasses, 1).contains("至少选 2 个"));
        manual.insert("nodeIds", QStringList{"n1", "n3"});
        manual.insert("strategy", "sticky-sessions");  // not a manual group's strategy: the first allowed one goes out
        QVERIFY(serviceform::problem(manual, kClasses, 2).isEmpty());
        QCOMPARE(serviceform::createBody(manual, kClasses).value("strategy").toString(), QString("url-test"));

        QVariantMap rule = named(f, "池");
        rule.insert("sourceMode", "rule");
        rule.insert("subscriptionIds", QStringList{"s2"});
        rule.insert("regions", QStringList{"jp"});
        b = serviceform::createBody(rule, kClasses);
        const QJsonObject spec = b.value("source_spec").toObject();
        QVERIFY(!spec.contains("max_latency_ms"));  // would drop every never-measured pool member
        QVERIFY(!spec.contains("regions"));
        QCOMPARE(spec.value("limit").toInt(), 5);
        QCOMPARE(b.value("empty_behavior").toString(), QString("fail-closed"));

        QVariantMap pin = named(f, "钉");
        pin.insert("sourceMode", "pinned");
        QVERIFY(!serviceform::problem(pin, kClasses, 0).isEmpty());
        pin.insert("pinnedNode", "n3");
        b = serviceform::createBody(pin, kClasses);
        QCOMPARE(b.keys(), QStringList{"listener"});  // a pinned service takes no group fields
        QCOMPARE(b.value("listener").toObject().value("node_id").toString(), QString("n3"));

        QVariantMap res = named(f, "住宅");
        res.insert("sourceMode", "residential");
        QVERIFY(serviceform::problem(res, kClasses, 0).contains("住宅渠道"));
        res.insert("channelGroupId", "g-res");
        QCOMPARE(serviceform::createBody(res, kClasses).value("listener").toObject().value("proxy_group_id").toString(), QString("g-res"));

        QVariantMap ws = named(f, "WS");
        ws.insert("kind", "vless");
        QVERIFY(serviceform::problem(ws, kClasses, 1).contains("WebSocket"));
        ws.insert("publicHost", "pxy.example.com");
        QVERIFY(serviceform::problem(ws, kClasses, 1).isEmpty());
        const QJsonObject wl = serviceform::createBody(ws, kClasses).value("listener").toObject();
        QCOMPARE(wl.value("port").toInt(), 7891);
        QCOMPARE(wl.value("transport").toObject().value("ws_path").toString(), QString("/__hx-proxy__/hx-pxy"));
        QCOMPARE(wl.value("public_endpoint").toObject().value("port").toInt(), 443);
        QVERIFY(wl.value("public_endpoint").toObject().value("tls").toBool());
    }

    void editCarriesTheGroupAndNoCredentials() {
        const QVariantMap f = serviceform::editForm(obj(kListener), obj(kGroup), {});
        QVERIFY(f.value("username").toString().isEmpty() && f.value("password").toString().isEmpty());
        QCOMPARE(f.value("sourceMode").toString(), QString("rule"));
        QCOMPARE(f.value("name").toString(), QString("日本"));
        QVERIFY(serviceform::problem(f, kClasses, 2).isEmpty());
        QJsonObject b = serviceform::updateBody(f, obj(kGroup), kClasses);
        QCOMPARE(b.value("group_version").toInt(), 4);
        QCOMPARE(b.value("listener_version").toInt(), 7);
        QCOMPARE(b.value("listener_id").toString(), QString("l1"));
        QCOMPARE(b.value("dialer_proxy_group_id").toString(), QString("g9"));
        QCOMPARE(b.value("fallback_target_id").toString(), QString("g8"));
        QCOMPARE(b.value("strategy").toString(), QString("url-test"));
        const QJsonObject spec = b.value("source_spec").toObject();
        QCOMPARE(spec.value("max_latency_ms").toInt(), 900);  // a pool has no latency knob: the group's value stays
        QCOMPARE(spec.value("test_url").toString(), QString("http://t"));
        QJsonObject l = b.value("listener").toObject();
        QCOMPARE(l.value("port").toInt(), 20101);
        QVERIFY(!l.contains("auth") && !l.contains("clear_auth") && !l.contains("node_id"));

        QVariantMap open = f;
        open.insert("bindAddress", "0.0.0.0");
        open.insert("clearAuth", true);
        QVERIFY(serviceform::problem(open, kClasses, 2).contains("非环回"));
        open.insert("clearAuth", false);
        open.insert("replaceAuth", true);
        QVERIFY(serviceform::problem(open, kClasses, 2).contains("新的用户名"));
        open.insert("username", "u2");
        open.insert("password", "p2");
        QVERIFY(serviceform::problem(open, kClasses, 2).isEmpty());
        l = serviceform::updateBody(open, obj(kGroup), kClasses).value("listener").toObject();
        QCOMPARE(l.value("auth").toObject().value("username").toString(), QString("u2"));

        // pinned: the anchor group's policy goes back untouched; the pin only when it moved
        QJsonObject pl = obj(kListener);
        pl.insert("node_id", "n1");
        QVariantMap p = serviceform::editForm(pl, obj(kGroup), {});
        QVERIFY(p.value("pinned").toBool());
        b = serviceform::updateBody(p, obj(kGroup), kClasses);
        QCOMPARE(b.value("source_spec").toObject(), obj(kGroup).value("source_spec").toObject());
        QCOMPARE(b.value("strategy").toString(), QString("manual"));
        QVERIFY(!b.value("listener").toObject().contains("node_id"));
        p.insert("pin", "n3");
        QCOMPARE(serviceform::updateBody(p, obj(kGroup), kClasses).value("listener").toObject().value("node_id").toString(), QString("n3"));

        // a subscription rule edits its regions; an empty choice means any region
        QJsonObject sg = obj(kGroup);
        QJsonObject sspec = sg.value("source_spec").toObject();
        sspec.insert("subscription_ids", QJsonArray{"s1"});
        sspec.insert("regions", QJsonArray{"jp", "hk"});
        sg.insert("source_spec", sspec);
        QVariantMap r = serviceform::editForm(obj(kListener), sg, {});
        QCOMPARE(r.value("regions").toStringList(), (QStringList{"jp", "hk"}));
        r.insert("regions", QStringList{});
        QVERIFY(!serviceform::updateBody(r, sg, kClasses).value("source_spec").toObject().contains("regions"));

        // shared inbound: an edit binds where the shared inbound does
        const QVariantMap s = serviceform::editForm(obj(kListener), obj(kGroup), obj(kShared));
        QCOMPARE(serviceform::boundAddress(s), QString("0.0.0.0"));
        QCOMPARE(serviceform::port(s), 7890);
    }

    void requestUsesTheListenersGroup() {
        api::ApiClient main;
        ServerServices svc(&main);
        svc.applyAll(obj(kShared), arr(R"([{"id":"s1","name":"A","source_class":"subscription","enabled":true}])"), arr(kNodes), {},
                     QJsonArray{obj(kGroup)}, QJsonArray{obj(kListener)});
        QVERIFY(svc.canEdit("l1"));
        QVERIFY(!svc.canEdit("nope"));
        const QJsonObject req = svc.request(svc.editForm("l1"));
        QCOMPARE(req.value("method").toString(), QString("PUT"));
        QCOMPARE(req.value("path").toString(), QString("/proxy-services/g1"));
        QCOMPARE(svc.request(named(svc.newForm(), "n")).value("path").toString(), QString("/proxy-services"));
        QCOMPARE(svc.nodeChoices("香港", {"n1"}).size(), 2);  // the match plus the kept selection
        QSignalSpy saved(&svc, &ServerServices::saved);
        svc.save(svc.newForm());  // refused locally, nothing sent
        QCOMPARE(saved.count(), 1);
        QCOMPARE(saved.at(0).at(1).toString(), QString("填写服务名称"));
    }

    void tenantFormChecksAndBodies() {
        QVariantMap f = relayrows::tenantForm();
        QCOMPARE(f.value("pools").toStringList(), (QStringList{"sub", "subresi"}));
        QVERIFY(relayrows::tenantProblem(f).contains("名称"));
        f.insert("name", "bad-name");
        QVERIFY(!relayrows::tenantProblem(f).isEmpty());
        f.insert("name", "crawler_1");
        f.insert("quota", "1.5");
        f.insert("groups", "亚洲自动, 美国落地");
        QVERIFY(relayrows::tenantProblem(f).isEmpty());
        QJsonObject b = relayrows::tenantBody(f);
        QCOMPARE(b.value("name").toString(), QString("crawler_1"));
        QCOMPARE(qint64(b.value("resi_quota_bytes").toDouble()), qint64(1610612736));
        QCOMPARE(b.value("pools").toArray().size(), 4);
        QCOMPARE(b.value("pools").toArray().at(2).toString(), QString("group:亚洲自动"));
        f.insert("pools", QStringList{});
        QCOMPARE(relayrows::tenantProblem(f), QString("至少选一个池"));

        const QVariantMap e = relayrows::tenantForm(obj(R"({"id":"t1","name":"alice","pools":["resi","group"],
            "resi_quota_bytes":5368709120,"note":"x","version":3,"enabled":true})"));
        QCOMPARE(e.value("pools").toStringList(), QStringList{"resi"});
        QCOMPARE(e.value("groups").toString(), QString("*"));
        QCOMPARE(e.value("quota").toString(), QString("5"));
        b = relayrows::tenantBody(e);
        QVERIFY(!b.contains("name"));  // the name is the username prefix: fixed
        QCOMPARE(b.value("version").toInt(), 3);
        QCOMPARE(b.value("pools").toArray().last().toString(), QString("group"));
    }

    void againstTheMockDaemon() {
        const QByteArray url = qgetenv("HXPXY_MOCK_URL");
        const QByteArray tok = qgetenv("HXPXY_MOCK_TOKEN_FILE");
        if (url.isEmpty() || tok.isEmpty()) QSKIP("HXPXY_MOCK_URL / HXPXY_MOCK_TOKEN_FILE not set");
        QFile f(QString::fromLocal8Bit(tok));
        QVERIFY(f.open(QIODevice::ReadOnly));
        api::ApiClient main;
        main.setBaseUrl(QString::fromLatin1(url));
        main.setToken(f.readAll().trimmed());
        ServerServices svc(&main);
        QSignalSpy loaded(&svc, &ServerServices::loaded);
        svc.load();
        QTRY_VERIFY_WITH_TIMEOUT(loaded.count() >= 1 && !svc.loading(), 5000);
        QVERIFY(!svc.subscriptions().isEmpty());
        QSignalSpy saved(&svc, &ServerServices::saved);

        // a rule service over the first subscription (the mock's shared inbound: one port, username -> group)
        QVariantMap n = named(svc.newForm(), "测试服务");
        n.insert("sourceMode", "rule");
        n.insert("subscriptionIds", QStringList{"sub_1"});
        n.insert("strategy", "url-test");
        QVERIFY2(svc.problem(n).isEmpty(), qPrintable(svc.problem(n)));
        svc.save(n);
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 1, 3000);
        QVERIFY2(saved.at(0).at(0).toBool(), qPrintable(saved.at(0).at(1).toString()));
        QTRY_VERIFY_WITH_TIMEOUT(loaded.count() >= 2 && !svc.loading(), 3000);

        ServerRelay relay(&main);
        relay.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(!relay.loading() && relay.services()->rowCount() > 0, 3000);
        QString id;
        for (int i = 0; i < relay.services()->rowCount(); ++i)
            if (relay.services()->at(i).value("name").toString() == "测试服务 入口") id = relay.services()->idAt(i);
        QVERIFY(!id.isEmpty());
        QVERIFY(svc.canEdit(id));

        // edit: rename and set a new login; the old one is never read back
        QVariantMap e = svc.editForm(id);
        QVERIFY(e.value("password").toString().isEmpty());
        e.insert("name", "测试服务改");
        e.insert("replaceAuth", true);
        e.insert("username", "renamed");
        e.insert("password", "pw-2");
        svc.save(e);
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 2, 3000);
        QVERIFY2(saved.at(1).at(0).toBool(), qPrintable(saved.at(1).at(1).toString()));
        relay.refresh();
        QTRY_COMPARE_WITH_TIMEOUT(relay.listener(id).value("name").toString(), QString("测试服务改 入口"), 3000);
        QTRY_COMPARE_WITH_TIMEOUT(relay.services()->at(relay.services()->rowOf(id)).value("username").toString(), QString("renamed"), 3000);
        // the same (now stale) versions again: the daemon refuses, the dialog shows why
        svc.save(e);
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 3, 3000);
        QVERIFY(!saved.at(2).at(0).toBool());

        // a one-node group the daemon refuses is refused here first; a pinned node is the remedy
        QVariantMap one = named(svc.newForm(), "单节点");
        one.insert("sourceMode", "pinned");
        one.insert("pinnedNode", "n3");
        svc.save(one);
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 4, 3000);
        QVERIFY2(saved.at(3).at(0).toBool(), qPrintable(saved.at(3).at(1).toString()));

        // tenants: create reveals the secret once, edit changes pools and quota
        ServerEntry entry(&main);
        entry.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(entry.tenants()->rowCount() > 0 && !entry.loading(), 3000);
        QSignalSpy tsaved(&entry, &ServerEntry::tenantSaved);
        QSignalSpy secret(&entry, &ServerEntry::secretRevealed);
        QVariantMap t = entry.tenantForm({});
        t.insert("name", "bot_1");
        t.insert("quota", "2");
        entry.saveTenant(t);
        QTRY_COMPARE_WITH_TIMEOUT(tsaved.count(), 1, 3000);
        QVERIFY2(tsaved.at(0).at(0).toBool(), qPrintable(tsaved.at(0).at(1).toString()));
        QCOMPARE(secret.count(), 1);
        QCOMPARE(secret.at(0).at(0).toString(), QString("bot_1"));
        QTRY_VERIFY_WITH_TIMEOUT(entry.tenants()->rowCount() >= 3, 3000);
        QString tid;
        for (int i = 0; i < entry.tenants()->rowCount(); ++i)
            if (entry.tenants()->at(i).value("name").toString() == "bot_1") tid = entry.tenants()->idAt(i);
        QVariantMap te = entry.tenantForm(tid);
        QCOMPARE(te.value("quota").toString(), QString("2"));
        te.insert("pools", QStringList{"resi"});
        te.insert("groups", "*");
        entry.saveTenant(te);
        QTRY_COMPARE_WITH_TIMEOUT(tsaved.count(), 2, 3000);
        QVERIFY2(tsaved.at(1).at(0).toBool(), qPrintable(tsaved.at(1).at(1).toString()));
        QTRY_VERIFY_WITH_TIMEOUT(entry.tenants()->at(entry.tenants()->rowOf(tid)).value("poolsText").toString() == QString("resi, 全部代理组"), 3000);
        QCOMPARE(secret.count(), 1);  // an edit does not reveal anything
    }
};

QTEST_GUILESS_MAIN(TestServiceEdit)
#include "test_service_edit.moc"

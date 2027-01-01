// 出口 page and 节点 · 住宅 tab without a daemon: group rows (串联 / 并联 / 检测), members with node names,
// create and enable bodies, the profile name clash, site aliases and egress interfaces, residential rows, and
// refetches that keep rows (and their loaded members) in place.
// JSON fixtures escape "/" as "\/": moc reads "//" inside a raw string as a comment and skips the class
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTest>

#include "api/api_client.h"
#include "api/types.h"
#include "core/server_egress.h"
#include "core/server_groups.h"
#include "core/server_residential.h"
#include "models/exit_rows.h"
#include "models/relay_usage.h"
#include "models/residential_rows.h"
#include "models/group_model.h"

namespace {
QJsonArray arr(const char *json) { return QJsonDocument::fromJson(json).array(); }
QJsonObject obj(const char *json) { return QJsonDocument::fromJson(json).object(); }

const char *kGroups = R"([
 {"id":"g1","name":"香港自动","type":"subscription","strategy":"url-test","enabled":true,"version":3,
  "empty_behavior":"fail-closed","source_spec":{"node_ids":[],"subscription_ids":["s1"],"limit":5,
  "test_url":"http:\/\/cp.cloudflare.com\/generate_204","interval_seconds":120,"include_direct":false}},
 {"id":"g2","name":"落地","type":"custom","strategy":"manual","enabled":true,"version":1,"empty_behavior":"fail-closed",
  "dialer_proxy_group_id":"g1","source_spec":{"node_ids":["n1","n2"],"include_direct":false}},
 {"id":"g3","name":"并联","type":"custom","strategy":"fallback","enabled":false,"version":1,"empty_behavior":"direct",
  "source_spec":{"node_ids":[],"group_ids":["g1","g2"],"include_direct":false}}])";

QVariant role(const KeyedRowModel *m, int row, const char *name) {
    const auto roles = m->roleNames();
    return m->data(m->index(row), roles.key(name));
}
}  // namespace

class TestExitPage : public QObject {
    Q_OBJECT
private slots:
    void groupRowsDescribeSourceChainAndCheck() {
        api::ApiClient main;
        ServerGroups sg(&main, nullptr);
        sg.applySubscriptions(arr(R"([{"id":"s1","name":"机场 A","enabled":true},{"id":"s2","name":"停用","enabled":false}])"));
        sg.applyGroups(arr(kGroups));
        const KeyedRowModel *m = sg.groups();
        QCOMPARE(m->rowCount(), 3);
        QCOMPARE(role(m, 0, "strategyText").toString(), QString("自动测速"));
        QCOMPARE(role(m, 0, "sourceText").toString(), QString("订阅 机场 A · 取前 5"));
        QCOMPARE(role(m, 0, "checkText").toString(), QString("每 120 秒检测 cp.cloudflare.com"));
        QCOMPARE(role(m, 1, "chainText").toString(), QString("串联 经 香港自动"));
        QCOMPARE(role(m, 1, "checkText").toString(), QString("不测速, 由你选择成员"));
        QVERIFY(role(m, 1, "selectable").toBool());
        QCOMPARE(role(m, 2, "parallelText").toString(), QString("并联 香港自动, 落地"));
        QCOMPARE(role(m, 2, "typeText").toString(), QString("自定义"));
        QCOMPARE(sg.subscriptions().size(), 1);  // only enabled sources are offered
        QCOMPARE(sg.groupChoices().size(), 2);   // disabled g3 is not a valid member or dialer
    }

    void membersShowNodeNamesAndSurviveRefetch() {
        api::ApiClient main;
        ServerGroups sg(&main, nullptr);
        sg.applyNodes(arr(R"([{"fingerprint":"0123456789abcdef9999","display_name":"东京 01"}])"));
        sg.applyGroups(arr(kGroups));
        sg.applyMembers("g2", obj(R"({"members":["hx-node-0123456789abcdef","DIRECT"],"count":2,"now":"hx-node-0123456789abcdef"})"));
        const KeyedRowModel *m = sg.groups();
        const QVariantList members = role(m, 1, "members").toList();
        QCOMPARE(members.size(), 2);
        QCOMPARE(members.at(0).toMap().value("label").toString(), QString("东京 01"));
        QCOMPARE(members.at(0).toMap().value("name").toString(), QString("hx-node-0123456789abcdef"));
        QCOMPARE(role(m, 1, "nowLabel").toString(), QString("东京 01"));

        QSignalSpy reset(m, &QAbstractItemModel::modelReset);
        QSignalSpy changed(m, &QAbstractItemModel::dataChanged);
        sg.applyGroups(arr(kGroups));  // same list again: nothing moves, members stay
        QCOMPARE(reset.count(), 0);
        QCOMPARE(changed.count(), 0);
        QCOMPARE(role(m, 1, "memberCount").toInt(), 2);
    }

    void createBodyCarriesTheChoices() {
        const QJsonObject b = exitrows::createBody({{"name", " 美国链 "}, {"strategy", "fallback"},
                                                    {"subscriptionIds", QVariantList{"s1"}},
                                                    {"groupIds", QVariantList{"g1"}}, {"dialerId", "g2"}});
        QCOMPARE(b.value("name").toString(), QString("美国链"));
        QCOMPARE(b.value("strategy").toString(), QString("fallback"));
        QCOMPARE(b.value("dialer_proxy_group_id").toString(), QString("g2"));
        const QJsonObject spec = b.value("source_spec").toObject();
        QCOMPARE(spec.value("subscription_ids").toArray().at(0).toString(), QString("s1"));
        QCOMPARE(spec.value("group_ids").toArray().at(0).toString(), QString("g1"));
        QVERIFY(spec.value("node_ids").isArray());
        QCOMPARE(exitrows::createBody({{"name", "x"}, {"strategy", "bogus"}}).value("strategy").toString(), QString("url-test"));
        QVERIFY(!exitrows::createBody({{"name", "x"}}).contains("dialer_proxy_group_id"));
    }

    void enableBodyKeepsTheGroup() {
        const QJsonObject g = arr(kGroups).at(1).toObject();
        const QJsonObject b = exitrows::enabledBody(g, false);
        QCOMPARE(b.value("enabled").toBool(), false);
        QCOMPARE(b.value("version").toInt(), 1);
        QCOMPARE(b.value("dialer_proxy_group_id").toString(), QString("g1"));
        QCOMPARE(b.value("source_spec").toObject(), g.value("source_spec").toObject());
    }

    void profileNameClashIsFlaggedBeforeSaving() {
        GroupModel running;
        api::Group sel;
        sel.name = "节点选择";
        api::ProxyNode n;
        n.name = "香港 IPLC";
        sel.all << n;
        api::Group own;
        own.name = "香港自动";  // hx-pxy's own group, also running
        running.replace({sel, own});
        api::ApiClient main;
        ServerGroups sg(&main, &running);
        sg.applyGroups(arr(kGroups));
        QVERIFY(sg.profileClash("节点选择"));
        QVERIFY(sg.profileClash(" 香港 IPLC "));
        QVERIFY(!sg.profileClash("香港自动"));  // a duplicate of our own group is the daemon's error, not a profile clash
        QVERIFY(!sg.profileClash("新组"));

        QSignalSpy saved(&sg, &ServerGroups::saved);
        sg.create({{"name", "节点选择"}, {"strategy", "manual"}});  // refused locally, nothing sent
        QCOMPARE(saved.count(), 1);
        QCOMPARE(saved.at(0).at(0).toBool(), false);
        QCOMPARE(saved.at(0).at(2).toString(), QString("name_conflict"));
        QVERIFY(saved.at(0).at(1).toString().contains("节点选择"));
        QVERIFY(ServerGroups::saveError("name_conflict", "x", "A").contains("数据面保持上一版"));
    }

    void aliasesShowScopeUsersAndToggleOne() {
        api::ApiClient main;
        ServerEgress eg(&main);
        eg.applyRules(obj(R"({"rule_sets":[
            {"id":"b","name":"流媒体","enabled":true,"priority":20,"rules":[{"type":"domain_suffix","value":"netflix.com"},
             {"type":"domain_suffix","value":"nflxvideo.net"},{"type":"geosite","value":"disney"}],
             "routes":[{"proxy_group_id":"g1","action":{"type":"proxy_group","proxy_group_id":"g2"}},
                       {"proxy_group_id":"g2","action":{"type":"reject"}}]},
            {"id":"a","name":"内网","enabled":false,"priority":10,"rules":[{"type":"ip_cidr","value":"10.0.0.0/8"}]}]})"),
                      arr(kGroups));
        const KeyedRowModel *m = eg.aliases();
        QCOMPARE(role(m, 0, "id").toString(), QString("a"));  // by priority
        QCOMPARE(role(m, 0, "usedBy").toString(), QString("没有代理组引用"));
        QCOMPARE(role(m, 1, "ruleCount").toInt(), 3);
        QCOMPARE(role(m, 1, "matchText").toString(), QString("netflix.com, nflxvideo.net 等 3 个"));
        QCOMPARE(role(m, 1, "usedBy").toString(), QString("香港自动 → 落地 · 落地 → 阻断"));
        const QJsonArray sets = eg.aliasEnabledBody("a", true).value("rule_sets").toArray();
        QCOMPARE(sets.size(), 2);
        QCOMPARE(sets.at(1).toObject().value("enabled").toBool(), true);
        QCOMPARE(sets.at(0).toObject().value("enabled").toBool(), true);
        QCOMPARE(sets.at(0).toObject().value("rules").toArray().size(), 3);  // the rest is sent back untouched
    }

    void boundInterfaceComesFirst() {
        api::ApiClient main;
        ServerEgress eg(&main);
        eg.applyInspect(obj(R"({"tun_available":true,"interfaces":[
            {"name":"docker0","kind":"docker","up":true,"addresses":["172.17.0.1/16"]},
            {"name":"wlan0","kind":"host","up":true,"addresses":["192.168.1.5/24","fe80::1/64"]},
            {"name":"Meta","kind":"tun","up":true,"addresses":[]}]})"));
        eg.applyStatus(obj(R"({"running":true,"egress_interface":"wlan0"})"));
        const KeyedRowModel *m = eg.interfaces();
        QCOMPARE(eg.bound(), QString("wlan0"));
        QVERIFY(eg.tunAvailable());
        QCOMPARE(role(m, 0, "name").toString(), QString("wlan0"));
        QVERIFY(role(m, 0, "bound").toBool());
        QCOMPARE(role(m, 0, "addresses").toString(), QString("192.168.1.5/24, fe80::1/64"));
        QCOMPARE(role(m, 2, "kindText").toString(), QString("TUN"));
        eg.applyStatus(obj(R"({"running":true})"));  // host TUN gone: nothing bound
        QVERIFY(!role(m, 0, "bound").toBool());
    }

    void residentialRows() {
        api::ApiClient main;
        ServerResidential res(&main);
        res.applyProviders(arr(R"([{"id":"p1","name":"BP","vendor":"bestproxy","protocol":"socks5",
            "gateway_host":"gw.example","gateway_port":1080,"rotation_mode":"session-template","default_region_mode":"fixed",
            "default_region":"us","max_concurrent_sessions":5,"session_expiry_policy":"rotate","upstream_proxy_group_id":"g1",
            "credentials_configured":true,"enabled":true,"version":2},
            {"id":"p2","name":"W","vendor":"cf","protocol":"vless","rotation_mode":"cf-worker","worker_url_configured":false,
            "default_region_mode":"application-random","default_random_regions":["jp","sg"],"max_concurrent_sessions":1,
            "session_expiry_policy":"expire","enabled":true,"version":1}])"),
                           arr(kGroups));
        const KeyedRowModel *p = res.providers();
        QCOMPARE(role(p, 0, "gatewayText").toString(), QString("gw.example:1080"));
        QCOMPARE(role(p, 0, "rotationText").toString(), QString("粘滞会话"));
        QCOMPARE(role(p, 0, "upstreamText").toString(), QString("经 香港自动"));
        QCOMPARE(role(p, 0, "sessionText").toString(), QString("最多 5 · 到期换 IP"));
        QCOMPARE(role(p, 1, "gatewayText").toString(), QString("Worker 未配置"));
        QCOMPARE(role(p, 1, "regionText").toString(), QString("随机地区 · jp,sg"));

        res.applyChannels(arr(R"([{"id":"c1","name":"美国住宅","provider_id":"p1","providers":[{"name":"BP"},{"name":"W"}],
            "mode":"sticky","region_mode":"fixed","region":"us","endpoint":{"kind":"vless","bind_address":"127.0.0.1","port":30001},
            "public_endpoint":{"host":"res.example.com","port":443},"session_count":4,"active_session_count":2,
            "last_exit_ip":"203.0.113.9","rotate_count":7,"version":1},
            {"id":"c2","name":"旧","provider_id":"p1","provider_name":"BP","mode":"passthrough","region_mode":"fixed",
            "endpoint":{"kind":"socks","bind_address":"127.0.0.1","port":30002},"public_endpoint":{},"session_count":0,
            "active_session_count":1,"version":1}])"));
        const KeyedRowModel *c = res.channels();
        QCOMPARE(role(c, 0, "providerText").toString(), QString("BP, W"));
        QCOMPARE(role(c, 0, "modeText").toString(), QString("粘滞"));
        QCOMPARE(role(c, 0, "endpointText").toString(), QString("res.example.com:443"));
        QVERIFY(!role(c, 0, "endpointWarn").toBool());
        QCOMPARE(role(c, 0, "sessionText").toString(), QString("2/4 已分配"));
        QCOMPARE(role(c, 1, "endpointText").toString(), QString("127.0.0.1:30002"));
        QVERIFY(role(c, 1, "endpointWarn").toBool());
        QCOMPARE(role(c, 1, "sessionText").toString(), QString("1 个按需"));
        QCOMPARE(residential::testText(obj(R"({"success":true,"exit_ip":"1.2.3.4","latency_ms":320})")),
                 QString("可用 · 出口 1.2.3.4 · 320 ms"));
        QCOMPARE(residential::testText(obj(R"({"success":false,"error":"407"})")), QString("失败: 407"));
    }
    void groupsSayWhoUsesThemThroughWhichEntrance() {
        api::ApiClient main;
        ServerGroups sg(&main, nullptr);
        sg.applyGroups(arr(kGroups));
        const QJsonArray listeners = arr(R"([
 {"id":"l1","name":"claude","proxy_group_id":"g1"},
 {"id":"l2","name":"家里 NAS","proxy_group_id":"g1"},
 {"id":"l3","name":"落地口","proxy_group_id":"g2"},
 {"id":"l4","name":"美国落地入口","proxy_group_id":"g3"},
 {"id":"agg","name":"hx-shared-inbound-standard","proxy_group_id":"g2","shared_inbound_aggregate":true}])");
        const relayusage::Entries usage = relayusage::parse(R"({"items":[
 {"listener_id":"l1","consumers":[
   {"key":"\/usr\/bin\/claude","process":"claude","process_path":"\/usr\/bin\/claude","connections":5,"active":1,"last_seen":"2027-01-01T10:00:00Z"},
   {"key":"\/opt\/tool\/bin\/runner","process_path":"\/opt\/tool\/bin\/runner","connections":1,"active":0,"last_seen":"2027-01-01T09:00:00Z"}]},
 {"listener_id":"l2","consumers":[{"key":"ip:192.168.1.20","source_ip":"192.168.1.20","connections":2,"active":0,"last_seen":"2027-01-01T08:00:00Z"}]},
 {"listener_id":"l3","consumers":[]},
 {"listener_id":"l4","consumers":[{"key":"curl","process":"curl","connections":1,"active":0,"last_seen":"2027-01-01T08:00:00Z"}]},
 {"listener_id":"agg","consumers":[{"key":"curl","process":"curl","connections":1,"active":0,"last_seen":"2027-01-01T08:00:00Z"}]}]})");
        QCOMPARE(usage.value("l1").consumers.size(), 2);
        QCOMPARE(usage.value("l1").consumers.first().active, 1);
        sg.applyUsers(listeners, usage, true);
        const KeyedRowModel *m = sg.groups();
        QCOMPARE(role(m, 0, "usersText").toString(),
                 QString("谁在用: claude · runner (经 claude 入口); 局域网 192.168.1.20 (经 家里 NAS 入口)"));
        QCOMPARE(role(m, 0, "userCount").toInt(), 3);
        // the aggregate row of the shared inbound repeats its members' connections and is not an entrance
        QCOMPARE(role(m, 1, "usersText").toString(), QString("谁在用: 守护进程启动后还没有连接 · 入口 落地口"));
        QCOMPARE(role(m, 1, "userCount").toInt(), 0);
        QCOMPARE(role(m, 2, "usersText").toString(), QString("谁在用: curl (经 美国落地入口)"));
        sg.applyGroups(arr(kGroups));  // a refetch keeps the line
        QCOMPARE(role(m, 0, "userCount").toInt(), 3);
        sg.applyUsers(listeners, {}, false);  // remote server or an older daemon: entrances only
        QCOMPARE(role(m, 0, "usersText").toString(), QString("入口: claude · 家里 NAS"));
    }

    void usersLineIsBounded() {
        QJsonArray listeners;
        relayusage::Entries usage;
        listeners.append(QJsonObject{{"id", "l"}, {"name", "共享"}, {"proxy_group_id", "g"}});
        relayusage::Entry e;
        for (int i = 0; i < 9; ++i) e.consumers << relayusage::Consumer{QStringLiteral("p%1").arg(i), {}, {}, 1, 0, {}};
        usage.insert("l", e);
        const QVariantMap p = exitrows::usersPatch("g", listeners, usage, true);
        QCOMPARE(p.value("usersText").toString(), QString("谁在用: p0 · p1 · p2 · p3 · p4 · p5 (经 共享 入口) · 还有 3 个"));
        QCOMPARE(p.value("userCount").toInt(), 9);
        QCOMPARE(exitrows::usersPatch("none", listeners, usage, true).value("usersText").toString(), QString("没有代理服务用它"));
    }
};

QTEST_GUILESS_MAIN(TestExitPage)
#include "test_exit_page.moc"

// 规则拓扑 (#252) without a daemon: GET /topology pages -> rows (group facts, brand), the filter query string,
// paging (append keeps the rows, a live refetch updates in place, a moved list reloads), retarget round trip
// against a local fake daemon (PUT body, If-Match, the row moves, the next refetch confirms), the picker's
// sections and paging, and the node group form, PUT body and the group_referenced text. With HXPXY_MOCK_URL /
// HXPXY_MOCK_TOKEN_FILE set the last case retargets a rule on the mock daemon and puts it back.
#include <QFile>
#include <QJsonArray>
#include <QSignalSpy>
#include <QTest>
#include <QUrlQuery>

#include "api/api_client.h"
#include "core/node_groups.h"
#include "core/rule_topology.h"
#include "core/target_search.h"
#include "fake_daemon.h"
#include "models/topology_rules.h"

namespace {

QJsonObject ruleJson(int i, const QString &target, const QString &kind, int hits = 0) {
    const QString payload = QStringLiteral("site%1.com").arg(i);
    return {{"index", i},
            {"text", "DOMAIN-SUFFIX," + payload + "," + target},
            {"type", "DOMAIN-SUFFIX"},
            {"payload", payload},
            {"target", target},
            {"targetKind", kind},
            {"source", "profile"},
            {"fallback", false},
            {"edited", false},
            {"hits", hits},
            {"rate", hits * 100}};
}

// A topology of `n` rules: every third to the group AI, the rest DIRECT; the last is MATCH.
struct FakeTopology {
    QList<QJsonObject> rules;
    explicit FakeTopology(int n) {
        for (int i = 0; i < n; ++i)
            rules << ruleJson(i, i % 3 == 0 ? "AI" : "DIRECT", i % 3 == 0 ? "group" : "direct", i % 5);
    }
    QByteArray page(const QByteArray &request) const {
        const QByteArray line = request.left(request.indexOf(' ', 4));
        const QUrlQuery q(QUrl(QString::fromUtf8(line.mid(4))).query());
        const int offset = q.queryItemValue("offset").toInt(), limit = q.queryItemValue("limit").toInt();
        QJsonArray out;
        for (int i = offset; i < qMin(int(rules.size()), offset + limit); ++i) out << rules[i];
        const QJsonObject groups{
            {"AI", QJsonObject{{"name", "AI"}, {"type", "select"}, {"now", "US-01"}, {"size", 8}, {"rules", 3}}}};
        return QJsonDocument(QJsonObject{{"allRules", int(rules.size())},
                                         {"total", int(rules.size())},
                                         {"offset", offset},
                                         {"limit", limit},
                                         {"hitsKnown", true},
                                         {"connections", 37},
                                         {"kinds", QJsonObject{{"group", 1}, {"direct", 2}}},
                                         {"rules", out},
                                         {"groups", groups}})
            .toJson();
    }
};

QJsonObject pageOf(const QList<QJsonObject> &rules, int total) {
    QJsonArray arr;
    for (const auto &r : rules) arr << r;
    return {{"allRules", total},
            {"total", total},
            {"hitsKnown", true},
            {"connections", 2},
            {"rules", arr},
            {"groups",
             QJsonObject{{"AI", QJsonObject{{"name", "AI"}, {"type", "url-test"}, {"now", "JP-03"}, {"size", 4}}}}}};
}

QVariant role(const TopologyRuleRows *m, int row, const char *name) {
    const auto roles = m->roleNames();
    return m->data(m->index(row), roles.key(name));
}

}  // namespace

class TestRuleTopology : public QObject {
    Q_OBJECT
private slots:
    void rowsFromPage() {
        api::ApiClient api;
        RuleTopology topo(&api);
        topo.applyPage(pageOf({ruleJson(0, "AI", "group", 2), ruleJson(1, "DIRECT", "direct")}, 2),
                       RuleTopology::Apply::Reset);
        const auto *rows = topo.rows();
        QCOMPARE(rows->rowCount(), 2);
        QCOMPARE(role(rows, 0, "target").toString(), QStringLiteral("AI"));
        QCOMPARE(role(rows, 0, "groupType").toString(), QStringLiteral("url-test"));
        QCOMPARE(role(rows, 0, "groupNow").toString(), QStringLiteral("JP-03"));
        QCOMPARE(role(rows, 0, "hits").toInt(), 2);
        QCOMPARE(role(rows, 0, "rate").toDouble(), 200.0);
        QCOMPARE(role(rows, 1, "groupType").toString(), QString());
        QCOMPARE(topo.total(), 2);
        QVERIFY(!topo.hasMore());
        QCOMPARE(topo.groupInfo("AI").value("now").toString(), QStringLiteral("JP-03"));
        QVERIFY(topo.groupInfo("DIRECT").isEmpty());
    }

    void filterQuery() {
        api::ApiClient api;
        RuleTopology topo(&api);
        QCOMPARE(topo.pathFor(0, 200), QStringLiteral("/topology?offset=0&limit=200"));
        topo.setQuery(" 奈飞 ");
        topo.setTarget("🇺🇸 美国");
        topo.setKind("group");
        topo.setHitsOnly(true);
        topo.setEditedOnly(true);
        const QUrlQuery q(QUrl(topo.pathFor(200, 200)).query());
        QCOMPARE(q.queryItemValue("q", QUrl::FullyDecoded), QStringLiteral("奈飞"));
        QCOMPARE(q.queryItemValue("target", QUrl::FullyDecoded), QStringLiteral("🇺🇸 美国"));
        QCOMPARE(q.queryItemValue("kind"), QStringLiteral("group"));
        QCOMPARE(q.queryItemValue("hit"), QStringLiteral("1"));
        QCOMPARE(q.queryItemValue("edited"), QStringLiteral("1"));
        QCOMPARE(q.queryItemValue("offset"), QStringLiteral("200"));
        QSignalSpy filters(&topo, &RuleTopology::filterChanged);
        topo.clearFilters();
        QCOMPARE(filters.count(), 1);
        QCOMPARE(topo.pathFor(0, 200), QStringLiteral("/topology?offset=0&limit=200"));
    }

    void pagingAndLive() {
        api::ApiClient api;
        RuleTopology topo(&api);
        auto *rows = topo.rows();
        topo.applyPage(pageOf({ruleJson(0, "AI", "group"), ruleJson(1, "DIRECT", "direct")}, 4),
                       RuleTopology::Apply::Reset);
        QVERIFY(topo.hasMore());
        QSignalSpy reset(rows, &QAbstractItemModel::modelReset);
        QSignalSpy inserted(rows, &QAbstractItemModel::rowsInserted);
        topo.applyPage(pageOf({ruleJson(2, "DIRECT", "direct"), ruleJson(3, "AI", "group")}, 4),
                       RuleTopology::Apply::Append);
        QCOMPARE(rows->rowCount(), 4);
        QCOMPARE(inserted.count(), 1);
        QVERIFY(!topo.hasMore());
        // live: same rules, new hits and a new target -> only those rows repaint
        QSignalSpy changed(rows, &QAbstractItemModel::dataChanged);
        topo.applyPage(pageOf({ruleJson(0, "AI", "group", 4), ruleJson(1, "DIRECT", "direct"),
                               ruleJson(2, "REJECT", "reject"), ruleJson(3, "AI", "group")},
                              4),
                       RuleTopology::Apply::Live);
        QCOMPARE(reset.count(), 0);
        QCOMPARE(role(rows, 0, "hits").toInt(), 4);
        QCOMPARE(role(rows, 2, "targetKind").toString(), QStringLiteral("reject"));
        QCOMPARE(changed.count(), 2);
        QCOMPARE(rows->rowOfIndex(3), 3);
        QCOMPARE(rows->rowOfIndex(9), -1);
    }

    void liveListMovedReloads() {
        FakeDaemon daemon(this);
        FakeTopology fake(3);
        daemon.answer = [&](const QByteArray &req) { return FakeDaemon::Answer{200, fake.page(req), "7"}; };
        api::ApiClient api;
        api.setBaseUrl(daemon.url());
        api.setToken("tkn");
        RuleTopology topo(&api);
        topo.applyPage(pageOf({ruleJson(5, "AI", "group")}, 1), RuleTopology::Apply::Reset);
        // the daemon's list starts at rule 0: not the rows on screen -> a fresh first page
        topo.applyPage(
            QJsonDocument::fromJson(fake.page("GET /api/v1/client/topology?offset=0&limit=200 HTTP")).object(),
            RuleTopology::Apply::Live);
        QTRY_COMPARE_WITH_TIMEOUT(topo.rows()->rowCount(), 3, 5000);
        QCOMPARE(topo.rows()->at(0).index, 0);
    }

    void retargetRoundTrip() {
        FakeDaemon daemon(this);
        FakeTopology fake(450);
        daemon.answer = [&](const QByteArray &req) -> FakeDaemon::Answer {
            if (req.startsWith("GET /api/v1/client/topology")) return {200, fake.page(req), "7"};
            if (req.startsWith("PUT /api/v1/client/topology/rules/target")) {
                const QJsonObject b = FakeDaemon::body(req);
                if (b.value("target").toString() == "NOPE")
                    return {400, R"({"error":{"code":"invalid_request","message":"目标不存在: NOPE"}})", "7"};
                for (auto &r : fake.rules) {
                    if (r.value("text").toString() != b.value("rule").toString()) continue;
                    const QString key = r.value("text").toString().section(',', 0, 1);
                    r["target"] = b.value("target").toString();
                    r["targetKind"] = "node";
                    r["edited"] = true;
                    r["text"] = key + "," + b.value("target").toString();
                    return {
                        200,
                        QJsonDocument(QJsonObject{{"rule", r["text"]}, {"key", key}, {"target", r["target"]}}).toJson(),
                        "8"};
                }
                return {404, R"({"error":{"code":"not_found","message":"没有这条规则"}})", "7"};
            }
            return {404, "{}", "7"};
        };
        api::ApiClient api;
        api.setBaseUrl(daemon.url());
        api.setToken("tkn");
        api.setRevision(7);
        RuleTopology topo(&api);
        topo.setActive(true);
        QTRY_COMPARE_WITH_TIMEOUT(topo.rows()->rowCount(), 200, 5000);
        QCOMPARE(topo.total(), 450);
        topo.loadMore();
        QTRY_COMPARE_WITH_TIMEOUT(topo.rows()->rowCount(), 400, 5000);
        QVERIFY(daemon.last("GET /api/v1/client/topology").contains("offset=200&limit=200"));

        QSignalSpy done(&topo, &RuleTopology::retargeted);
        topo.retarget(3, "🇯🇵 日本 03", "node");
        QVERIFY(topo.rows()->data(topo.rows()->index(3), TopologyRuleRows::BusyRole).toBool());
        QTRY_COMPARE_WITH_TIMEOUT(done.count(), 1, 5000);
        QVERIFY(done.at(0).at(0).toBool());
        const QByteArray put = daemon.last("PUT /api/v1/client/topology/rules/target");
        QCOMPARE(FakeDaemon::body(put).value("rule").toString(), QStringLiteral("DOMAIN-SUFFIX,site3.com,AI"));
        QCOMPARE(FakeDaemon::header(put, "If-Match"), QByteArray("7"));
        const TopologyRule moved = topo.rows()->at(3);
        QCOMPARE(moved.target, QStringLiteral("🇯🇵 日本 03"));
        QCOMPARE(moved.text, QStringLiteral("DOMAIN-SUFFIX,site3.com,🇯🇵 日本 03"));
        QVERIFY(moved.edited);
        QVERIFY(!topo.rows()->data(topo.rows()->index(3), TopologyRuleRows::BusyRole).toBool());
        // the live refetch after the write covers all loaded rows (400) and keeps them in place
        QTRY_VERIFY_WITH_TIMEOUT(daemon.last("GET /api/v1/client/topology").contains("offset=0&limit=400"), 5000);
        QCOMPARE(topo.rows()->rowCount(), 400);

        topo.retarget(4, "NOPE", "node");
        QTRY_COMPARE_WITH_TIMEOUT(done.count(), 2, 5000);
        QVERIFY(!done.at(1).at(0).toBool());
        QCOMPARE(done.at(1).at(1).toString(), QStringLiteral("目标不存在: NOPE"));
        QCOMPARE(topo.rows()->at(4).target, QStringLiteral("DIRECT"));
        topo.setActive(false);
    }

    void pickerSections() {
        const QJsonArray items = QJsonDocument::fromJson(R"([
            {"name":"DIRECT","type":"Direct","origin":"builtin"},{"name":"REJECT","type":"Reject","origin":"builtin"},
            {"name":"AI","type":"select","origin":"group"},{"name":"我的美国","type":"url-test","origin":"group"},
            {"name":"剩余流量 12G","type":"vless","origin":"proxy","placeholder":true},
            {"name":"🇯🇵 日本 03","type":"trojan","origin":"proxy","delay":88,"alive":true,"region":"JP"}])")
                                     .array();
        const auto rows = TargetSearch::rowsFor(items, true, true, "", {"我的美国"}, {}, "AI");
        QStringList names, sections;
        for (const auto &r : rows) names << r.value("name").toString(), sections << r.value("section").toString();
        QCOMPARE(names, (QStringList{"DIRECT", "REJECT", "我的美国", "AI", "🇯🇵 日本 03"}));
        QCOMPARE(sections, (QStringList{"内置", "内置", "我的节点组", "代理组", "节点"}));
        QVERIFY(rows[3].value("current").toBool());
        QCOMPARE(rows[4].value("delay").toInt(), 88);
        // a query hides builtins that do not match; member mode lists members as they are
        const auto found = TargetSearch::rowsFor(QJsonArray{items.last()}, true, true, "日本", {"我的美国"}, {}, "");
        QCOMPARE(found.size(), 1);  // the server already filtered its page
        const auto members = TargetSearch::rowsFor(items, false, true, "", {}, {"AI"}, "🇯🇵 日本 03");
        QCOMPARE(members.size(), 4);
        QCOMPARE(members.last().value("section").toString(), QStringLiteral("成员"));
        QVERIFY(members.last().value("current").toBool());

        const QUrlQuery q(QUrl(TargetSearch::pathFor("", "日本", 100)).query());
        QVERIFY(TargetSearch::pathFor("", "", 0).startsWith("/groups/GLOBAL/members?"));
        QCOMPARE(q.queryItemValue("q", QUrl::FullyDecoded), QStringLiteral("日本"));
        QCOMPARE(q.queryItemValue("limit"), QStringLiteral("100"));
    }

    void pickerPagesFromDaemon() {
        FakeDaemon daemon(this);
        daemon.answer = [](const QByteArray &req) -> FakeDaemon::Answer {
            const QUrlQuery q(QUrl(QString::fromUtf8(req.left(req.indexOf(' ', 4)).mid(4))).query());
            const int offset = q.queryItemValue("offset").toInt();
            QJsonArray items;
            for (int i = offset; i < qMin(250, offset + 100); ++i)
                items << QJsonObject{
                    {"name", QStringLiteral("node-%1").arg(i)}, {"type", "vless"}, {"origin", "proxy"}};
            return {200,
                    QJsonDocument(QJsonObject{{"items", items}, {"total", 250}, {"offset", offset}, {"limit", 100}})
                        .toJson()};
        };
        api::ApiClient api;
        api.setBaseUrl(daemon.url());
        api.setToken("tkn");
        TargetSearch s(&api);
        s.setGroup("hx-probe");
        s.reload();
        QTRY_COMPARE_WITH_TIMEOUT(s.results()->rowCount(), 100, 5000);
        QVERIFY(s.hasMore());
        QVERIFY(daemon.last("GET").startsWith("GET /api/v1/client/groups/hx-probe/members?"));
        QSignalSpy reset(s.results(), &QAbstractItemModel::modelReset);
        s.loadMore();
        QTRY_COMPARE_WITH_TIMEOUT(s.results()->rowCount(), 200, 5000);
        s.loadMore();
        QTRY_COMPARE_WITH_TIMEOUT(s.results()->rowCount(), 250, 5000);
        QVERIFY(!s.hasMore());
        QCOMPARE(reset.count(), 0);  // pages append: the list keeps its scroll
        s.setCurrent("node-120");
        QVERIFY(s.results()->at(120).value("current").toBool());
    }

    void nodeGroupForm() {
        api::ApiClient api;
        NodeGroups g(&api);
        QVariantMap f = g.formOf("新组");
        QCOMPARE(f.value("type").toString(), QStringLiteral("url-test"));
        QCOMPARE(g.formError(f), QStringLiteral("给组起个名字"));
        f["name"] = "DIRECT";
        QVERIFY(g.formError(f).contains("内置"));
        f["name"] = "a,b";
        QVERIFY(g.formError(f).contains("逗号"));
        f["name"] = "我的美国";
        QCOMPARE(g.formError(f), QStringLiteral("至少选一个节点"));
        f["proxies"] = QStringList{"US-01", "我的美国"};
        QCOMPARE(g.formError(f), QStringLiteral("组不能包含自己"));
        f["proxies"] = QStringList{"US-01", "US-07"};
        QCOMPARE(g.formError(f), QString());
        QJsonObject body = NodeGroups::bodyOf(f);
        QCOMPARE(body.value("tolerance").toInt(), 50);
        QVERIFY(!body.contains("strategy"));
        f["type"] = "load-balance";
        body = NodeGroups::bodyOf(f);
        QCOMPARE(body.value("strategy").toString(), QStringLiteral("consistent-hashing"));
        QVERIFY(!body.contains("tolerance"));
        QCOMPARE(body.value("proxies").toArray().size(), 2);

        api::Reply r;
        r.status = 409;
        r.code = "group_referenced";
        r.body = R"({"error":{"code":"group_referenced","total":5,"references":[{"kind":"rule","name":"MATCH,我的美国"},
                   {"kind":"rule","name":"DOMAIN,a.com,我的美国"},{"kind":"group","name":"自动"},{"kind":"rule","name":"x"}]}})";
        QCOMPARE(
            NodeGroups::failureText(r),
            QStringLiteral("还有 5 处在用这个组: MATCH,我的美国, DOMAIN,a.com,我的美国, 自动 等, 先把它们改到别处"));
    }

    void nodeGroupSave() {
        FakeDaemon daemon(this);
        QJsonArray stored;
        daemon.answer = [&](const QByteArray &req) -> FakeDaemon::Answer {
            if (req.startsWith("PUT /api/v1/client/node-groups/")) {
                QJsonObject g = FakeDaemon::body(req);
                g["name"] = "我的美国";
                stored = {g};
                return {200, QJsonDocument(g).toJson(), "9"};
            }
            if (req.startsWith("GET /api/v1/client/node-groups")) return {200, QJsonDocument(stored).toJson(), "9"};
            return {404, "{}"};
        };
        api::ApiClient api;
        api.setBaseUrl(daemon.url());
        api.setToken("tkn");
        api.setRevision(8);
        NodeGroups g(&api);
        QSignalSpy saved(&g, &NodeGroups::saved);
        QVariantMap f = g.formOf("");
        f["name"] = "我的美国";
        f["type"] = "fallback";
        f["proxies"] = QStringList{"US-01", "US-07"};
        g.save(f);
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 1, 5000);
        QVERIFY(saved.at(0).at(0).toBool());
        const QByteArray put = daemon.last("PUT");
        QVERIFY(put.startsWith("PUT /api/v1/client/node-groups/%E6%88%91%E7%9A%84%E7%BE%8E%E5%9B%BD "));
        QCOMPARE(FakeDaemon::header(put, "If-Match"), QByteArray("8"));
        QCOMPARE(FakeDaemon::body(put).value("type").toString(), QStringLiteral("fallback"));
        QTRY_COMPARE_WITH_TIMEOUT(g.names(), QStringList{"我的美国"}, 5000);
        QCOMPARE(g.members()->userGroups(), QStringList{"我的美国"});
        QCOMPARE(g.formOf("我的美国").value("editing").toBool(), true);
    }

    // Against client/qt/mock: retarget the MATCH rule to DIRECT, see it edited, put it back.
    void mockDaemon() {
        const QByteArray base = qgetenv("HXPXY_MOCK_URL");
        QFile tf(QString::fromUtf8(qgetenv("HXPXY_MOCK_TOKEN_FILE")));
        if (base.isEmpty() || !tf.open(QIODevice::ReadOnly)) QSKIP("HXPXY_MOCK_URL / HXPXY_MOCK_TOKEN_FILE not set");
        api::ApiClient api;
        api.setBaseUrl(QString::fromUtf8(base));
        api.setToken(tf.readAll().trimmed());
        RuleTopology topo(&api);
        topo.setQuery("MATCH");
        topo.setActive(true);
        QTRY_VERIFY_WITH_TIMEOUT(topo.rows()->rowCount() >= 1, 5000);
        const TopologyRule match = topo.rows()->at(topo.rows()->rowCount() - 1);
        QVERIFY(match.fallback);
        QSignalSpy done(&topo, &RuleTopology::retargeted);
        topo.retarget(match.index, "DIRECT", "direct");
        QTRY_COMPARE_WITH_TIMEOUT(done.count(), 1, 5000);
        QVERIFY2(done.at(0).at(0).toBool(), qPrintable(done.at(0).at(1).toString()));
        QTRY_VERIFY_WITH_TIMEOUT(topo.rows()->at(topo.rows()->rowOfIndex(match.index)).edited, 8000);
        topo.retarget(match.index, "", "");
        QTRY_COMPARE_WITH_TIMEOUT(done.count(), 2, 5000);
        QTRY_COMPARE_WITH_TIMEOUT(topo.rows()->at(topo.rows()->rowOfIndex(match.index)).target, match.target, 8000);
        topo.setActive(false);
    }
};

QTEST_GUILESS_MAIN(TestRuleTopology)
#include "test_rule_topology.moc"

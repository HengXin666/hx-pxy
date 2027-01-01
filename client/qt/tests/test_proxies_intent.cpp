// 代理页先筛后测与路由总览 (#242, #243): route_summary.h and the node view a group test measures.
#include <QSignalSpy>
#include <QTest>

#include "models/group_model.h"
#include "models/node_model.h"
#include "models/route_summary.h"

namespace {

api::ProxyNode node(const QString &name, const QString &region = {}, int delay = 0, bool alive = true,
                    const QString &origin = QStringLiteral("proxy"), bool placeholder = false) {
    api::ProxyNode n;
    n.name = name;
    n.type = origin == QLatin1String("builtin") ? QStringLiteral("direct") : QStringLiteral("vless");
    n.delay = delay;
    n.alive = alive;
    n.origin = origin;
    n.region = region;
    n.placeholder = placeholder;
    return n;
}

api::Rule rule(const QString &type, const QString &payload, const QString &proxy, const QString &source) {
    return api::Rule{type, payload, proxy, source};
}

QList<api::Group> profileGroups() {
    api::Group main{"良心云", "select", "🇸🇬新加坡04"};
    main.all = {node("🇸🇬新加坡04", "SG", 80), node("🇯🇵日本01", "JP", 0, false), node("🇯🇵日本02", "JP", 120),
                node("剩余流量：356 GB", {}, 0, true, "proxy", true)};
    api::Group claude{"CLAUDE", "select", "良心云"};
    claude.all = {node("良心云", {}, 0, true, "group")};
    api::Group idle{"已污染", "select", "🇯🇵日本01"};
    idle.all = {node("🇯🇵日本01", "JP", 0, false)};
    api::Group global{"GLOBAL", "select", "DIRECT"};
    global.all = {node("DIRECT", {}, 0, true, "builtin"), node("良心云", {}, 0, true, "group"),
                  node("nm-residential", {}, 0, true, "egress"), node("🇸🇬新加坡04", "SG", 80)};
    return {main, claude, idle, global};
}

QList<api::Rule> profileRules() {
    return {rule("DomainSuffix", "wetype.weixin.qq.com", "DIRECT", "client"),
            rule("AND", "((IN-NAME,hx-in-shared-standard-mixed),(IN-USER,hx))", "nm-residential", "client"),
            rule("DomainKeyword", "claude", "CLAUDE", "global:merge"),
            rule("DomainSuffix", "anthropic.com", "CLAUDE", "enhancement:rules"),
            rule("DomainKeyword", "google", "良心云", "profile"),
            rule("Match", "", "良心云", "profile")};
}

}  // namespace

class TestProxiesIntent : public QObject {
    Q_OBJECT
private slots:
    void summaryNamesMatchChainAndLayers() {
        const auto s = routes::summarize(profileRules(), profileGroups(), "rule");
        QCOMPARE(s.entry, QString("良心云"));
        QCOMPARE(s.chain, QStringList({"良心云", "🇸🇬新加坡04"}));
        QCOMPARE(s.total, 6);
        QList<routes::Layer> want{{"inbound", "出口组入口", 1}, {"builtin", "内置", 1}, {"global", "全局增强", 1},
                                  {"enhancement", "订阅增强", 1}, {"profile", "订阅", 2}};
        QCOMPARE(s.layers, want);
        QCOMPARE(s.role.value("良心云"), QString("兜底: 没命中规则的流量都走这里 · 另有 1 条规则"));
        QCOMPARE(s.role.value("CLAUDE"), QString("被 2 条规则使用"));
        QCOMPARE(s.role.value("已污染"), QString("没有规则使用"));
        QCOMPARE(s.role.value("GLOBAL"), QString("只在全局模式生效"));
    }

    void summaryFollowsTheMode() {
        auto groups = profileGroups();
        groups[3].now = "良心云";
        const auto g = routes::summarize(profileRules(), groups, "global");
        QCOMPARE(g.chain, QStringList({"GLOBAL", "良心云", "🇸🇬新加坡04"}));
        QCOMPARE(g.role.value("GLOBAL"), QString("全局模式: 所有流量走这里"));
        QCOMPARE(g.role.value("良心云"), QString("全局模式经过这里"));
        QCOMPARE(g.role.value("CLAUDE"), QString("全局模式下规则不生效"));
        const auto d = routes::summarize(profileRules(), groups, "direct");
        QVERIFY(d.chain.isEmpty());
        QCOMPARE(d.role.value("良心云"), QString("直连模式: 选择不生效"));
    }

    void placeholdersNeverShowAndTestsMeasureTheView() {
        NodeModel m;
        const auto groups = profileGroups();
        m.setNodes(groups[0].all, groups[0].now);
        QCOMPARE(m.rowCount(), 3);  // the info entry is gone
        QCOMPARE(m.testable(), QStringList({"🇸🇬新加坡04", "🇯🇵日本01", "🇯🇵日本02"}));
        m.setView(NodeModel::Sort::Config, true);  // 只看可用
        QCOMPARE(m.testable(), QStringList({"🇸🇬新加坡04", "🇯🇵日本02"}));
        m.setRegion("JP");  // the selected node stays
        QCOMPARE(m.testable(), QStringList({"🇸🇬新加坡04", "🇯🇵日本02"}));
        m.setNodes(groups[0].all, "🇯🇵日本02");
        QCOMPARE(m.testable(), QStringList({"🇯🇵日本02"}));
        QCOMPARE(m.index(0).data(NodeModel::SourceRole).toString(), QString("日本"));
    }

    void groupModelTestsOnlyWhatItShowsAndCountsRegions() {
        GroupModel g;
        g.setHideUnreachable(true);
        g.replace(profileGroups());
        QCOMPARE(g.testableMembers("良心云"), QStringList({"🇸🇬新加坡04", "🇯🇵日本02"}));
        QSignalSpy regions(&g, &GroupModel::regionsChanged);
        g.setRegion("JP");
        QCOMPARE(g.testableMembers("良心云"), QStringList({"🇸🇬新加坡04", "🇯🇵日本02"}));
        const QVariantList facets = g.regions();
        QCOMPARE(facets.size(), 2);
        QCOMPARE(facets.at(0).toMap().value("code").toString(), QString("JP"));  // 日本01, 日本02
        QCOMPARE(facets.at(0).toMap().value("count").toInt(), 2);
        QCOMPARE(facets.at(0).toMap().value("flag").toString(), QString::fromUtf8("🇯🇵"));
        g.setRules(profileRules());
        g.setMode("rule");
        QCOMPARE(g.routeEntry(), QString("良心云"));
        int row = -1;
        for (int i = 0; i < g.rowCount(); ++i)
            if (g.index(i).data(GroupModel::NameRole).toString() == "CLAUDE") row = i;
        QVERIFY(row >= 0);
        QCOMPARE(g.index(row).data(GroupModel::RoleTextRole).toString(), QString("被 2 条规则使用"));
        QVERIFY(!g.index(row).data(GroupModel::OnChainRole).toBool());
    }
};

QTEST_GUILESS_MAIN(TestProxiesIntent)
#include "test_proxies_intent.moc"

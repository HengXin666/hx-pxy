// 拓扑 aggregation: connections fold into 入口 → 规则 → 代理组 → 出口 with summed link values; inbound naming by
// listener type / port, falling back to the process; Mihomo rule type names; idle connections drop out at the
// rate metric; the model rebuilds only while active and only replaces an unchanged graph never.
#include <QElapsedTimer>
#include <QSignalSpy>
#include <QTest>

#include "models/connection_model.h"
#include "models/topology_model.h"

namespace {

api::Connection conn(const QString &id, const QStringList &chains, const QString &rule, const QString &payload,
                     qint64 down, const QString &inboundType = {}, int port = 0) {
    api::Connection c;
    c.id = id;
    c.host = id + ".example";
    c.process = "firefox";
    c.rule = rule;
    c.rulePayload = payload;
    c.chains = chains;
    c.downSpeed = down;
    c.upSpeed = down / 10;
    c.download = down * 3;
    c.inboundType = inboundType;
    c.inbound = inboundType == "Tun" ? "DEFAULT-TUN" : port > 0 ? "DEFAULT-MIXED" : "";
    c.inboundPort = port;
    return c;
}

QVariantMap byId(const QVariantList &nodes, const QString &id) {
    for (const auto &n : nodes)
        if (n.toMap().value("id").toString() == id) return n.toMap();
    return {};
}

double linkValue(const QVariantList &links, const QString &s, const QString &t) {
    for (const auto &l : links) {
        const auto m = l.toMap();
        if (m.value("source").toString() == s && m.value("target").toString() == t) return m.value("value").toDouble();
    }
    return -1;
}

TopologyModel::Context ctx() {
    TopologyModel::Context c;
    c.ports.mixed = 7897;
    c.ports.shared = 7890;
    c.ports.systemProxy = true;
    c.groups.insert("Proxy", {"select", "hk01"});
    c.nodeTypes.insert("hk01", "trojan");
    return c;
}

}  // namespace

class TestTopology : public QObject {
    Q_OBJECT
private slots:
    void aggregatesColumns() {
        ConnectionModel m;
        api::ConnectionsSnapshot s;
        s.items = {conn("a", {"hk01", "Proxy"}, "RuleSet", "openai", 1000, "Tun"),
                   conn("b", {"hk01", "Proxy"}, "RuleSet", "openai", 500, "HTTP", 7897),
                   conn("c", {"DIRECT"}, "GeoIP", "CN", 2000, "Tun"),
                   conn("d", {"REJECT"}, "Match", "", 10, "Socks5", 7890)};
        m.apply(s);
        const auto g = TopologyModel::aggregate(m, ctx(), TopologyModel::Metric::Rate);

        QCOMPARE(g.connections, 4);
        // rate = down + up (down / 10)
        QCOMPARE(g.total, 1100.0 + 550.0 + 2200.0 + 11.0);
        QCOMPARE(byId(g.nodes, "in:tun").value("label").toString(), QStringLiteral("TUN"));
        QCOMPARE(byId(g.nodes, "in:mixed").value("label").toString(), QStringLiteral("系统代理"));
        QCOMPARE(byId(g.nodes, "in:shared").value("label").toString(), QStringLiteral("共享入口"));
        const auto rule = byId(g.nodes, "rule:RULE-SET openai");
        QCOMPARE(rule.value("label").toString(), QStringLiteral("openai"));
        QCOMPARE(rule.value("sublabel").toString(), QStringLiteral("RULE-SET"));
        QCOMPARE(byId(g.nodes, "rule:GEOIP CN").value("label").toString(), QStringLiteral("GEOIP CN"));
        QCOMPARE(byId(g.nodes, "rule:MATCH ").value("label").toString(), QStringLiteral("MATCH"));
        QCOMPARE(rule.value("column").toInt(), 1);
        QCOMPARE(byId(g.nodes, "rule:MATCH ").value("sublabel").toString(), QStringLiteral("兜底"));
        const auto group = byId(g.nodes, "grp:Proxy");
        QCOMPARE(group.value("column").toInt(), 2);
        QCOMPARE(group.value("sublabel").toString(), QStringLiteral("手动 · hk01"));
        QCOMPARE(byId(g.nodes, "out:hk01").value("sublabel").toString(), QStringLiteral("Trojan"));
        QCOMPARE(byId(g.nodes, "out:DIRECT").value("tone").toString(), QStringLiteral("success"));
        QCOMPARE(byId(g.nodes, "out:REJECT").value("tone").toString(), QStringLiteral("danger"));

        // links sum over connections; a chain without a group goes rule → exit
        QCOMPARE(linkValue(g.links, "rule:RULE-SET openai", "grp:Proxy"), 1650.0);
        QCOMPARE(linkValue(g.links, "grp:Proxy", "out:hk01"), 1650.0);
        QCOMPARE(linkValue(g.links, "in:tun", "rule:RULE-SET openai"), 1100.0);
        QCOMPARE(linkValue(g.links, "rule:GEOIP CN", "out:DIRECT"), 2200.0);
        QCOMPARE(linkValue(g.links, "rule:GEOIP CN", "grp:Proxy"), -1.0);

        // filters for the 连接 page
        QCOMPARE(g.filters.value("rule:RULE-SET openai"), QStringLiteral("openai"));
        QCOMPARE(g.filters.value("grp:Proxy"), QStringLiteral("Proxy"));
        QCOMPARE(g.filters.value("out:DIRECT"), QStringLiteral("DIRECT"));
        QCOMPARE(g.filters.value("in:tun"), QStringLiteral("DEFAULT-TUN"));
        QVERIFY(!g.filters.contains("rule:MATCH "));
    }

    void metrics() {
        ConnectionModel m;
        api::ConnectionsSnapshot s;
        s.items = {conn("a", {"DIRECT"}, "Match", "", 1000), conn("idle", {"DIRECT"}, "Match", "", 0)};
        s.items[1].download = 4096;
        m.apply(s);
        const auto rate = TopologyModel::aggregate(m, ctx(), TopologyModel::Metric::Rate);
        QCOMPARE(rate.connections, 1);  // idle at this rate: no ribbon
        const auto count = TopologyModel::aggregate(m, ctx(), TopologyModel::Metric::Count);
        QCOMPARE(count.connections, 2);
        QCOMPARE(linkValue(count.links, "rule:MATCH ", "out:DIRECT"), 2.0);
        const auto total = TopologyModel::aggregate(m, ctx(), TopologyModel::Metric::Total);
        QCOMPARE(total.total, 3000.0 + 4096.0);
    }

    void inboundFallbacks() {
        TopologyModel::Ports p;
        p.mixed = 7897;
        api::Connection c;
        c.process = "steam";
        QCOMPARE(TopologyModel::inboundOf(c, p).label, QStringLiteral("steam"));  // older daemon: the process
        c.inboundPort = 7897;
        c.inboundType = "HTTP";
        QCOMPARE(TopologyModel::inboundOf(c, p).label, QStringLiteral("混合端口"));  // system proxy off
        c.inboundPort = 9000;
        c.inbound = "hx-in-custom";
        const auto custom = TopologyModel::inboundOf(c, p);
        QCOMPARE(custom.label, QStringLiteral("hx-in-custom"));
        QCOMPARE(custom.sublabel, QStringLiteral(":9000"));
        api::Connection none;
        QCOMPARE(TopologyModel::inboundOf(none, p).key, QStringLiteral("unknown"));
    }

    void ruleTypes() {
        QCOMPARE(TopologyModel::ruleType("RuleSet"), QStringLiteral("RULE-SET"));
        QCOMPARE(TopologyModel::ruleType("GeoIP"), QStringLiteral("GEOIP"));
        QCOMPARE(TopologyModel::ruleType("DOMAIN-SUFFIX"), QStringLiteral("DOMAIN-SUFFIX"));
        QCOMPARE(TopologyModel::ruleType(""), QStringLiteral("MATCH"));
    }

    void rebuildsOnlyWhileActiveAndChanged() {
        ConnectionModel m;
        api::ConnectionsSnapshot s;
        s.items = {conn("a", {"DIRECT"}, "Match", "", 1000)};
        m.apply(s);
        TopologyModel t;
        QSignalSpy spy(&t, &TopologyModel::graphChanged);
        t.setSource(&m);
        QCOMPARE(spy.count(), 0);  // inactive: no work
        t.setActive(true);
        QCOMPARE(spy.count(), 1);  // first show builds at once
        QCOMPARE(t.connections(), 1);
        t.rebuild();
        QCOMPARE(spy.count(), 1);  // same graph: not replaced
        s.items[0].downSpeed = 5000;
        m.apply(s);
        t.rebuild();
        QCOMPARE(spy.count(), 2);
        t.setMetric("count");
        QCOMPARE(spy.count(), 3);
        QCOMPARE(t.total(), 1.0);
        t.setActive(false);
        s.items << conn("b", {"DIRECT"}, "Match", "", 1000);
        m.apply(s);
        QTest::qWait(1200);
        QCOMPARE(spy.count(), 3);  // hidden page: the timer is off
    }

    void scales() {
        // 2000 connections, the mock's shape: one aggregation stays well under a frame budget per second
        ConnectionModel m;
        api::ConnectionsSnapshot s;
        for (int i = 0; i < 2000; ++i)
            s.items << conn(QString::number(i), {QStringLiteral("n%1").arg(i % 30), QStringLiteral("G%1").arg(i % 6)},
                            "RuleSet", QStringLiteral("set%1").arg(i % 25), 100 + i, i % 2 ? "Tun" : "HTTP", i % 2 ? 0 : 7897);
        m.apply(s);
        QElapsedTimer timer;
        timer.start();
        for (int k = 0; k < 10; ++k) TopologyModel::aggregate(m, ctx(), TopologyModel::Metric::Rate);
        qInfo("aggregate 2000 connections: %.2f ms", timer.nsecsElapsed() / 1e6 / 10);
        QVERIFY(timer.elapsed() < 10 * 50);
    }
};

QTEST_MAIN(TestTopology)
#include "test_topology.moc"

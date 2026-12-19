// c4 pieces without a daemon: the node filter syntax (text, alternatives, regex, delay bounds and states, type,
// udp, negation), brand matching for hosts / rules / names and its cache (a live connection tick never re-runs
// the matcher), node flags, single-node test spinners, and the shared latency budget across group runs.
#include <QSignalSpy>
#include <QtTest>

#include "core/latency_run.h"
#include "models/brand_match.h"
#include "models/connection_model.h"
#include "models/group_model.h"
#include "models/node_filter.h"
#include "models/node_model.h"
#include "models/rule_group_model.h"

namespace {

api::ProxyNode node(const QString &name, const QString &type, int delay, bool alive = true, bool udp = true) {
    return api::ProxyNode{name, type, udp, delay, alive};
}

QStringList accepted(const QString &filter, const QList<api::ProxyNode> &nodes) {
    const NodeFilter f = NodeFilter::parse(filter);
    QStringList out;
    for (const auto &n : nodes)
        if (f.accepts(n)) out << n.name;
    return out;
}

// A tiny matcher standing in for HxBrands: whole-word keywords.
QString fakeResolver(const QString &name) {
    const QString s = ' ' + name.toLower() + ' ';
    for (const char *k : {"youtube", "netflix", "openai", "github", "claude", "telegram"})
        if (s.contains(' ' + QString::fromLatin1(k) + ' ') || s.contains(QString::fromLatin1(k))) return QString::fromLatin1(k);
    return {};
}

api::Connection conn(const QString &id, const QString &host, qint64 down) {
    api::Connection c;
    c.id = id;
    c.host = host;
    c.destination = "1.2.3.4:443";
    c.chains = {"🇭🇰香港01", "良心云"};
    c.rule = "DOMAIN-SUFFIX";
    c.rulePayload = host;
    c.download = down;
    c.start = QDateTime::currentDateTimeUtc();
    return c;
}

struct Pending {
    QList<QPair<QString, LatencyRun::Done>> calls;
    LatencyRun::Request request() {
        return [this](const QString &n, LatencyRun *, LatencyRun::Done done) { calls.append({n, done}); };
    }
    void answerFirst(int delay) { calls.takeFirst().second({delay, false}); }
};

}  // namespace

class TestC4 : public QObject {
    Q_OBJECT
private:
    const QList<api::ProxyNode> nodes{node("🇭🇰香港01", "trojan", 80),  node("🇭🇰香港02", "trojan", 250),
                                      node("🇯🇵日本01", "vmess", 0, false), node("🇺🇸美国01", "vless", 0, true),
                                      node("HK-IPLC 03", "vless", 420, true, false), node("DIRECT", "direct", 0)};

private slots:
    void init() { brand::setResolver(fakeResolver); }

    void filterText() {
        QCOMPARE(accepted("", nodes).size(), nodes.size());
        QCOMPARE(accepted("香港", nodes), (QStringList{"🇭🇰香港01", "🇭🇰香港02"}));
        QCOMPARE(accepted("香港|日本", nodes), (QStringList{"🇭🇰香港01", "🇭🇰香港02", "🇯🇵日本01"}));
        QCOMPARE(accepted("vless", nodes), (QStringList{"🇺🇸美国01", "HK-IPLC 03"}));  // protocol text too
        QCOMPARE(accepted("香港 02", nodes), (QStringList{"🇭🇰香港02"}));               // terms AND
        QCOMPARE(accepted("!香港 !direct", nodes), (QStringList{"🇯🇵日本01", "🇺🇸美国01", "HK-IPLC 03"}));
    }

    void filterRegex() {
        QCOMPARE(accepted("/^hk-iplc \\d+$/", nodes), (QStringList{"HK-IPLC 03"}));  // case-insensitive, spaces kept
        QCOMPARE(accepted("/0[12]$/ 香港", nodes), (QStringList{"🇭🇰香港01", "🇭🇰香港02"}));
        QCOMPARE(accepted("/([/", nodes).size(), nodes.size());  // bad regex: ignored, not "nothing"
    }

    void filterDelay() {
        QCOMPARE(accepted("delay<200", nodes), (QStringList{"🇭🇰香港01"}));
        QCOMPARE(accepted("delay>=250", nodes), (QStringList{"🇭🇰香港02", "HK-IPLC 03"}));
        QCOMPARE(accepted("delay < 300", nodes), accepted("delay<300", nodes));  // spaces around the operator
        QCOMPARE(accepted("延迟<300", nodes), (QStringList{"🇭🇰香港01", "🇭🇰香港02"}));
        QCOMPARE(accepted("delay=timeout", nodes), (QStringList{"🇯🇵日本01"}));
        QCOMPARE(accepted("delay=untested", nodes), (QStringList{"🇺🇸美国01"}));
        QCOMPARE(accepted("delay!=timeout 香港|日本", nodes), (QStringList{"🇭🇰香港01", "🇭🇰香港02"}));
        QCOMPARE(accepted("delay<", nodes).size(), nodes.size());  // still typing: no term yet
    }

    void filterTypeAndUdp() {
        QCOMPARE(accepted("type=vless", nodes), (QStringList{"🇺🇸美国01", "HK-IPLC 03"}));
        QCOMPARE(accepted("type:TROJAN", nodes), (QStringList{"🇭🇰香港01", "🇭🇰香港02"}));
        QCOMPARE(accepted("type=vless|vmess", nodes), (QStringList{"🇯🇵日本01", "🇺🇸美国01", "HK-IPLC 03"}));
        QCOMPARE(accepted("type!=trojan !direct", nodes), (QStringList{"🇯🇵日本01", "🇺🇸美国01", "HK-IPLC 03"}));
        QCOMPARE(accepted("!udp", nodes), (QStringList{"HK-IPLC 03", "DIRECT"}));
        QCOMPARE(accepted("udp delay<300", nodes), (QStringList{"🇭🇰香港01", "🇭🇰香港02"}));
    }

    void nodeModelUsesFilter() {
        NodeModel m;
        m.setNodes(nodes, "🇭🇰香港01");
        m.setFilter("delay<300");
        QCOMPARE(m.rowCount(), 2);
        QCOMPARE(m.data(m.index(0), NodeModel::FlagRole).toString(), QString("🇭🇰"));
        QCOMPARE(m.data(m.index(0), NodeModel::LabelRole).toString(), QString("香港01"));
        m.setFilter("");
        QCOMPARE(m.rowCount(), nodes.size());
        QCOMPARE(m.data(m.index(4), NodeModel::FlagRole).toString(), QString());
        QCOMPARE(m.data(m.index(4), NodeModel::LabelRole).toString(), QString("HK-IPLC 03"));
    }

    void hostKeys() {
        QCOMPARE(brand::hostKey("www.youtube.com"), QString("youtube"));
        QCOMPARE(brand::hostKey("api.openai.com:443"), QString("openai"));
        QCOMPARE(brand::hostKey("news.bbc.co.uk"), QString("bbc"));
        QCOMPARE(brand::hostKey("www.taobao.com.cn"), QString("taobao"));
        QCOMPARE(brand::hostKey("github.com."), QString("github"));
        QCOMPARE(brand::hostKey("1.2.3.4"), QString());
        QCOMPARE(brand::hostKey("[2001:db8::1]:443"), QString());
        QCOMPARE(brand::hostKey("localhost"), QString());
    }

    void brandMatching() {
        QCOMPARE(brand::forHost("www.youtube.com"), QString("youtube"));
        QCOMPARE(brand::forHost("objects.githubusercontent.com"), QString("github"));  // whole host as words
        QCOMPARE(brand::forHost("8.8.8.8"), QString());
        QCOMPARE(brand::forRule("DOMAIN-SUFFIX", "netflix.com"), QString("netflix"));
        QCOMPARE(brand::forRule("DomainSuffix", "netflix.com"), QString("netflix"));  // hx-pxyd spelling
        QCOMPARE(brand::forRule("RuleSet", "openai"), QString("openai"));
        QCOMPARE(brand::forRule("DOMAIN-WILDCARD", "*.github.com"), QString("github"));
        QCOMPARE(brand::forRule("IP-CIDR", "1.0.0.0/8"), QString());
        QCOMPARE(brand::forRule("MATCH", ""), QString());
        QCOMPARE(brand::forName("🎥 Netflix"), QString("netflix"));
        QCOMPARE(brand::forName("良心云"), QString());
    }

    void brandCacheAcrossTicks() {
        ConnectionModel m;
        api::ConnectionsSnapshot s;
        for (int i = 0; i < 200; ++i)
            s.items << conn(QString::number(i), i % 2 ? "www.youtube.com" : "chat.openai.com", i);
        m.apply(s);
        for (int r = 0; r < m.rowCount(); ++r) m.data(m.index(r), ConnectionModel::BrandRole);
        const int afterFirst = brand::resolverCalls();
        QVERIFY(afterFirst > 0 && afterFirst <= 4);  // per host, not per row
        QCOMPARE(m.data(m.index(1), ConnectionModel::BrandRole).toString(), QString("youtube"));
        for (int tick = 0; tick < 5; ++tick) {
            for (auto &c : s.items) c.download += 1000;
            m.apply(s);
            for (int r = 0; r < m.rowCount(); ++r) m.data(m.index(r), ConnectionModel::BrandRole);
        }
        QCOMPARE(brand::resolverCalls(), afterFirst);
    }

    void connectionDetail() {
        ConnectionModel m;
        api::ConnectionsSnapshot s;
        s.items << conn("a", "www.youtube.com", 10);
        QSignalSpy applied(&m, &ConnectionModel::applied);
        m.apply(s);
        QCOMPARE(applied.count(), 1);
        const QVariantMap d = m.get("a");
        QCOMPARE(d.value("brand").toString(), QString("youtube"));
        QCOMPARE(d.value("hops").toStringList(), (QStringList{"良心云", "🇭🇰香港01"}));  // outermost first
        QCOMPARE(d.value("cls").toString(), QString("proxy"));
        QVERIFY(d.value("start").toLongLong() > 0);
        QVERIFY(m.get("missing").isEmpty());
        m.removeId("a");
        QCOMPARE(applied.count(), 2);
        QVERIFY(m.get("a").isEmpty());
    }

    void ruleBrands() {
        RuleGroupModel m;
        QJsonObject rule{{"index", 3}, {"type", "DomainSuffix"}, {"payload", "netflix.com"}, {"proxy", "🎥 Netflix"}, {"source", "profile"}};
        QJsonObject g{{"key", "segment:3"}, {"label", "订阅 → 🎥 Netflix"}, {"proxy", "🎥 Netflix"}, {"first", 3}, {"last", 3},
                      {"count", 1}, {"total", 1}, {"rules", QJsonArray{rule}}};
        m.replace(QJsonObject{{"total", 1}, {"matched", 1}, {"groups", QJsonArray{g}}});
        m.expandAll(true);
        QCOMPARE(m.rowCount(), 2);
        QCOMPARE(m.data(m.index(0), RuleGroupModel::BrandRole).toString(), QString("netflix"));
        QCOMPARE(m.data(m.index(1), RuleGroupModel::BrandRole).toString(), QString("netflix"));
        QCOMPARE(m.data(m.index(1), RuleGroupModel::ProxyBrandRole).toString(), QString("netflix"));
    }

    void singleNodeSpinner() {
        GroupModel gm;
        api::Group a{"A", "select", "x", {}, false, false, {node("x", "vless", 10), node("y", "vless", 20)}};
        api::Group b{"B", "select", "y", {}, false, false, {node("y", "vless", 20)}};
        gm.replace({a, b});
        auto *na = qobject_cast<NodeModel *>(gm.data(gm.index(0), GroupModel::NodesRole).value<QObject *>());
        auto *nb = qobject_cast<NodeModel *>(gm.data(gm.index(1), GroupModel::NodesRole).value<QObject *>());
        QSignalSpy changed(na, &NodeModel::dataChanged);
        gm.setNodeTesting("y", true);
        QVERIFY(gm.nodeTesting("y"));
        QVERIFY(na->data(na->index(1), NodeModel::TestingRole).toBool());
        QVERIFY(nb->data(nb->index(0), NodeModel::TestingRole).toBool());  // every group holding it
        QVERIFY(!na->data(na->index(0), NodeModel::TestingRole).toBool());
        QCOMPARE(changed.count(), 1);
        // a group run's pending set and the single test overlap: clearing one keeps the spinner
        gm.setProgress("A", "0/1", {"y"});
        gm.setNodeTesting("y", false);
        QVERIFY(na->data(na->index(1), NodeModel::TestingRole).toBool());
        gm.setProgress("A", {}, {});
        QVERIFY(!na->data(na->index(1), NodeModel::TestingRole).toBool());
    }

    void budgetCapsAcrossRuns() {
        LatencyBudget budget(3);
        Pending p1, p2;
        LatencyRun r1("g1", {"a", "b", "c", "d"}, 8, p1.request());
        LatencyRun r2("g2", {"e", "f", "g"}, 8, p2.request());
        r1.setBudget(&budget);
        r2.setBudget(&budget);
        r1.start();
        r2.start();
        QCOMPARE(p1.calls.size() + p2.calls.size(), 3);  // the shared cap, not 8 + 8
        QCOMPARE(p2.calls.size(), 0);
        p1.answerFirst(50);  // a slot frees: someone starts the next request
        QCOMPARE(p1.calls.size() + p2.calls.size(), 3);
        QCOMPARE(budget.used(), 3);
        r1.cancel();  // its slots come back, r2 takes them
        QCOMPARE(p2.calls.size(), 3);
        QCOMPARE(budget.used(), 3);
        while (!p2.calls.isEmpty()) p2.answerFirst(10);
        QVERIFY(!r2.running());
        QCOMPARE(budget.used(), 0);
    }

    void flags() {
        QCOMPARE(brand::flagOf("  🇸🇬 新加坡 01"), QString("🇸🇬"));
        QCOMPARE(brand::withoutFlag("🇸🇬 新加坡 01"), QString("新加坡 01"));
        QCOMPARE(brand::flagOf("🌏 亚太"), QString());  // a globe is not a flag
        QCOMPARE(brand::flagOf("香港"), QString());
    }

    // 代理页: only the group in use (the first manual group) starts open; a choice sticks across replaces
    void onlyGroupInUseStartsExpanded() {
        GroupModel gm;
        api::Group auto_{"自动", "url-test", "x", {}, false, false, {node("x", "vless", 10)}};
        api::Group a{"A", "select", "x", {}, false, false, {node("x", "vless", 10)}};
        api::Group b{"B", "select", "x", {}, false, false, {node("x", "vless", 10)}};
        gm.replace({auto_, a, b});
        const auto open = [&gm](int row) { return gm.data(gm.index(row), GroupModel::ExpandedRole).toBool(); };
        QVERIFY(!open(0));
        QVERIFY(open(1));
        QVERIFY(!open(2));
        gm.setExpanded("A", false);
        gm.setExpanded("B", true);
        gm.replace({auto_, a, b});
        QVERIFY(!open(1));
        QVERIFY(open(2));
    }

    // sorted by latency, a streaming group test holds the order (no reset, no moves); the end settles it with moves
    void latencyOrderHeldWhileTesting() {
        NodeModel m;
        m.setView(NodeModel::Sort::Latency, false);
        m.setNodes({node("a", "vless", 300), node("b", "vless", 200), node("c", "vless", 100)}, "a");
        QCOMPARE(m.data(m.index(0), NodeModel::NameRole).toString(), QString("c"));
        m.setPending({"a", "b", "c"});
        QSignalSpy reset(&m, &NodeModel::modelReset);
        QSignalSpy moved(&m, &NodeModel::rowsMoved);
        m.setNodes({node("a", "vless", 50), node("b", "vless", 200), node("c", "vless", 100)}, "a");
        QCOMPARE(m.data(m.index(0), NodeModel::NameRole).toString(), QString("c"));
        QCOMPARE(moved.count(), 0);
        m.setPending({});
        QCOMPARE(m.data(m.index(0), NodeModel::NameRole).toString(), QString("a"));
        QVERIFY(moved.count() > 0);
        QCOMPARE(reset.count(), 0);
    }
};

QTEST_GUILESS_MAIN(TestC4)
#include "test_c4_brands_filter.moc"

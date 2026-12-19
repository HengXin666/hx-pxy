// Round 2 pieces without a daemon: node order and hiding timed-out nodes, the folded rule table (open groups kept,
// stale answers dropped, search opens hits), speed test events, and the KDE widget installer's upgrade → install.
#include <QJsonArray>
#include <QJsonDocument>
#include <QSignalSpy>
#include <QtTest>

#include "core/speed_test.h"
#include "desktop/plasmoid_installer.h"
#include "models/node_model.h"
#include "models/rule_group_model.h"

namespace {
api::ProxyNode node(const QString &name, int delay, bool alive) {
    api::ProxyNode n;
    n.name = name;
    n.type = QStringLiteral("vless");
    n.delay = delay;
    n.alive = alive;
    return n;
}
QStringList names(const NodeModel &m) {
    QStringList out;
    for (int i = 0; i < m.rowCount(); ++i) out << m.data(m.index(i), NodeModel::NameRole).toString();
    return out;
}
QJsonObject groupsDoc(const QString &by, const QString &query, int n) {
    QJsonArray groups;
    for (int g = 0; g < n; ++g) {
        QJsonArray rules;
        for (int r = 0; r < 3; ++r)
            rules.append(QJsonObject{{"index", g * 3 + r + 1}, {"type", "DomainSuffix"}, {"payload", QString("d%1.com").arg(r)},
                                     {"proxy", "DIRECT"}, {"source", "profile"}});
        groups.append(QJsonObject{{"key", QString("segment:%1").arg(g)}, {"label", "订阅 → DIRECT"}, {"source", "profile"},
                                  {"proxy", "DIRECT"}, {"first", g * 3 + 1}, {"last", g * 3 + 3}, {"count", 3},
                                  {"total", 3}, {"rules", rules}});
    }
    return {{"by", by}, {"query", query}, {"total", n * 3}, {"matched", n * 3}, {"groups", groups}};
}
}  // namespace

class TestRound2 : public QObject {
    Q_OBJECT
private slots:
    void nodeSortAndHide() {
        NodeModel m;
        m.setNodes({node("c", 300, true), node("a", 0, false), node("b", 100, true), node("d", 0, true)}, "a");
        QCOMPARE(names(m), QStringList({"c", "a", "b", "d"}));
        m.setView(NodeModel::Sort::Name, false);
        QCOMPARE(names(m), QStringList({"a", "b", "c", "d"}));
        // fastest first, then timeouts, then untested
        m.setView(NodeModel::Sort::Latency, false);
        QCOMPARE(names(m), QStringList({"b", "c", "a", "d"}));
        // "a" timed out but is selected, so it stays
        m.setView(NodeModel::Sort::Config, true);
        QCOMPARE(names(m), QStringList({"c", "a", "b", "d"}));
        m.setNodes({node("c", 0, false), node("a", 0, false), node("b", 100, true), node("d", 0, true)}, "b");
        QCOMPARE(names(m), QStringList({"b", "d"}));
        // a new measurement reorders a latency sort
        m.setView(NodeModel::Sort::Latency, false);
        m.applyDelays({{"c", 50}});
        QCOMPARE(names(m).first(), QString("c"));
    }

    void ruleGroupsFoldAndKeepOpen() {
        RuleGroupModel m;
        m.replace(groupsDoc("segment", "", 3));
        QCOMPARE(m.rowCount(), 3);  // all folded
        QCOMPARE(m.data(m.index(1), RuleGroupModel::RangeRole).toString(), QString("#4 – #6"));
        m.toggle("segment:1");
        QCOMPARE(m.rowCount(), 6);
        QCOMPARE(m.data(m.index(2), RuleGroupModel::KindRole).toString(), QString("rule"));
        QCOMPARE(m.data(m.index(2), RuleGroupModel::IndexRole).toInt(), 4);
        // a refetch keeps segment:1 open
        m.replace(groupsDoc("segment", "", 3));
        QCOMPARE(m.rowCount(), 6);
        m.toggle("segment:1");
        QCOMPARE(m.rowCount(), 3);
        // the query changed: an answer for the old one is dropped, the new one opens every hit
        QSignalSpy q(&m, &RuleGroupModel::queryChanged);
        m.setQuery(" d1 ");
        QCOMPARE(q.size(), 1);
        m.replace(groupsDoc("segment", "", 1));
        QCOMPARE(m.rowCount(), 3);
        m.replace(groupsDoc("segment", "d1", 2));
        QCOMPARE(m.rowCount(), 8);
        // leaving the search folds back up; another grouping starts folded
        m.setQuery("");
        m.replace(groupsDoc("segment", "", 2));
        QCOMPARE(m.rowCount(), 2);
        m.setBy("proxy");
        m.replace(groupsDoc("proxy", "", 2));
        QCOMPARE(m.rowCount(), 2);
        m.expandAll(true);
        QCOMPARE(m.rowCount(), 8);
    }

    void providers() {
        RuleProviderModel m;
        m.replace(QJsonArray{QJsonObject{{"name", "cn"}, {"ruleCount", 5}, {"updatedAt", ""}}});
        QCOMPARE(m.data(m.index(0), RuleProviderModel::UpdatedRole).toString(), QString("未下载"));
        m.setRefreshing("cn", true);
        QVERIFY(m.data(m.index(0), RuleProviderModel::RefreshingRole).toBool());
        m.update(QJsonObject{{"name", "cn"}, {"ruleCount", 9}, {"updatedAt", "bad"}});
        QCOMPARE(m.data(m.index(0), RuleProviderModel::RuleCountRole).toInt(), 9);
        QCOMPARE(m.data(m.index(0), RuleProviderModel::UpdatedRole).toString(), QString("bad"));
    }

    void speedTestEvents() {
        SpeedTest t(nullptr, nullptr);
        t.handleEvent("start", R"({"node":"日本03","maxBytes":1000,"maxSeconds":10})");
        QCOMPARE(t.node(), QString("日本03"));
        t.handleEvent("progress", R"({"bytes":500,"elapsedMs":1000,"bytesPerSec":400,"avgBytesPerSec":500})");
        QCOMPARE(t.rate(), 400.0);
        QCOMPARE(t.series().size(), 1);
        QVERIFY(qAbs(t.progress() - 0.5) < 1e-9);
        t.handleEvent("done", R"({"bytes":1000,"elapsedMs":2000,"ttfbMs":90,"avgBytesPerSec":500,"peakBytesPerSec":800,"reason":"size_cap"})");
        QCOMPARE(t.state(), QString("done"));
        QCOMPARE(t.ttfbMs(), 90);
        QCOMPARE(t.peak(), 800.0);
        QCOMPARE(t.progress(), 1.0);
    }

    void plasmoidUpgradeThenInstall() {
        QStringList calls;
        PlasmoidInstaller p(nullptr, "/pkg", "/usr/bin/kpackagetool6",
                            [&calls](const QString &, const QStringList &args, QObject *, std::function<void(int, QString)> done) {
                                calls << args.at(2);
                                done(args.at(2) == QLatin1String("--upgrade") ? 1 : 0, {});
                            });
        QVERIFY(p.available());
        p.install();
        QCOMPARE(calls, QStringList({"--upgrade", "--install"}));
        QVERIFY(!p.busy());
        QVERIFY(p.message().startsWith(QString("已安装")));
        PlasmoidInstaller none(nullptr, "/pkg", "", {});
        QVERIFY(!none.available());
        none.install();
        QVERIFY(none.message().contains("kpackagetool6"));
    }
};

QTEST_GUILESS_MAIN(TestRound2)
#include "test_round2.moc"

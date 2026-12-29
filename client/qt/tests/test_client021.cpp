// 0.2.1 pieces without a daemon: a streaming latency run (concurrency cap, results as they land, cancel, a fatal
// answer), the traffic split (parsing, per-class series and totals), connection classes and their filter,
// and groups the user hid (left out unless shown, counted, per-tile spinners).
#include <QJsonDocument>
#include <QSignalSpy>
#include <QtTest>

#include "core/latency_run.h"
#include "models/connection_filter.h"
#include "models/connection_model.h"
#include "models/group_model.h"
#include "models/node_model.h"
#include "models/traffic_history.h"

namespace {
// Holds every request until the test answers it.
struct Pending {
    QList<QPair<QString, LatencyRun::Done>> calls;
    LatencyRun::Request request() {
        return [this](const QString &node, LatencyRun *, LatencyRun::Done done) { calls.append({node, done}); };
    }
    void answer(const QString &node, int delay, bool fatal = false) {
        for (int i = 0; i < calls.size(); ++i)
            if (calls.at(i).first == node) {
                const auto done = calls.takeAt(i).second;
                done({delay, fatal});
                return;
            }
        QFAIL(qPrintable("no request for " + node));
    }
};
api::Group group(const QString &name, bool userHidden, bool hidden = false) {
    api::Group g;
    g.name = name;
    g.type = QStringLiteral("select");
    g.userHidden = userHidden;
    g.hidden = hidden;
    api::ProxyNode n;
    n.name = name + "-a";
    n.type = QStringLiteral("vless");
    g.all = {n};
    return g;
}
}  // namespace

class TestClient021 : public QObject {
    Q_OBJECT
private slots:
    void runRespectsCapAndStreams() {
        Pending p;
        LatencyRun run("g", {"a", "b", "c", "d", "e"}, 2, p.request());
        QSignalSpy results(&run, &LatencyRun::result);
        QSignalSpy finished(&run, &LatencyRun::finished);
        run.start();
        QCOMPARE(p.calls.size(), 2);
        QCOMPARE(run.pending(), QSet<QString>({"a", "b"}));
        p.answer("b", 80);  // out of order is fine: the tile of "b" updates first
        QCOMPARE(results.size(), 1);
        QCOMPARE(results.at(0).at(0).toString(), QString("b"));
        QCOMPARE(run.progressText(), QString("1/5"));
        QCOMPARE(p.calls.size(), 2);  // "c" took b's place
        QCOMPARE(run.pending(), QSet<QString>({"a", "c"}));
        p.answer("a", 0);
        p.answer("c", 120);
        p.answer("d", 60);
        QCOMPARE(finished.size(), 0);
        p.answer("e", 70);
        QCOMPARE(finished.size(), 1);
        QCOMPARE(finished.at(0).at(0).toBool(), false);
        QCOMPARE(run.results().value("d"), 60);
        QCOMPARE(run.results().value("a"), 0);
        QVERIFY(run.pending().isEmpty());
    }

    void cancelStopsAtOnceAndIgnoresLateAnswers() {
        Pending p;
        LatencyRun run("g", {"a", "b", "c"}, 1, p.request());
        QSignalSpy results(&run, &LatencyRun::result);
        QSignalSpy finished(&run, &LatencyRun::finished);
        run.start();
        run.cancel();
        QCOMPARE(finished.size(), 1);
        QCOMPARE(finished.at(0).at(0).toBool(), true);
        QVERIFY(run.pending().isEmpty());
        p.answer("a", 50);  // the request in flight comes back later
        QCOMPARE(results.size(), 0);
        QCOMPARE(p.calls.size(), 0);  // nothing new was started
    }

    void fatalAnswerEndsTheRun() {
        Pending p;
        LatencyRun run("g", {"a", "b", "c"}, 1, p.request());
        QSignalSpy finished(&run, &LatencyRun::finished);
        run.start();
        p.answer("a", 0, true);
        QCOMPARE(finished.size(), 1);
        QCOMPARE(finished.at(0).at(1).toBool(), true);
        QCOMPARE(p.calls.size(), 0);
    }

    void batchRunStreamsOneRequestAndEndsOnItsLastLine() {
        QStringList asked;
        int requests = 0;
        LatencyRun::Each each;
        LatencyRun::End end;
        const auto batch = [&](const QStringList &nodes, LatencyRun *, LatencyRun::Each e, LatencyRun::End en) {
            ++requests;
            asked = nodes;
            each = e;
            end = en;
        };
        LatencyRun run("g", {"a", "b", "c"}, batch);
        QSignalSpy results(&run, &LatencyRun::result);
        QSignalSpy finished(&run, &LatencyRun::finished);
        run.start();
        QCOMPARE(requests, 1);
        QCOMPARE(asked, QStringList({"a", "b", "c"}));
        QCOMPARE(run.pending(), QSet<QString>({"a", "b", "c"}));
        each("c", 90);
        each("c", 91);  // a repeated line counts once
        each("x", 10);  // and a node never asked for not at all
        QCOMPARE(results.size(), 1);
        QCOMPARE(run.progressText(), QString("1/3"));
        each("a", 0);
        each("b", 40);
        QCOMPARE(finished.size(), 0);  // the stream decides when it is over
        end(false);
        QCOMPARE(finished.size(), 1);
        QCOMPARE(finished.at(0).at(1).toBool(), false);
        QCOMPARE(run.results().value("b"), 40);
        end(true);  // a second end changes nothing
        QCOMPARE(finished.size(), 1);
    }

    void batchRunCutShortIsFatalAndCancelIgnoresLateLines() {
        LatencyRun::Each each;
        LatencyRun::End end;
        const auto batch = [&](const QStringList &, LatencyRun *, LatencyRun::Each e, LatencyRun::End en) {
            each = e;
            end = en;
        };
        LatencyRun cut("g", {"a", "b"}, batch);
        QSignalSpy cutDone(&cut, &LatencyRun::finished);
        cut.start();
        each("a", 30);
        end(true);
        QCOMPARE(cutDone.size(), 1);
        QCOMPARE(cutDone.at(0).at(1).toBool(), true);
        QVERIFY(cut.pending().isEmpty());

        LatencyRun canceled("g", {"a", "b"}, batch);
        QSignalSpy results(&canceled, &LatencyRun::result);
        QSignalSpy canceledDone(&canceled, &LatencyRun::finished);
        canceled.start();
        canceled.cancel();
        QCOMPARE(canceledDone.size(), 1);
        QCOMPARE(canceledDone.at(0).at(0).toBool(), true);
        each("a", 30);
        end(false);
        QCOMPARE(results.size(), 0);
        QCOMPARE(canceledDone.size(), 1);
    }

    void trafficSplit() {
        const auto t = api::Traffic::fromJson(QJsonDocument::fromJson(R"({"up":300,"down":6000,
            "direct":{"up":15,"down":150},"proxy":{"up":201,"down":4901},"reject":{"up":3,"down":0},
            "top":[{"node":"日本03","group":"节点选择","class":"proxy","up":201,"down":4001}]})").object());
        QVERIFY(t.hasSplit);
        QCOMPARE(t.proxy.sum(), qint64(5102));
        QCOMPARE(t.top.size(), 1);
        QCOMPARE(t.top.first().cls, QString("proxy"));
        TrafficHistory h;
        h.push(t);
        h.push(t);
        QCOMPARE(h.directRate(), qint64(165));
        QCOMPARE(h.directTotal(), qint64(330));
        QCOMPARE(h.rejectTotal(), qint64(6));
        QCOMPARE(h.proxySeries().size(), 2);
        QCOMPARE(h.top().first().toMap().value("node").toString(), QString("日本03"));
        // an older daemon: totals only, no split
        h.push(api::Traffic::fromJson(QJsonDocument::fromJson(R"({"up":1,"down":2})").object()));
        QVERIFY(!h.hasSplit());
        QCOMPARE(h.ups().size(), 3);
    }

    void connectionClasses() {
        QCOMPARE(ConnectionModel::chainClass({}), QString("direct"));
        QCOMPARE(ConnectionModel::chainClass({"DIRECT", "国内"}), QString("direct"));
        QCOMPARE(ConnectionModel::chainClass({"REJECT-DROP"}), QString("reject"));
        QCOMPARE(ConnectionModel::chainClass({"日本03", "节点选择"}), QString("proxy"));
        ConnectionModel m;
        api::ConnectionsSnapshot snap;
        for (const auto &chains : QList<QStringList>{{"DIRECT"}, {"日本03", "节点选择"}, {"REJECT", "广告"}, {"美国", "流媒体"}}) {
            api::Connection c;
            c.id = chains.join('/');
            c.chains = chains;
            snap.items << c;
        }
        m.apply(snap);
        ConnectionFilter f(&m);
        QCOMPARE(f.count(), 4);
        f.setClassFilter("proxy");
        QCOMPARE(f.count(), 2);
        f.setClassFilter("reject");
        QCOMPARE(f.count(), 1);
        QCOMPARE(f.data(f.index(0, 0), ConnectionModel::ClassRole).toString(), QString("reject"));
        f.setClassFilter("");
        QCOMPARE(f.count(), 4);
    }

    void hiddenGroups() {
        GroupModel m;
        m.replace({group("A", false), group("B", true), group("GLOBAL", false, true)});
        QCOMPARE(m.rowCount(), 1);
        QCOMPARE(m.hiddenCount(), 1);
        m.setShowHidden(true);
        QCOMPARE(m.rowCount(), 2);
        QVERIFY(m.data(m.index(1), GroupModel::UserHiddenRole).toBool());
        m.setShowHidden(false);
        m.replace({group("A", false), group("B", false), group("GLOBAL", false, true)});
        QCOMPARE(m.rowCount(), 2);
        QCOMPARE(m.hiddenCount(), 0);
    }

    void pendingSpinners() {
        GroupModel m;
        m.replace({group("A", false)});
        m.setProgress("A", "0/1", {"A-a"});
        auto *nodes = qobject_cast<NodeModel *>(m.data(m.index(0), GroupModel::NodesRole).value<QObject *>());
        QVERIFY(nodes);
        QVERIFY(nodes->data(nodes->index(0), NodeModel::TestingRole).toBool());
        QCOMPARE(m.data(m.index(0), GroupModel::ProgressRole).toString(), QString("0/1"));
        m.setProgress("A", {}, {});
        QVERIFY(!nodes->data(nodes->index(0), NodeModel::TestingRole).toBool());
    }
};

QTEST_GUILESS_MAIN(TestClient021)
#include "test_client021.moc"

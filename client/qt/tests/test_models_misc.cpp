// Group/node in-place updates, log ring buffer and batching, profile roles, traffic window, autostart entry.
#include <QAbstractItemModelTester>
#include <QSignalSpy>
#include <QTest>

#include "core/autostart.h"
#include "models/group_model.h"
#include "models/log_model.h"
#include "models/node_model.h"
#include "models/profile_model.h"
#include "models/traffic_history.h"

namespace {
api::Group group(const QString &name, const QString &now, QList<int> delays, bool hidden = false) {
    api::Group g;
    g.name = name;
    g.type = "select";
    g.now = now;
    g.hidden = hidden;
    for (int i = 0; i < delays.size(); ++i) g.all << api::ProxyNode{QStringLiteral("n%1").arg(i), "vless", true, delays[i], delays[i] > 0};
    return g;
}
}  // namespace

class TestModelsMisc : public QObject {
    Q_OBJECT
private slots:
    void groupsInPlace() {
        GroupModel m;
        QAbstractItemModelTester tester(&m, QAbstractItemModelTester::FailureReportingMode::QtTest);
        m.replace({group("A", "n0", {100, 200}), group("GLOBAL", "A", {1}, true)});
        QCOMPARE(m.rowCount(), 1);  // GLOBAL hidden outside global mode
        auto *nodes = qobject_cast<NodeModel *>(m.index(0).data(GroupModel::NodesRole).value<QObject *>());
        QVERIFY(nodes);
        QSignalSpy reset(&m, &QAbstractItemModel::modelReset);
        QSignalSpy nodeReset(nodes, &QAbstractItemModel::modelReset);
        QSignalSpy nodeChanged(nodes, &QAbstractItemModel::dataChanged);
        m.replace({group("A", "n1", {100, 200}), group("GLOBAL", "A", {1}, true)});  // selection moved
        QCOMPARE(reset.count(), 0);
        QCOMPARE(nodeReset.count(), 0);
        QCOMPARE(nodeChanged.count(), 2);  // old and new selected rows
        QCOMPARE(m.index(0).data(GroupModel::NowRole).toString(), QString("n1"));
        QVERIFY(nodes->index(1).data(NodeModel::SelectedRole).toBool());
        QCOMPARE(m.index(0).data(GroupModel::NowDelayTextRole).toString(), QString("200 ms"));

        m.applyDelays({{"n1", 0}});
        QCOMPARE(nodes->index(1).data(NodeModel::DelayTextRole).toString(), QString("超时"));
        QCOMPARE(m.all()[0].all[1].delay, 0);

        m.setFilter("n0");
        QCOMPARE(nodes->rowCount(), 1);
        m.setFilter("");
        m.setShowGlobal(true);
        QCOMPARE(m.rowCount(), 2);
        m.setExpanded("A", false);
        QVERIFY(!m.index(0).data(GroupModel::ExpandedRole).toBool());
        m.replace({group("B", "n0", {1})});  // different groups -> reset, expanded state kept by name
        QCOMPARE(m.rowCount(), 1);
        QCOMPARE(NodeModel::delayText(0, false), QString("-"));
    }

    void logRing() {
        LogModel m(5);
        QAbstractItemModelTester tester(&m, QAbstractItemModelTester::FailureReportingMode::QtTest);
        QSignalSpy inserted(&m, &QAbstractItemModel::rowsInserted);
        for (int i = 0; i < 3; ++i) m.push({QDateTime::currentDateTime(), "info", "dataplane", QString::number(i)});
        QCOMPARE(m.rowCount(), 0);  // batched
        QTRY_COMPARE(m.rowCount(), 3);
        QCOMPARE(inserted.count(), 1);  // one insert for the batch
        for (int i = 3; i < 9; ++i) m.push({QDateTime::currentDateTime(), "error", "control", QString::number(i)});
        m.flush();
        QCOMPARE(m.rowCount(), 5);
        QCOMPARE(m.index(0).data(LogModel::MessageRole).toString(), QString("4"));
        QCOMPARE(m.index(4).data(LogModel::MessageRole).toString(), QString("8"));
        m.setPaused(true);
        m.push({QDateTime::currentDateTime(), "debug", "x", "held"});
        m.flush();
        QCOMPARE(m.held(), 1);
        QCOMPARE(m.index(4).data(LogModel::MessageRole).toString(), QString("8"));
        m.setPaused(false);
        QCOMPARE(m.index(4).data(LogModel::MessageRole).toString(), QString("held"));

        LogFilter f(&m);
        f.setMinLevel(3);
        QCOMPARE(f.rowCount(), 4);
        f.setText("7");
        QCOMPARE(f.rowCount(), 1);
        m.clear();
        QCOMPARE(f.rowCount(), 0);
    }

    void profiles() {
        ProfileModel m;
        api::ProfileList l;
        l.active = "p_1";
        api::Profile p;
        p.id = "p_1";
        p.name = "良心云";
        p.type = "remote";
        p.autoUpdateMinutes = 1440;
        p.usage.present = true;
        p.usage.upload = 100;
        p.usage.download = 300;
        p.usage.total = 1000;
        l.items << p;
        m.replace(l);
        const auto i = m.index(0);
        QCOMPARE(i.data(ProfileModel::UsageFractionRole).toDouble(), 0.4);
        QCOMPARE(i.data(ProfileModel::IntervalTextRole).toString(), QString("每 24 小时更新"));
        QVERIFY(i.data(ProfileModel::ActiveRole).toBool());
        QCOMPARE(m.activeName(), QString("良心云"));
        m.setActive("p_2");
        QVERIFY(!i.data(ProfileModel::ActiveRole).toBool());
        const auto now = QDateTime::currentDateTimeUtc();
        QCOMPARE(ProfileModel::relative(now.addSecs(-7200), now), QString("2 小时前"));

        // a refetch with the same ids updates rows in place (cards keep their state), no reset
        QCOMPARE(i.data(ProfileModel::ExpireDaysRole).toInt(), ProfileModel::kNoExpiry);
        QSignalSpy reset(&m, &QAbstractItemModel::modelReset);
        QSignalSpy changed(&m, &QAbstractItemModel::dataChanged);
        l.items[0].usage.expire = now.addSecs(3 * 86400 + 60);
        m.replace(l);
        QCOMPARE(reset.count(), 0);
        QCOMPARE(changed.count(), 1);
        QCOMPARE(i.data(ProfileModel::ExpireDaysRole).toInt(), 3);
        m.setUpdating("p_1", true);
        QVERIFY(i.data(ProfileModel::UpdatingRole).toBool());
        m.setUpdating("p_1", false);
        QVERIFY(!i.data(ProfileModel::UpdatingRole).toBool());
        l.items << p;
        l.items[1].id = "p_2";
        m.replace(l);
        QCOMPARE(reset.count(), 1);
        QCOMPARE(m.rowCount(), 2);
    }

    void traffic() {
        TrafficHistory h;
        for (int i = 0; i < 130; ++i) h.push(i, i * 2);
        QCOMPARE(h.ups().size(), TrafficHistory::kSeconds);
        QCOMPARE(h.up(), qint64(129));
        QCOMPARE(h.peak(), qint64(258));
        QCOMPARE(h.ups().first(), qint64(10));
    }

    // #145: off screen the samples are kept but nothing re-evaluates; watched again, one update shows them
    void trafficUnwatchedHoldsUpdates() {
        TrafficHistory h;
        QSignalSpy updated(&h, &TrafficHistory::updated);
        h.setWatched(false);
        for (int i = 0; i < 5; ++i) h.push(i, i);
        QCOMPARE(updated.size(), 0);
        QCOMPARE(h.ups().size(), 5);
        h.setWatched(true);
        QCOMPARE(updated.size(), 1);
        QCOMPARE(h.up(), qint64(4));
        h.push(9, 9);
        QCOMPARE(updated.size(), 2);
    }

    void autostartEntry() {
        const QString e = autostart::desktopEntry("/usr/bin/hx-pxy-client");
        QVERIFY(e.contains("Exec=/usr/bin/hx-pxy-client --hidden"));
        QVERIFY(e.startsWith("[Desktop Entry]"));
        QVERIFY(autostart::desktopEntry("/opt/my apps/x").contains("Exec=\"/opt/my apps/x\" --hidden"));
    }
};

QTEST_GUILESS_MAIN(TestModelsMisc)
#include "test_models_misc.moc"

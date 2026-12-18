// Connections diffing: per-tick updates must be removes + one dataChanged + appends, never a reset;
// rows that did not change are not touched; the sort/filter proxy follows.
#include <QElapsedTimer>
#include <QAbstractItemModelTester>
#include <QSignalSpy>
#include <QTest>

#include "models/connection_filter.h"
#include "models/connection_model.h"

namespace {

api::Connection conn(const QString &id, qint64 down = 0, const QString &host = "h") {
    api::Connection c;
    c.id = id;
    c.host = host + id;
    c.process = "firefox";
    c.rule = "MATCH";
    c.chains = {"node", "group"};
    c.downSpeed = down;
    c.start = QDateTime::fromSecsSinceEpoch(1700000000 + id.mid(1).toInt());
    return c;
}

api::ConnectionsSnapshot snap(const QList<api::Connection> &items, qint64 up = 0, qint64 down = 0) {
    api::ConnectionsSnapshot s;
    s.items = items;
    s.uploadTotal = up;
    s.downloadTotal = down;
    return s;
}

QStringList ids(const ConnectionModel &m) {
    QStringList out;
    for (int i = 0; i < m.rowCount(); ++i) out << m.at(i).id;
    return out;
}

}  // namespace

class TestConnectionModel : public QObject {
    Q_OBJECT
private slots:
    void diff() {
        ConnectionModel m;
        QAbstractItemModelTester tester(&m, QAbstractItemModelTester::FailureReportingMode::QtTest);
        m.apply(snap({conn("c1"), conn("c2"), conn("c3"), conn("c4"), conn("c5")}, 1, 2));
        QCOMPARE(ids(m), (QStringList{"c1", "c2", "c3", "c4", "c5"}));
        QCOMPARE(m.uploadTotal(), qint64(1));

        QSignalSpy reset(&m, &QAbstractItemModel::modelReset);
        QSignalSpy removed(&m, &QAbstractItemModel::rowsRemoved);
        QSignalSpy inserted(&m, &QAbstractItemModel::rowsInserted);
        QSignalSpy changed(&m, &QAbstractItemModel::dataChanged);
        const QPersistentModelIndex keep = m.index(4);  // c5

        // c2, c3 gone (one range), c4 changes speed, c6 c7 new, c1 c5 untouched
        m.apply(snap({conn("c1"), conn("c4", 999), conn("c5"), conn("c6"), conn("c7")}));
        QCOMPARE(reset.count(), 0);
        QCOMPARE(removed.count(), 1);
        QCOMPARE(removed[0][1].toInt(), 1);
        QCOMPARE(removed[0][2].toInt(), 2);
        QCOMPARE(inserted.count(), 1);
        QCOMPARE(inserted[0][1].toInt(), 3);
        QCOMPARE(inserted[0][2].toInt(), 4);
        QCOMPARE(changed.count(), 1);
        QCOMPARE(changed[0][0].toModelIndex().row(), 1);  // only c4
        QCOMPARE(changed[0][1].toModelIndex().row(), 1);
        QCOMPARE(ids(m), (QStringList{"c1", "c4", "c5", "c6", "c7"}));
        QCOMPARE(keep.row(), 2);  // persistent index followed c5
        QCOMPARE(m.data(m.index(1), ConnectionModel::DownSpeedRole).toLongLong(), qint64(999));

        // identical snapshot: no signals at all
        changed.clear();
        removed.clear();
        inserted.clear();
        m.apply(snap({conn("c1"), conn("c4", 999), conn("c5"), conn("c6"), conn("c7")}));
        QCOMPARE(changed.count() + removed.count() + inserted.count(), 0);

        m.removeId("c5");
        QCOMPARE(ids(m), (QStringList{"c1", "c4", "c6", "c7"}));
        m.apply(snap({conn("c7"), conn("c1")}));  // removal of non-contiguous rows
        QCOMPARE(ids(m), (QStringList{"c1", "c7"}));
        m.apply(snap({}));
        QCOMPARE(m.rowCount(), 0);
    }

    void roles() {
        ConnectionModel m;
        auto c = conn("c1", 2048);
        c.rulePayload = "google.com";
        c.rule = "DOMAIN-SUFFIX";
        m.apply(snap({c}));
        const auto i = m.index(0);
        QCOMPARE(i.data(ConnectionModel::RuleRole).toString(), QString("DOMAIN-SUFFIX google.com"));
        QCOMPARE(i.data(ConnectionModel::ChainRole).toString(), QString("group › node"));
        QCOMPARE(i.data(ConnectionModel::DownSpeedTextRole).toString(), QString("2.00 KB/s"));
        QCOMPARE(i.data(ConnectionModel::UpSpeedTextRole).toString(), QString("-"));
    }

    void sortAndFilter() {
        ConnectionModel m;
        ConnectionFilter f(&m);
        QAbstractItemModelTester tester(&f, QAbstractItemModelTester::FailureReportingMode::QtTest);
        f.setSortKey("downSpeed");
        f.setDescending(true);
        m.apply(snap({conn("c1", 10), conn("c2", 30), conn("c3", 20)}));
        QCOMPARE(f.idAt(0), QString("c2"));
        QCOMPARE(f.idAt(2), QString("c1"));
        m.apply(snap({conn("c1", 50), conn("c2", 30), conn("c3", 20)}));  // dynamic re-sort on dataChanged
        QCOMPARE(f.idAt(0), QString("c1"));
        f.toggleSort("downSpeed");
        QCOMPARE(f.idAt(0), QString("c3"));
        f.setFilterText("hc2");
        QCOMPARE(f.rowCount(), 1);
        QCOMPARE(f.idAt(0), QString("c2"));
        f.setFilterText("FIREFOX");  // case-insensitive, matches process
        QCOMPARE(f.rowCount(), 3);
    }

    void twoThousandRowsTick() {
        // 2000 rows, 3 % churn and a third changing speed each tick, as the mock does; must stay cheap.
        ConnectionModel m;
        ConnectionFilter f(&m);
        f.setSortKey("downSpeed");
        QList<api::Connection> rows;
        for (int i = 0; i < 2000; ++i) rows << conn(QStringLiteral("c%1").arg(i), i);
        m.apply(snap(rows));
        int next = 2000;
        QSignalSpy reset(&m, &QAbstractItemModel::modelReset);
        QElapsedTimer t;
        t.start();
        for (int tick = 0; tick < 20; ++tick) {
            QList<api::Connection> nextRows;
            for (int i = 0; i < rows.size(); ++i) {
                if ((i + tick) % 33 == 0) continue;
                auto c = rows[i];
                if ((i + tick) % 3 == 0) c.downSpeed = (c.downSpeed * 7 + tick) % 100000;
                nextRows << c;
            }
            while (nextRows.size() < 2000) nextRows << conn(QStringLiteral("c%1").arg(next++), next);
            rows = nextRows;
            m.apply(snap(rows));
        }
        const qint64 ms = t.elapsed();
        qInfo("20 ticks of 2000 rows (with sorted proxy): %lld ms", ms);
        QCOMPARE(reset.count(), 0);
        QCOMPARE(m.rowCount(), 2000);
        QCOMPARE(f.rowCount(), 2000);
        QVERIFY2(ms < 4000, "diffing 2000 rows took too long");
    }
};

QTEST_GUILESS_MAIN(TestConnectionModel)
#include "test_connection_model.moc"

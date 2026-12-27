// 代理页的大组 (#102, #136): 用机主实测的组规模 (GLOBAL 6235, hx-probe 6217, proxyscrape-pool 2199, nm-datacenter 1537,
// shadowmere 81, 良心云 51 全死) 合成一份 `groups` 事件, 量解析, 首次建模, 原地更新的耗时, 以及默认展开的组有多少行;
// 代理页每个展开组的每一行都是一个 NodeTile, 所以 "默认展开行数" 就是打开页面时要建的瓦片数。耗时只打印不断言 (机器相关)。
#include <QElapsedTimer>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSet>
#include <QSignalSpy>
#include <QTest>

#include "api/types.h"
#include "models/group_model.h"
#include "models/node_model.h"

namespace {
struct Shape {
    const char *name, *type;
    int size;
    bool dead;
};
constexpr Shape kOwner[] = {{"GLOBAL", "select", 6235, false},        {"hx-probe", "select", 6217, false},
                            {"proxyscrape-pool", "load-balance", 2199, false}, {"nm-datacenter", "url-test", 1537, false},
                            {"shadowmere", "select", 81, false},       {"良心云", "select", 51, true},
                            {"良心云-服务端", "select", 41, true}};

QByteArray ownerGroupsJson() {
    QJsonArray groups;
    for (const Shape &s : kOwner) {
        QJsonArray all;
        for (int i = 0; i < s.size; ++i) {
            const bool alive = !s.dead && i % 3 != 0;
            all << QJsonObject{{"name", QStringLiteral("🇺🇸 %1-%2.example.com:%3").arg(s.name).arg(i).arg(1080 + i % 50)},
                               {"type", i % 2 ? "socks5" : "http"},
                               {"udp", i % 2 == 1},
                               {"delay", alive ? 80 + i % 400 : 0},
                               {"alive", alive}};
        }
        groups << QJsonObject{{"name", s.name},
                              {"type", s.type},
                              {"now", all.first().toObject().value("name")},
                              {"hidden", QString::fromLatin1(s.name) == QLatin1String("GLOBAL")},
                              {"all", all}};
    }
    return QJsonDocument(groups).toJson(QJsonDocument::Compact);
}

// rows of every group the page shows expanded on open (each one a NodeTile under the old Repeater grid)
int expandedRows(const GroupModel &m) {
    int rows = 0;
    for (int i = 0; i < m.rowCount(); ++i) {
        if (!m.index(i).data(GroupModel::ExpandedRole).toBool()) continue;
        rows += qobject_cast<NodeModel *>(m.index(i).data(GroupModel::NodesRole).value<QObject *>())->rowCount();
    }
    return rows;
}
}  // namespace

class TestBigGroups : public QObject {
    Q_OBJECT
private slots:
    void ownerSizedGroups() {
        const QByteArray json = ownerGroupsJson();
        QElapsedTimer t;
        t.start();
        const QList<api::Group> groups = api::groupsFromJson(QJsonDocument::fromJson(json).array());
        const qint64 parseUs = t.nsecsElapsed() / 1000;
        t.restart();
        GroupModel m;
        m.replace(groups);
        const qint64 firstUs = t.nsecsElapsed() / 1000;
        t.restart();
        QList<api::Group> moved = groups;
        moved[1].now = moved[1].all.at(5).name;  // a selection change: the common `groups` event
        m.replace(moved);
        const qint64 inPlaceUs = t.nsecsElapsed() / 1000;
        const int rows = expandedRows(m);
        // before #102 the first select group always opened, and its Repeater built a NodeTile per member
        int before = 0;
        for (int i = 0; i < m.rowCount() && before == 0; ++i)
            if (m.index(i).data(GroupModel::TypeRole).toString() == QLatin1String("select"))
                before = m.index(i).data(GroupModel::NodeCountRole).toInt();
        qInfo("big-groups: payload=%lld KB parse=%lld us first=%lld us inPlace=%lld us groups=%d "
              "tilesOnOpen before=%d after=%d",
              qint64(json.size() / 1024), parseUs, firstUs, inPlaceUs, m.rowCount(), before, rows);
        QCOMPARE(m.rowCount(), 6);  // GLOBAL hidden outside global mode
        // A large group never opens by itself: the page must not build thousands of tiles on open.
        QVERIFY2(rows <= GroupModel::kAutoExpandLimit, qPrintable(QString::number(rows)));
        // the header still tells how big and how healthy each group is
        QCOMPARE(m.index(0).data(GroupModel::NodeCountRole).toInt(), 6217);
        QCOMPARE(m.index(4).data(GroupModel::AliveCountRole).toInt(), 0);
        // 定位 finds the current member's row so the grid can scroll to it without building the rows before it
        auto *nodes = qobject_cast<NodeModel *>(m.index(0).data(GroupModel::NodesRole).value<QObject *>());
        QCOMPARE(nodes->rowOf(moved[1].now), 5);
        QCOMPARE(nodes->rowOf(QStringLiteral("nope")), -1);
        // the small group in use still opens by itself
        GroupModel small;
        small.replace({groups[4]});
        QVERIFY(small.index(0).data(GroupModel::ExpandedRole).toBool());
    }

    // #136: 10388 members (the owner's hx-node pool) in a select group and in GLOBAL, sorted by latency. hx-pxyd
    // sends a whole `groups` copy after every latency test and health checks move many delays at once, so the
    // model must take a copy where every delay changed, and a stream of single results, in linear time.
    void tenThousandMemberChurn() {
        constexpr int kSize = 10388;
        QJsonArray all;
        for (int i = 0; i < kSize; ++i)
            all << QJsonObject{{"name", QStringLiteral("hx-node-%1 198.51.100.%2:%3").arg(i).arg(i % 250).arg(1080 + i % 900)},
                               {"type", "socks5"}, {"udp", true}, {"delay", i % 3 ? 80 + i % 400 : 0}, {"alive", i % 3 != 0}};
        const QJsonArray groups{QJsonObject{{"name", "hx-node"}, {"type", "select"}, {"now", all.first().toObject().value("name")}, {"all", all}},
                                QJsonObject{{"name", "GLOBAL"}, {"type", "select"}, {"now", "DIRECT"}, {"hidden", true}, {"all", all}}};
        const QByteArray json = QJsonDocument(groups).toJson(QJsonDocument::Compact);
        QElapsedTimer t;
        t.start();
        const QList<api::Group> first = api::groupsFromJson(QJsonDocument::fromJson(json).array());
        const qint64 parseMs = t.elapsed();
        GroupModel m;
        m.setSortMode(QStringLiteral("latency"));
        m.setShowGlobal(true);
        m.replace(first);
        auto *nodes = qobject_cast<NodeModel *>(m.index(0).data(GroupModel::NodesRole).value<QObject *>());
        QCOMPARE(nodes->rowCount(), kSize);
        // a copy where every member's delay moved (a health check round): the whole order changes
        QList<api::Group> moved = first;
        for (auto &g : moved)
            for (int i = 0; i < g.all.size(); ++i) {
                g.all[i].delay = 40 + (i * 7919) % 900;
                g.all[i].alive = true;
            }
        QSignalSpy moves(nodes, &QAbstractItemModel::rowsMoved);
        QSignalSpy resets(nodes, &QAbstractItemModel::modelReset);
        t.restart();
        m.replace(moved);
        const qint64 churnMs = t.elapsed();
        // a view handles each row move on its own: a reorder of thousands is one reset, not thousands of moves
        QCOMPARE(moves.count(), 0);
        QCOMPARE(resets.count(), 1);
        // the fastest member is first after the reorder
        QCOMPARE(nodes->index(0).data(NodeModel::DelayRole).toInt(), 40);
        QCOMPARE(nodes->rowOf(nodes->index(5).data(NodeModel::NameRole).toString()), 5);
        // a streamed group test: 500 results with eight members pending, applied in batches of ten as Backend does
        t.restart();
        for (int k = 0; k < 500; k += 10) {
            QSet<QString> pending;
            QHash<QString, int> batch;
            for (int p = 0; p < 8; ++p) pending << moved[0].all.at((k + 10 + p) % kSize).name;
            for (int b = 0; b < 10; ++b) batch.insert(moved[0].all.at(k + b).name, 100 + k + b);
            m.setProgress(QStringLiteral("hx-node"), QStringLiteral("%1/%2").arg(k).arg(kSize), pending);
            m.applyDelays(batch);
        }
        const qint64 streamMs = t.elapsed();
        qInfo("big-groups churn: members=%d payload=%lld KB parse=%lld ms everyDelayMoved=%lld ms 500results=%lld ms",
              kSize, qint64(json.size() / 1024), parseMs, churnMs, streamMs);
        // linear, not quadratic: generous bounds that a per-row search over ten thousand rows would blow
        QVERIFY2(churnMs < 500, qPrintable(QString::number(churnMs)));
        QVERIFY2(streamMs < 1000, qPrintable(QString::number(streamMs)));
    }
};

QTEST_GUILESS_MAIN(TestBigGroups)
#include "test_big_groups.moc"

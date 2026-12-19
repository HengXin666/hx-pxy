// 节点 page pieces that need no daemon: node rows from GET /api/v1/nodes, in-place updates on refetch, and the
// SSH form turned into an inline Clash document with one `type: ssh` proxy.
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTest>

#include "core/server_nodes.h"
#include "models/server_node_model.h"

class TestServerNodes : public QObject {
    Q_OBJECT
    static QJsonArray items(int latency) {
        return QJsonDocument::fromJson(QStringLiteral(R"([{"id":"n1","display_name":"香港 01","protocol":"vless",
            "lifecycle_state":"healthy","last_latency_ms":%1,"sources":[{"subscription_name":"手动节点"},
            {"subscription_name":"手动节点"}]},{"id":"n2","display_name":"ssh","protocol":"ssh",
            "lifecycle_state":"candidate","sources":[]}])").arg(latency).toUtf8()).array();
    }
private slots:
    void rowsFromNodes() {
        ServerNodeModel m;
        m.replace(items(120));
        QCOMPARE(m.rowCount(), 2);
        QCOMPARE(m.healthy(), 1);
        const auto i0 = m.index(0);
        QCOMPARE(m.data(i0, ServerNodeModel::NameRole).toString(), QString("香港 01"));
        QCOMPARE(m.data(i0, ServerNodeModel::LatencyRole).toInt(), 120);
        QCOMPARE(m.data(i0, ServerNodeModel::SourcesRole).toString(), QString("手动节点"));
        QCOMPARE(m.data(i0, ServerNodeModel::StateTextRole).toString(), QString("可用"));
        QCOMPARE(m.data(m.index(1), ServerNodeModel::LatencyRole).toInt(), -1);
        QCOMPARE(m.data(m.index(1), ServerNodeModel::StateTextRole).toString(), QString("待检测"));
    }
    void refetchUpdatesInPlace() {
        ServerNodeModel m;
        m.replace(items(120));
        QSignalSpy reset(&m, &QAbstractItemModel::modelReset);
        QSignalSpy changed(&m, &QAbstractItemModel::dataChanged);
        m.replace(items(80));
        QCOMPARE(reset.count(), 0);
        QCOMPARE(changed.count(), 1);
        QCOMPARE(m.data(m.index(0), ServerNodeModel::LatencyRole).toInt(), 80);
    }
    void sshFormBecomesInlineProxy() {
        const QString text = ServerNodes::sshInline({{"host", " 1.2.3.4 "}, {"port", "2222"}, {"user", "root"},
                                                     {"password", "p@ss: \"x\""}});
        const QJsonObject p = QJsonDocument::fromJson(text.toUtf8()).object().value("proxies").toArray().at(0).toObject();
        QCOMPARE(p.value("type").toString(), QString("ssh"));
        QCOMPARE(p.value("server").toString(), QString("1.2.3.4"));
        QCOMPARE(p.value("port").toInt(), 2222);
        QCOMPARE(p.value("username").toString(), QString("root"));
        QCOMPARE(p.value("password").toString(), QString("p@ss: \"x\""));
        QCOMPARE(p.value("name").toString(), QString("root@1.2.3.4"));
        QVERIFY(!p.contains("private-key"));
        const QString keyed = ServerNodes::sshInline({{"host", "h"}, {"user", "u"}, {"privateKey", "KEY"}, {"name", "box"}});
        const QJsonObject k = QJsonDocument::fromJson(keyed.toUtf8()).object().value("proxies").toArray().at(0).toObject();
        QCOMPARE(k.value("port").toInt(), 22);
        QCOMPARE(k.value("private-key").toString(), QString("KEY"));
        QCOMPARE(k.value("name").toString(), QString("box"));
    }
    void sshFormRejectsIncomplete() {
        QVERIFY(ServerNodes::sshInline({{"host", "h"}}).isEmpty());
        QVERIFY(ServerNodes::sshInline({{"user", "u"}}).isEmpty());
        QVERIFY(ServerNodes::sshInline({{"host", "h"}, {"user", "u"}, {"port", "70000"}}).isEmpty());
        QVERIFY(ServerNodes::sshInline({{"host", "h"}, {"user", "u"}, {"port", "abc"}}).isEmpty());
    }
};

QTEST_GUILESS_MAIN(TestServerNodes)
#include "test_server_nodes.moc"

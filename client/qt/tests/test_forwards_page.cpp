// 端口映射 page without a daemon: GET /forwards items -> rows (status dot, ssh error line and retry time, IPv6
// addresses), the dialog's checks and POST / PUT bodies (the switch keeps every field), the forward error codes, the
// systemd scan and adoption summary (rollback), the model's in-place updates from replies and SSE events, and the
// revision rules against a local QTcpServer: writes carry If-Match, a 409 refetches and keeps the switch on the
// daemon's value, restart and the scan carry none. With HXPXY_MOCK_URL / HXPXY_MOCK_TOKEN_FILE set the last case runs
// the page against the mock daemon: stream, create, adopt with one rollback.
#include <QDateTime>
#include <QFile>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTcpServer>
#include <QTcpSocket>
#include <QTest>
#include <functional>

#include "api/api_client.h"
#include "core/client_forwards.h"
#include "models/forward_rows.h"

namespace {
QJsonObject obj(const char *json) { return QJsonDocument::fromJson(json).object(); }

const char *kList = R"json({"forwards":[
 {"id":"pf_1","name":"开发机","target":"loli@192.0.2.10","identity":"","localHost":"127.0.0.1","localPort":18787,
  "remoteHost":"127.0.0.1","remotePort":8787,"enabled":true,"note":"","adoptedUnit":"vm-fwd-18787.service",
  "localAddress":"127.0.0.1:18787","status":{"state":"running","healthy":true,"lastError":"","restarts":2}},
 {"id":"pf_2","name":"数据库","target":"hx@db.internal","identity":"~\/.ssh\/id_ed25519","localHost":"127.0.0.1","localPort":15432,
  "remoteHost":"10.0.0.5","remotePort":5432,"enabled":true,"note":"测试库","adoptedUnit":"",
  "localAddress":"127.0.0.1:15432","status":{"state":"failed","healthy":false,
  "lastError":"ssh: connect to host db.internal port 22: Connection refused","restarts":6,
  "nextRetryAt":"2026-12-22T15:20:29.123456789Z"}},
 {"id":"pf_3","name":"Grafana","target":"nas","identity":"","localHost":"::1","localPort":13000,
  "remoteHost":"::1","remotePort":3000,"enabled":false,"note":"","adoptedUnit":"",
  "status":{"state":"stopped","healthy":false,"lastError":"","restarts":0}}]})json";

const char *kScan = R"json({"actionable":2,"candidates":[
 {"unit":"vm-fwd.service","name":"vm-fwd","target":"loli@h","localHost":"127.0.0.1","localPort":18787,"remotePort":8787,"active":true,"unitEnabled":false,"supported":true},
 {"unit":"pg.service","name":"","target":"hx@pg","localHost":"127.0.0.1","localPort":25432,"remotePort":5432,"active":false,"unitEnabled":true,"supported":true},
 {"unit":"old.service","name":"old","target":"x","localHost":"127.0.0.1","localPort":1,"remotePort":1,"active":false,"unitEnabled":false,"supported":true},
 {"unit":"socks.service","name":"socks","target":"home","localHost":"127.0.0.1","localPort":1080,"remotePort":0,"active":true,"unitEnabled":true,"supported":false,"reason":"-D"}]})json";

QVariantMap rowOf(const KeyedRowModel *m, const QString &id) { return m->rowOf(id) < 0 ? QVariantMap() : m->at(m->rowOf(id)); }

// A local HTTP server answering each request with what `answer` returns for "METHOD /path\n\nbody".
struct FakeDaemon {
    struct Answer {
        int status = 200;
        QByteArray body;
        QByteArray revision;
    };
    QTcpServer server;
    QList<QByteArray> requests;
    std::function<Answer(const QByteArray &request)> answer;

    explicit FakeDaemon(QObject *ctx) {
        server.listen(QHostAddress::LocalHost);
        QObject::connect(&server, &QTcpServer::newConnection, ctx, [this] {
            QTcpSocket *s = server.nextPendingConnection();
            auto *buf = new QByteArray;
            QObject::connect(s, &QTcpSocket::readyRead, s, [this, s, buf] {
                *buf += s->readAll();
                const int end = buf->indexOf("\r\n\r\n");
                if (end < 0) return;
                int length = 0;
                for (const QByteArray &line : buf->left(end).split('\n')) {
                    if (line.toLower().startsWith("content-length:")) length = line.mid(15).trimmed().toInt();
                }
                if (buf->size() < end + 4 + length) return;
                requests << *buf;
                const Answer a = answer(*buf);
                QByteArray head = "HTTP/1.1 " + QByteArray::number(a.status) + " X\r\nContent-Type: application/json\r\n";
                if (!a.revision.isEmpty()) head += "X-HX-Revision: " + a.revision + "\r\n";
                s->write(head + "Content-Length: " + QByteArray::number(a.body.size()) + "\r\nConnection: close\r\n\r\n" + a.body);
                s->disconnectFromHost();
                buf->clear();
            });
            QObject::connect(s, &QTcpSocket::disconnected, s, [s, buf] {
                delete buf;
                s->deleteLater();
            });
        });
    }
    QString url() const { return QStringLiteral("http://127.0.0.1:%1").arg(server.serverPort()); }
    QByteArray find(const QByteArray &startsWith) const {
        for (const auto &r : requests) {
            if (r.startsWith(startsWith)) return r;
        }
        return {};
    }
};

QJsonObject bodyOf(const QByteArray &request) { return QJsonDocument::fromJson(request.mid(request.indexOf("\r\n\r\n") + 4)).object(); }
}  // namespace

class TestForwardsPage : public QObject {
    Q_OBJECT
private slots:
    void rows() {
        const QJsonArray items = obj(kList).value("forwards").toArray();
        const QVariantMap run = forwardrows::row(items.at(0).toObject());
        QCOMPARE(run.value("status").toString(), QString("running"));
        QCOMPARE(run.value("stateText").toString(), QString("运行中"));
        QCOMPARE(run.value("localAddress").toString(), QString("127.0.0.1:18787"));
        QCOMPARE(run.value("remoteAddress").toString(), QString("127.0.0.1:8787"));
        QCOMPARE(run.value("adoptedUnit").toString(), QString("vm-fwd-18787.service"));
        QCOMPARE(run.value("detailText").toString(), QString("本机端口可连接 · 已重启 2 次"));

        const QVariantMap failed = forwardrows::row(items.at(1).toObject());
        QCOMPARE(failed.value("stateText").toString(), QString("失败"));
        QCOMPARE(failed.value("lastError").toString(), QString("ssh: connect to host db.internal port 22: Connection refused"));
        const QString detail = failed.value("detailText").toString();
        QVERIFY2(detail.startsWith("ssh: connect to host db.internal port 22: Connection refused · "), qPrintable(detail));
        QVERIFY2(detail.endsWith(" 重试"), qPrintable(detail));  // nanosecond timestamps parse
        QCOMPARE(failed.value("remoteAddress").toString(), QString("10.0.0.5:5432"));

        const QVariantMap off = forwardrows::row(items.at(2).toObject());
        QCOMPARE(off.value("status").toString(), QString("stopped"));
        QCOMPARE(off.value("stateText").toString(), QString("已关闭"));
        QCOMPARE(off.value("localAddress").toString(), QString("[::1]:13000"));  // no localAddress in the item
        QCOMPARE(off.value("remoteAddress").toString(), QString("[::1]:3000"));

        // an item without status (older daemon, or before the first supervisor report)
        QCOMPARE(forwardrows::row(obj(R"({"id":"x","enabled":true,"localPort":1,"remotePort":2})")).value("status").toString(), QString("starting"));
        QCOMPARE(forwardrows::stateText("starting"), QString("连接中"));
        QCOMPARE(forwardrows::stateText("weird"), QString("未知"));
    }

    void formAndBodies() {
        QVariantMap form{{"target", " loli@192.0.2.10 "}, {"localPort", "18787"}, {"remotePort", "8787"}, {"name", ""}};
        QVERIFY(forwardrows::formError(form).isEmpty());
        const QJsonObject body = forwardrows::body(form);
        QCOMPARE(body.value("target").toString(), QString("loli@192.0.2.10"));
        QCOMPARE(body.value("localPort").toInt(), 18787);
        QCOMPARE(body.value("remotePort").toInt(), 8787);
        QCOMPARE(body.value("localHost").toString(), QString());  // the daemon's default 127.0.0.1
        QVERIFY(!body.contains("enabled"));  // create: on; update: unchanged

        QVERIFY(forwardrows::formError({{"target", ""}, {"localPort", "1"}, {"remotePort", "1"}}).startsWith("SSH 目标必填"));
        QVERIFY(!forwardrows::formError({{"target", "-oProxyCommand=x"}, {"localPort", "1"}, {"remotePort", "1"}}).isEmpty());
        QVERIFY(forwardrows::formError({{"target", "h"}, {"localPort", "70000"}, {"remotePort", "1"}}).startsWith("本机端口"));
        QVERIFY(forwardrows::formError({{"target", "h"}, {"localPort", "1"}, {"remotePort", ""}}).startsWith("远端端口"));
        QVERIFY(forwardrows::formError({{"target", "h"}, {"localPort", "1"}, {"remotePort", "2"}, {"identity", "id_rsa"}}).startsWith("私钥"));

        // the switch: PUT replaces every field, so it carries the row unchanged plus enabled
        const QVariantMap row = forwardrows::row(obj(kList).value("forwards").toArray().at(1).toObject());
        const QJsonObject toggle = forwardrows::toggleBody(row, false);
        QCOMPARE(toggle.value("enabled").toBool(), false);
        QCOMPARE(toggle.value("identity").toString(), QString("~/.ssh/id_ed25519"));
        QCOMPARE(toggle.value("remoteHost").toString(), QString("10.0.0.5"));
        QCOMPARE(toggle.value("note").toString(), QString("测试库"));
        QCOMPARE(toggle.value("localPort").toInt(), 15432);
        QCOMPARE(forwardrows::formOf(row).value("remotePort").toString(), QString("5432"));
    }

    void errorsAndAdoption() {
        QVERIFY(forwardrows::errorText("forward_port_taken", "x").contains("已被另一条端口映射占用"));
        QVERIFY(forwardrows::errorText("too_many_forwards", "x").contains("64"));
        QCOMPARE(forwardrows::errorText("invalid_request", "localHost must be a loopback address"),
                 QString("填写有误: localHost must be a loopback address"));
        QVERIFY(forwardrows::errorText("revision_conflict", {}).contains("另一个前端"));

        const forwardrows::Scan scan = forwardrows::scan(obj(kScan));
        QCOMPARE(scan.actionable, 2);
        QCOMPARE(scan.units, QStringList({"vm-fwd.service", "pg.service"}));  // not the idle one, not the unsupported one
        QCOMPARE(scan.unsupported, 1);
        QCOMPARE(scan.names.at(0), QString("vm-fwd (127.0.0.1:18787 → loli@h)"));
        QCOMPARE(scan.names.at(1), QString("pg.service (127.0.0.1:25432 → hx@pg)"));

        const auto ok = forwardrows::adoptSummary(QJsonDocument::fromJson(R"([{"unit":"a","ok":true,"forwardId":"pf_a"}])").array());
        QVERIFY(!ok.error);
        QCOMPARE(ok.adopted, 1);
        QVERIFY(ok.text.startsWith("已接管 1 个单元"));
        const auto mixed = forwardrows::adoptSummary(QJsonDocument::fromJson(
            R"([{"unit":"a","ok":true},{"unit":"pg.service","ok":false,"error":"did not reach running","rolledBack":true}])").array());
        QVERIFY(mixed.error);
        QCOMPARE(mixed.text, QString("已接管 1 个, 1 个失败: pg.service: did not reach running, 已交还单元"));
    }

    void modelUpdates() {
        api::ApiClient api;
        ClientForwards forwards(&api);
        QSignalSpy rows(&forwards, &ClientForwards::rowsChanged);
        forwards.applyList(obj(kList));
        auto *m = forwards.forwards();
        QCOMPARE(m->rowCount(), 3);
        QCOMPARE(forwards.runningCount(), 1);
        QCOMPARE(forwards.failedCount(), 1);
        QSignalSpy reset(m, &QAbstractItemModel::modelReset);
        QSignalSpy changed(m, &QAbstractItemModel::dataChanged);

        // the failed one comes back: one row changes in place, no reset
        QJsonObject view = obj(kList).value("forwards").toArray().at(1).toObject();
        view.insert("status", QJsonObject{{"state", "running"}, {"healthy", true}});
        forwards.applyView(view);
        QCOMPARE(reset.count(), 0);
        QCOMPARE(changed.count(), 1);
        QCOMPARE(rowOf(m, "pf_2").value("status").toString(), QString("running"));
        QCOMPARE(forwards.failedCount(), 0);

        // an SSE `forwards` event replaces the list; the stream's opening `state` only moves the revision forward
        api.setRevision(5);
        forwards.applyEvent("forwards", R"({"forwards":[{"id":"pf_9","enabled":false,"localPort":1,"remotePort":2}]})");
        QCOMPARE(m->rowCount(), 1);
        QCOMPARE(m->idAt(0), QString("pf_9"));
        forwards.applyEvent("state", R"({"revision":9})");
        QCOMPARE(api.revision(), quint64(9));
        forwards.applyEvent("state", R"({"revision":3})");
        QCOMPARE(api.revision(), quint64(9));

        forwards.applyScan(obj(kScan));
        QCOMPARE(forwards.adoptable(), 2);
        QCOMPARE(forwards.adoptUnsupported(), 1);
        QVERIFY(rows.count() >= 3);
    }

    // Writes carry If-Match; a 409 moves the revision, refetches and leaves the row on the daemon's value.
    void revisionRules() {
        FakeDaemon daemon(this);
        bool conflict = true;
        daemon.answer = [&](const QByteArray &req) -> FakeDaemon::Answer {
            if (req.startsWith("GET /api/v1/client/forwards ")) return {200, kList, "7"};
            if (req.startsWith("PUT /api/v1/client/forwards/pf_1 ")) {
                if (conflict) return {409, R"({"error":{"code":"revision_conflict","message":"stale"}})", "7"};
                QJsonObject v = obj(kList).value("forwards").toArray().at(0).toObject();
                v.insert("enabled", false);
                v.insert("status", QJsonObject{{"state", "stopped"}});
                return {200, QJsonDocument(v).toJson(), "8"};
            }
            if (req.startsWith("POST /api/v1/client/forwards/pf_1/restart ")) return {200, QJsonDocument(obj(kList).value("forwards").toArray().at(0).toObject()).toJson(), {}};
            if (req.startsWith("POST /api/v1/client/forwards/import-systemd ")) return {200, kScan, {}};
            return {404, R"({"error":{"code":"not_found","message":"?"}})", {}};
        };
        api::ApiClient api;
        api.setBaseUrl(daemon.url());
        api.setToken("tkn");
        api.setRevision(5);
        ClientForwards forwards(&api);
        forwards.applyList(obj(kList));
        QSignalSpy result(&forwards, &ClientForwards::result);

        forwards.setEnabled("pf_1", false);
        QVERIFY(rowOf(forwards.forwards(), "pf_1").value("busy").toBool());
        QTRY_COMPARE_WITH_TIMEOUT(result.count(), 1, 5000);
        QVERIFY(result.at(0).at(1).toBool());
        QVERIFY(result.at(0).at(0).toString().contains("另一个前端"));
        const QByteArray put = daemon.find("PUT /api/v1/client/forwards/pf_1 ");
        QVERIFY(put.toLower().contains("if-match: 5"));
        QCOMPARE(bodyOf(put).value("enabled").toBool(), false);
        QCOMPARE(bodyOf(put).value("target").toString(), QString("loli@192.0.2.10"));
        QCOMPARE(api.revision(), quint64(7));
        QVERIFY(rowOf(forwards.forwards(), "pf_1").value("enabled").toBool());  // still the daemon's value
        QVERIFY(!rowOf(forwards.forwards(), "pf_1").value("busy").toBool());
        QTRY_VERIFY_WITH_TIMEOUT(!daemon.find("GET /api/v1/client/forwards ").isEmpty(), 5000);  // refetched
        QTRY_COMPARE_WITH_TIMEOUT(forwards.adoptable(), 2, 5000);

        conflict = false;
        daemon.requests.clear();
        forwards.setEnabled("pf_1", false);
        QTRY_VERIFY_WITH_TIMEOUT(!rowOf(forwards.forwards(), "pf_1").value("enabled").toBool(), 5000);
        QVERIFY(daemon.find("PUT").toLower().contains("if-match: 7"));
        QCOMPARE(api.revision(), quint64(8));

        forwards.restart("pf_1");
        QTRY_VERIFY_WITH_TIMEOUT(!daemon.find("POST /api/v1/client/forwards/pf_1/restart ").isEmpty(), 5000);
        QVERIFY(!daemon.find("POST /api/v1/client/forwards/pf_1/restart ").toLower().contains("if-match"));
        QVERIFY(!daemon.find("POST /api/v1/client/forwards/import-systemd ").toLower().contains("if-match"));
    }

    void againstMock() {
        const QByteArray base = qgetenv("HXPXY_MOCK_URL");
        if (base.isEmpty()) QSKIP("HXPXY_MOCK_URL not set");
        QFile tf(QString::fromLocal8Bit(qgetenv("HXPXY_MOCK_TOKEN_FILE")));
        QVERIFY(tf.open(QIODevice::ReadOnly));
        api::ApiClient api;
        api.setBaseUrl(QString::fromUtf8(base));
        api.setToken(tf.readAll().trimmed());
        bool revOk = false;
        api.get("/status", this, [&](const api::Reply &r) { api.setRevision(quint64(r.json().object().value("revision").toDouble())); revOk = r.ok(); });
        QTRY_VERIFY_WITH_TIMEOUT(revOk, 5000);
        ClientForwards forwards(&api);
        forwards.setActive(true);
        QTRY_VERIFY_WITH_TIMEOUT(forwards.live(), 5000);
        QTRY_VERIFY_WITH_TIMEOUT(forwards.forwards()->rowCount() >= 3, 5000);
        QTRY_VERIFY_WITH_TIMEOUT(forwards.adoptable() >= 1, 5000);

        QSignalSpy saved(&forwards, &ClientForwards::saved);
        const int before = forwards.forwards()->rowCount();
        forwards.save({}, {{"target", "web"}, {"localPort", QString::number(20000 + QDateTime::currentMSecsSinceEpoch() % 9000)}, {"remotePort", "80"}});
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 1, 5000);
        QVERIFY2(saved.at(0).at(0).toBool(), qPrintable(saved.at(0).at(1).toString()));
        QTRY_COMPARE_WITH_TIMEOUT(forwards.forwards()->rowCount(), before + 1, 5000);
        // the stream carries it to running
        QTRY_VERIFY_WITH_TIMEOUT(forwards.runningCount() >= 2, 8000);

        forwards.save({}, {{"target", "web"}, {"localPort", "18888"}, {"remotePort", "80"}});  // the mock's running one
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 2, 5000);
        QVERIFY(!saved.at(1).at(0).toBool());
        QVERIFY(saved.at(1).at(1).toString().contains("已被另一条端口映射占用"));

        forwards.adopt();
        QTRY_VERIFY_WITH_TIMEOUT(!forwards.adopting() && !forwards.adoptResult().isEmpty(), 8000);
        QVERIFY(forwards.adoptResultError());  // pg-tunnel is rolled back in the mock
        QVERIFY2(forwards.adoptResult().contains("已交还单元"), qPrintable(forwards.adoptResult()));
        forwards.setActive(false);
        QVERIFY(!forwards.live());
    }
};

QTEST_GUILESS_MAIN(TestForwardsPage)
#include "test_forwards_page.moc"

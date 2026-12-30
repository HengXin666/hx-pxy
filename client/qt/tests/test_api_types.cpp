// ApiClient parsing: typed payloads, error bodies, path encoding, token lookup, and a live round trip
// against a local QTcpServer (If-Match, X-HX-Revision, error codes).
#include <QJsonArray>
#include <QJsonDocument>
#include <QSignalSpy>
#include <QTcpServer>
#include <QTcpSocket>
#include <QTemporaryDir>
#include <QTest>

#include "api/api_client.h"
#include "api/token_source.h"
#include "api/types.h"
#include "core/client_status.h"

using namespace api;

// JSON fixtures live in api_fixtures.cpp (moc cannot tokenize multi-line raw strings).
namespace fx {
extern const char *const k0;
extern const char *const k1;
extern const char *const k2;
extern const char *const k3;
extern const char *const k4;
extern const char *const k5;
extern const char *const k6;
extern const char *const k7;
extern const char *const k8;
extern const char *const k9;
}  // namespace fx


class TestApiTypes : public QObject {
    Q_OBJECT
private slots:
    // system/info (#111): version, api_level, capabilities; schema_newer from the flag or from schema itself
    void daemonInfo() {
        auto d = api::DaemonInfo::fromJson(QJsonDocument::fromJson(
            R"({"application":"HX-Pxy","version":"client-v0.3.16","api_level":2,"features":["client","forwards"],
                "capabilities":["client.forwards","handover"],"schema":{"version":48,"supported":46}})").object());
        QVERIFY(d.valid);
        QCOMPARE(d.version, QString("client-v0.3.16"));
        QCOMPARE(d.apiLevel, 2);
        QVERIFY(d.capabilities.contains("handover"));
        QVERIFY(d.schemaNewer);
        // a daemon from before api_level
        d = api::DaemonInfo::fromJson(QJsonDocument::fromJson(R"({"application":"HX-Pxy","version":"1.0","schema_newer":false})").object());
        QCOMPARE(d.apiLevel, 1);
        QVERIFY(d.capabilities.isEmpty() && !d.schemaNewer);
    }

    void status() {
        const auto s = Status::fromJson(QJsonDocument::fromJson(fx::k0).object());
        QVERIFY(s.valid);
        QCOMPARE(s.revision, quint64(42));
        QCOMPARE(s.mode, QString("rule"));
        QVERIFY(!s.tunAvailable);
        QCOMPARE(s.tunReason, QString("foreign_tun"));
        QVERIFY(s.systemProxyEnabled);
        QCOMPARE(s.bypass.size(), 2);
        QCOMPARE(s.mixedPort, 7897);
        QCOMPARE(s.sharedInboundPort, 7890);
        QCOMPARE(s.activeProfile, QString("p_良心云"));
        QCOMPARE(s.foreignTun, QStringList{"Meta"});
        QVERIFY(!Status::fromJson(QJsonObject{}).valid);
    }

    void roleStatus() {
        const auto s = Status::fromJson(QJsonDocument::fromJson(QByteArray(R"({"mode":"rule","ports":{"mixed":17897},
            "role":{"current":"service","reason":"verge_detected","summary":"服务: ...","takeover":["verge_gui","tun","system_proxy"]}})")).object());
        QCOMPARE(s.role, QString("service"));
        QCOMPARE(s.roleSummary, QString("服务: ..."));
        QCOMPARE(s.roleTakeover, (QStringList{"verge_gui", "tun", "system_proxy"}));
        ClientStatus status;
        status.set(s);
        QVERIFY(status.serviceRole() && status.roleKnown());
        QCOMPARE(status.roleTakeoverText().size(), 3);
        QVERIFY(status.roleTakeoverText().at(2).contains(":17897"));
        // a daemon from before roles: no role, the desktop proxy it always was
        const auto old = Status::fromJson(QJsonDocument::fromJson(fx::k0).object());
        QVERIFY(old.role.isEmpty() && old.roleTakeover.isEmpty());
    }

    // blockPCDN: shown as the daemon reports it; a daemon from before the switch had no block
    void blockPCDNStatus() {
        QVERIFY(!Status::fromJson(QJsonObject{{"mode", "rule"}}).blockPCDN);
        const auto s = Status::fromJson(QJsonObject{{"mode", "rule"}, {"blockPCDN", true}});
        QVERIFY(s.blockPCDN);
        ClientStatus status;
        status.set(s);
        QVERIFY(status.blockPCDN());
    }

    void profiles() {
        const auto l = ProfileList::fromJson(QJsonDocument::fromJson(fx::k1).object());
        QCOMPARE(l.active, QString("p_1"));
        QCOMPARE(l.items.size(), 2);
        const auto &p = l.items[0];
        QCOMPARE(p.usage.total, qint64(549755813888));  // > 2^32: must not truncate
        QCOMPARE(p.usage.upload, qint64(12805313808));
        QVERIFY(p.usage.present);
        QCOMPARE(p.usage.expire.date(), QDate(2027, 1, 3));
        QCOMPARE(p.updatedAt.toUTC().time(), QTime(23, 32));
        QVERIFY(!l.items[1].usage.present);
        QVERIFY(!l.items[1].updatedAt.isValid());
        QCOMPARE(l.items[1].lastError, QString("boom"));
    }

    void groupsAndDelays() {
        const auto g = groupsFromJson(QJsonDocument::fromJson(fx::k2).array());
        QCOMPARE(g.size(), 2);
        QCOMPARE(g[0].now, QString("🇺🇸美国洛杉矶01"));
        QCOMPARE(g[0].all.size(), 2);
        QCOMPARE(g[0].all[0].delay, 182);
        QVERIFY(!g[0].all[1].alive);
        QVERIFY(g[1].hidden);
        const auto d = delaysFromJson(QJsonDocument::fromJson(fx::k3).object());
        QCOMPARE(d.value("节点名"), 182);
        QCOMPARE(d.value("另一个"), 0);
    }

    void connectionsAndRules() {
        const auto s = parseConnections(fx::k4);
        QCOMPARE(s.uploadTotal, qint64(10));
        QCOMPARE(s.items.size(), 1);
        QCOMPARE(s.items[0].chains, (QStringList{"节点", "组"}));
        QCOMPARE(s.items[0].downSpeed, qint64(4));
        QCOMPARE(s.items[0].source, QString("192.168.250.93:51000"));
        QVERIFY(parseConnections("not json").items.isEmpty());
        const auto r = rulesFromJson(QJsonDocument::fromJson(fx::k5).array());
        QCOMPARE(r[0].source, QString("enhancement:rules"));
        const auto imp = ImportSummary::fromJson(QJsonDocument::fromJson(fx::k6).object());
        QCOMPARE(imp.enhancements, 11);
        QCOMPARE(imp.skipped, QStringList{"x"});
    }

    void errorBodies() {
        QString code, msg;
        Reply::parseError(fx::k7, &code, &msg);
        QCOMPARE(code, QString("revision_conflict"));
        QCOMPARE(msg, QString("changed"));
        Reply::parseError(fx::k8, &code, &msg);  // short form used in §3.1
        QCOMPARE(code, QString("tun_unavailable"));
        Reply::parseError("<html>", &code, &msg);
        QVERIFY(code.isEmpty());
    }

    void pathSegments() {
        QCOMPARE(ApiClient::seg("a/b c"), QString("a%2Fb%20c"));
        QVERIFY(!ApiClient::seg("良心云").contains(QChar(0x826F)));
    }

    void tokenLookup() {
        QTemporaryDir dir;
        const QString f = dir.filePath("tok");
        QFile file(f);
        QVERIFY(file.open(QIODevice::WriteOnly));
        file.write("  abcdef\n");
        file.close();
        qputenv("HX_PXY_CLIENT_TOKEN_FILE", f.toUtf8());
        QCOMPARE(resolveTokenFile("/nonexistent"), f);
        QCOMPARE(readToken(f), QByteArray("abcdef"));
        qunsetenv("HX_PXY_CLIENT_TOKEN_FILE");
        QCOMPARE(tokenCandidates("/x/y").first(), QString("/x/y"));
        qputenv("HX_PXY_URL", "http://127.0.0.1:1/");
        QCOMPARE(resolveBaseUrl("http://other"), QString("http://127.0.0.1:1"));
        qunsetenv("HX_PXY_URL");
        QCOMPARE(resolveBaseUrl(""), QString("http://127.0.0.1:19090"));
    }

    // One canned HTTP response; records the request so the test can check headers.
    void roundTrip() {
        QTcpServer server;
        QVERIFY(server.listen(QHostAddress::LocalHost));
        QByteArray request;
        connect(&server, &QTcpServer::newConnection, this, [&] {
            QTcpSocket *s = server.nextPendingConnection();
            connect(s, &QTcpSocket::readyRead, s, [&, s] {
                request += s->readAll();
                if (!request.contains("\r\n\r\n")) return;
                const QByteArray body = fx::k9;
                s->write("HTTP/1.1 409 Conflict\r\nContent-Type: application/json\r\nX-HX-Revision: 7\r\nContent-Length: " +
                         QByteArray::number(body.size()) + "\r\nConnection: close\r\n\r\n" + body);
                s->disconnectFromHost();
            });
        });
        ApiClient api;
        api.setBaseUrl(QStringLiteral("http://127.0.0.1:%1/").arg(server.serverPort()));
        api.setToken("tkn");
        api.setRevision(5);
        QSignalSpy rev(&api, &ApiClient::revisionChanged);
        Reply got;
        bool done = false;
        api.sendJson("PUT", "/mode", QJsonDocument(QJsonObject{{"mode", "global"}}), this, [&](const Reply &r) {
            got = r;
            done = true;
        });
        QTRY_VERIFY_WITH_TIMEOUT(done, 5000);
        QCOMPARE(got.status, 409);
        QCOMPARE(got.code, QString("revision_conflict"));
        QVERIFY(!got.ok());
        QVERIFY(request.startsWith("PUT /api/v1/client/mode "));
        QVERIFY(request.toLower().contains("authorization: bearer tkn"));  // header case varies by Qt version
        QVERIFY(request.toLower().contains("if-match: 5"));
        QCOMPARE(api.revision(), quint64(7));  // header moves it forward
        QCOMPARE(rev.count(), 1);
    }

    void transportError() {
        ApiClient api;
        api.setBaseUrl("http://127.0.0.1:1");
        Reply got;
        bool done = false;
        api.get("/status", this, [&](const Reply &r) { got = r; done = true; });
        QTRY_VERIFY_WITH_TIMEOUT(done, 5000);
        QCOMPARE(got.status, 0);
        QCOMPARE(got.code, QString("network"));
    }
};

QTEST_GUILESS_MAIN(TestApiTypes)
#include "test_api_types.moc"

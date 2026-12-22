// 接入 Agent: the MCP config carries the endpoint and the token only when asked, the prompt never carries the
// token, and system/info's `mcp` drives the URL, availability and last call.
#include <QJsonDocument>
#include <QSignalSpy>
#include <QTcpServer>
#include <QTcpSocket>
#include <QTemporaryDir>
#include <QTest>

#include "core/agent_access.h"

class TestAgentAccess : public QObject {
    Q_OBJECT
private slots:
    void configAndPrompt() {
        QCOMPARE(AgentAccess::defaultMcpUrl("http://127.0.0.1:19390/"), QString("http://127.0.0.1:19390/api/v1/mcp"));
        const QJsonObject config = AgentAccess::mcpConfig("http://127.0.0.1:19390/api/v1/mcp", "tok");
        const QJsonObject server = config["mcpServers"].toObject()["hx-pxy"].toObject();
        QCOMPARE(server["url"].toString(), QString("http://127.0.0.1:19390/api/v1/mcp"));
        QCOMPARE(server["headers"].toObject()["Authorization"].toString(), QString("Bearer tok"));
        const QString prompt = AgentAccess::promptText("http://127.0.0.1:19390/api/v1/mcp", "/tmp/client-token");
        QVERIFY(prompt.contains("/tmp/client-token"));
        QVERIFY(prompt.contains("explain_route"));
        QVERIFY(prompt.contains("skills/hx-pxy/SKILL.md"));
    }

    void tokenOnlyInTheCopiedConfig() {
        QTemporaryDir dir;
        const QString file = dir.filePath("client-token");
        QFile out(file);
        QVERIFY(out.open(QIODevice::WriteOnly));
        out.write("secret-token-value\n");
        out.close();
        AgentAccess access;
        access.setBaseUrl("http://127.0.0.1:19390");
        access.setTokenFile(file);
        QVERIFY(access.configJson().contains("Bearer secret-token-value"));
        QVERIFY(!access.agentPrompt().contains("secret-token-value"));
        access.setTokenFile(dir.filePath("missing"));
        QVERIFY(access.configJson().isEmpty());
    }

    void readsSystemInfo() {
        QTcpServer server;
        QVERIFY(server.listen(QHostAddress::LocalHost));
        const QByteArray body = R"({"application":"HX-Pxy","mcp":{"url":"http://127.0.0.1:19390/api/v1/mcp","auth":"bearer",)"
                                R"("tokenFile":"/data/client-token","lastCallAt":"2026-12-22T07:00:00Z"}})";
        connect(&server, &QTcpServer::newConnection, &server, [&] {
            QTcpSocket *s = server.nextPendingConnection();
            connect(s, &QTcpSocket::readyRead, s, [s, body] {
                s->readAll();
                s->write("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
                         QByteArray::number(body.size()) + "\r\nConnection: close\r\n\r\n" + body);
                s->disconnectFromHost();
            });
        });
        AgentAccess access;
        access.setBaseUrl(QString("http://127.0.0.1:%1").arg(server.serverPort()));
        QSignalSpy spy(&access, &AgentAccess::changed);
        access.refresh();
        QTRY_VERIFY(!access.loading());
        QVERIFY(access.available());
        QCOMPARE(access.mcpUrl(), QString("http://127.0.0.1:19390/api/v1/mcp"));
        QCOMPARE(access.lastCallAt(), QString("2026-12-22T07:00:00Z"));
        QVERIFY(access.error().isEmpty());
        QVERIFY(access.agentPrompt().contains("/data/client-token"));
    }
};

QTEST_MAIN(TestAgentAccess)
#include "test_agent_access.moc"

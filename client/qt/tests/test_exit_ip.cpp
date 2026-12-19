// 出口 IP: the lookup goes through the mixed port as an HTTP proxy (a local QTcpServer stands in for it and sees
// the absolute-form request), both answer shapes parse, errors and timeouts say so, masking and flags.
#include <QSignalSpy>
#include <QTcpServer>
#include <QTcpSocket>
#include <QTest>

#include "core/exit_ip.h"

namespace {

// Serves one canned response per connection (or none, for the timeout case) and records the requests.
struct FakeServer {
    QTcpServer server;
    QByteArray requests;
    QByteArray status = "200 OK";
    QByteArray body;
    bool silent = false;

    FakeServer() {
        server.listen(QHostAddress::LocalHost);
        QObject::connect(&server, &QTcpServer::newConnection, &server, [this] {
            QTcpSocket *s = server.nextPendingConnection();
            QObject::connect(s, &QTcpSocket::readyRead, s, [this, s] {
                requests += s->readAll();
                if (silent || !requests.contains("\r\n\r\n")) return;
                s->write("HTTP/1.1 " + status + "\r\nContent-Type: application/json\r\nContent-Length: " +
                         QByteArray::number(body.size()) + "\r\nConnection: close\r\n\r\n" + body);
                s->disconnectFromHost();
            });
        });
    }
    int port() const { return server.serverPort(); }
};

}  // namespace

class TestExitIp : public QObject {
    Q_OBJECT
private slots:
    void initTestCase() { qunsetenv("HX_PXY_EXIT_IP_URL"); }

    void throughProxyIpSb() {
        FakeServer proxy;
        proxy.body = R"({"ip":"203.0.113.47","country":"Japan","country_code":"JP","city":"Tokyo","isp":"Example Transit",)"
                     R"("asn":64500,"timezone":"Asia/Tokyo"})";
        ExitIpProbe p;
        p.setUrl("http://geo.invalid/geoip");
        p.setProxyPort(proxy.port());
        p.refresh();
        QVERIFY(p.loading());
        QTRY_VERIFY_WITH_TIMEOUT(!p.loading(), 5000);
        // an HTTP proxy gets the absolute URL: the lookup really left through the mixed port
        QVERIFY2(proxy.requests.startsWith("GET http://geo.invalid/geoip HTTP/1.1"), proxy.requests.constData());
        QCOMPARE(p.error(), QString());
        QCOMPARE(p.ip(), QStringLiteral("203.0.113.47"));
        QCOMPARE(p.maskedIp(), QStringLiteral("203.0.*.*"));
        QCOMPARE(p.countryCode(), QStringLiteral("JP"));
        QCOMPARE(p.city(), QStringLiteral("Tokyo"));
        QCOMPARE(p.isp(), QStringLiteral("Example Transit"));
        QCOMPARE(p.asn(), QStringLiteral("AS64500"));
        QCOMPARE(p.timezone(), QStringLiteral("Asia/Tokyo"));
    }

    void directIpApi() {
        FakeServer server;
        server.body = R"({"status":"success","query":"198.51.100.9","country":"Hong Kong","countryCode":"hk",)"
                      R"("isp":"HKT","as":"AS4760 HKT Limited","timezone":"Asia/Hong_Kong"})";
        ExitIpProbe p;
        p.setUrl(QStringLiteral("http://127.0.0.1:%1/json").arg(server.port()));
        p.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(!p.loading(), 5000);
        QVERIFY(server.requests.startsWith("GET /json HTTP/1.1"));
        QCOMPARE(p.ip(), QStringLiteral("198.51.100.9"));
        QCOMPARE(p.countryCode(), QStringLiteral("HK"));
        QCOMPARE(p.asn(), QStringLiteral("AS4760"));
    }

    void errorsKeepLastAnswer() {
        FakeServer server;
        server.body = R"({"ip":"192.0.2.1"})";
        ExitIpProbe p;
        p.setUrl(QStringLiteral("http://127.0.0.1:%1/").arg(server.port()));
        p.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(!p.loading(), 5000);
        QCOMPARE(p.ip(), QStringLiteral("192.0.2.1"));

        server.status = "502 Bad Gateway";
        server.body = "{}";
        p.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(!p.loading(), 5000);
        QCOMPARE(p.error(), QStringLiteral("查询失败 (HTTP 502)"));
        QCOMPARE(p.ip(), QStringLiteral("192.0.2.1"));  // still shown under the error

        server.status = "200 OK";
        server.body = "<html>captive portal</html>";
        p.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(!p.loading(), 5000);
        QCOMPARE(p.error(), QStringLiteral("返回格式无法识别"));
    }

    void timeout() {
        FakeServer server;
        server.silent = true;
        ExitIpProbe p;
        p.setUrl(QStringLiteral("http://127.0.0.1:%1/").arg(server.port()));
        p.setTimeoutMs(300);
        p.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(!p.loading(), 5000);
        QCOMPARE(p.error(), QStringLiteral("查询超时"));
        QVERIFY(!p.valid());
    }

    void refreshDropsRunning() {
        FakeServer slow;
        slow.silent = true;
        FakeServer fast;
        fast.body = R"({"ip":"192.0.2.7"})";
        ExitIpProbe p;
        p.setUrl(QStringLiteral("http://127.0.0.1:%1/").arg(slow.port()));
        p.refresh();
        p.setUrl(QStringLiteral("http://127.0.0.1:%1/").arg(fast.port()));
        p.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(!p.loading(), 5000);
        QCOMPARE(p.ip(), QStringLiteral("192.0.2.7"));
        QCOMPARE(p.error(), QString());
    }

    void maskAndFlag() {
        QCOMPARE(ExitIpProbe::mask("2001:db8:1:2::5"), QStringLiteral("2001:db8:*"));
        QCOMPARE(ExitIpProbe::mask(""), QString());
        QCOMPARE(ExitIpProbe::flag("jp"), QString::fromUtf8("🇯🇵"));
        QCOMPARE(ExitIpProbe::flag("X"), QString());
    }
};

QTEST_MAIN(TestExitIp)
#include "test_exit_ip.moc"

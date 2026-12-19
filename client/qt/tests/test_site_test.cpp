// 测试 page (core/site_test.h) against a local QTcpServer that answers as a plain HTTP server or as an HTTP
// proxy (absolute-URI requests): reachable, slow → timeout, refused → fail, HEAD 405 → GET, concurrency cap,
// cancel, no proxy port, and the item list's edits and persistence.
#include <QSettings>
#include <QSignalSpy>
#include <QTcpServer>
#include <QTcpSocket>
#include <QTemporaryDir>
#include <QTimer>
#include <QUrl>
#include <QtTest>

#include "core/app_settings.h"
#include "core/site_test.h"

namespace {

// Path decides the answer: /ok 204 at once, /hold/* 204 after 200 ms (counts concurrency), /slow never,
// /nohead 405 to HEAD and 206 to GET. Requests may be origin-form or proxy absolute-form.
class FakeServer : public QTcpServer {
public:
    int inFlight = 0, maxInFlight = 0;
    QStringList seen;  // "METHOD path"
    FakeServer() {
        connect(this, &QTcpServer::newConnection, this, [this] {
            while (QTcpSocket *s = nextPendingConnection()) {
                connect(s, &QTcpSocket::readyRead, s, [this, s] { onRead(s); });
                connect(s, &QTcpSocket::disconnected, s, &QObject::deleteLater);
            }
        });
        listen(QHostAddress::LocalHost);
    }
    QString url(const QString &path) const { return QStringLiteral("http://127.0.0.1:%1%2").arg(serverPort()).arg(path); }

private:
    void onRead(QTcpSocket *s) {
        const QByteArray buf = s->readAll();
        if (!buf.contains("\r\n\r\n")) return;
        const QList<QByteArray> line = buf.left(buf.indexOf("\r\n")).split(' ');
        if (line.size() < 2) return;
        const QByteArray method = line.at(0);
        const QString path = QUrl(QString::fromLatin1(line.at(1))).path();
        seen << QString::fromLatin1(method) + QLatin1Char(' ') + path;
        auto reply = [s](const QByteArray &status) {
            if (s->state() == QAbstractSocket::ConnectedState)
                s->write("HTTP/1.1 " + status + "\r\nContent-Length: 0\r\nConnection: close\r\n\r\n");
        };
        if (path == QLatin1String("/ok")) reply("204 No Content");
        else if (path == QLatin1String("/nohead")) reply(method == "HEAD" ? "405 Method Not Allowed" : "206 Partial Content");
        else if (path.startsWith(QLatin1String("/hold"))) {
            maxInFlight = qMax(maxInFlight, ++inFlight);
            QTimer::singleShot(200, s, [this, s, reply] {
                --inFlight;
                reply("204 No Content");
            });
        }
        // /slow: silence
    }
};

int closedPort() {
    QTcpServer t;
    t.listen(QHostAddress::LocalHost);
    const int p = t.serverPort();
    t.close();
    return p;
}

QString state(const SiteTester &t, int row) { return t.data(t.index(row), SiteTester::StateRole).toString(); }
QString reason(const SiteTester &t, int row) { return t.data(t.index(row), SiteTester::ReasonRole).toString(); }

// A tester with only the given URLs (named by index), testing directly.
void fill(SiteTester &t, const QStringList &urls) {
    while (t.count() > 0) t.remove(0);
    for (int i = 0; i < urls.size(); ++i) QVERIFY(t.add(QString::number(i), urls.at(i)));
    t.setViaProxy(false);
}

}  // namespace

class TestSiteTest : public QObject {
    Q_OBJECT
private slots:
    void reachableRefusedTimeout() {
        FakeServer srv;
        SiteTester t;
        t.setTimeoutMs(1000);
        fill(t, {srv.url("/ok"), QStringLiteral("http://127.0.0.1:%1/").arg(closedPort()), srv.url("/slow"), srv.url("/nohead")});
        QSignalSpy done(&t, &SiteTester::allFinished);
        QVERIFY(!t.running());
        t.testAll();
        QVERIFY(t.running());
        QCOMPARE(t.data(t.index(0), SiteTester::BusyRole).toBool(), true);
        QTRY_COMPARE_WITH_TIMEOUT(done.count(), 1, 4000);
        QCOMPARE(state(t, 0), QStringLiteral("ok"));
        QCOMPARE(t.data(t.index(0), SiteTester::HttpStatusRole).toInt(), 204);
        QVERIFY(t.data(t.index(0), SiteTester::DelayRole).toInt() >= 1);
        QCOMPARE(state(t, 1), QStringLiteral("fail"));
        QCOMPARE(reason(t, 1), QStringLiteral("refused"));
        QCOMPARE(state(t, 2), QStringLiteral("timeout"));
        QCOMPARE(state(t, 3), QStringLiteral("ok"));  // HEAD refused, GET answered
        QCOMPARE(t.data(t.index(3), SiteTester::HttpStatusRole).toInt(), 206);
        QVERIFY(srv.seen.contains("HEAD /nohead") && srv.seen.contains("GET /nohead"));
        QCOMPARE(t.okCount(), 2);
        QCOMPARE(t.testedCount(), 4);
        QVERIFY(!t.running());
        QCOMPARE(t.data(t.index(0), SiteTester::BusyRole).toBool(), false);
    }

    void throughProxy() {
        FakeServer proxy;
        SiteTester t;
        fill(t, {QStringLiteral("http://site.invalid/ok")});
        t.setViaProxy(true);
        t.test(0);  // no proxy port yet
        QTRY_COMPARE(state(t, 0), QStringLiteral("fail"));
        QCOMPARE(reason(t, 0), QStringLiteral("noproxy"));
        t.setProxy(QStringLiteral("127.0.0.1"), proxy.serverPort());
        t.test(0);
        QTRY_COMPARE(state(t, 0), QStringLiteral("ok"));
        QCOMPARE(proxy.seen, QStringList({"HEAD /ok"}));  // the proxy got it, in absolute form
    }

    void concurrencyCap() {
        FakeServer srv;
        SiteTester t;
        QStringList urls;
        for (int i = 0; i < 10; ++i) urls << srv.url(QStringLiteral("/hold/%1").arg(i));
        fill(t, urls);
        t.setConcurrency(3);
        QSignalSpy done(&t, &SiteTester::allFinished);
        t.testAll();
        QCOMPARE(t.pending(), 10);
        QTRY_COMPARE_WITH_TIMEOUT(done.count(), 1, 5000);
        QCOMPARE(srv.maxInFlight, 3);
        QCOMPARE(t.okCount(), 10);
    }

    void cancelKeepsPreviousResult() {
        FakeServer srv;
        SiteTester t;
        fill(t, {srv.url("/ok"), srv.url("/slow"), srv.url("/slow")});
        t.setConcurrency(1);
        t.test(0);
        QTRY_COMPARE(state(t, 0), QStringLiteral("ok"));
        t.testAll();
        QTRY_VERIFY(srv.seen.contains("HEAD /slow"));
        t.cancel();
        QVERIFY(!t.running());
        QCOMPARE(t.pending(), 0);
        for (int i = 0; i < 3; ++i) QCOMPARE(t.data(t.index(i), SiteTester::BusyRole).toBool(), false);
        QCOMPARE(state(t, 0), QStringLiteral("ok"));
        QCOMPARE(state(t, 1), QStringLiteral("idle"));
        QCOMPARE(state(t, 2), QStringLiteral("idle"));
    }

    void editsPersist() {
        QTemporaryDir dir;
        QSettings::setPath(QSettings::IniFormat, QSettings::UserScope, dir.path());
        {
            AppSettings s;
            SiteTester t(&s);
            QCOMPARE(t.count(), 16);
            QVERIFY(!t.customized());
            QVERIFY(!t.add(QStringLiteral("x"), QStringLiteral("ftp://a")));
            QVERIFY(!t.add(QStringLiteral(" "), QStringLiteral("https://a.com")));
            QVERIFY(t.add(QStringLiteral("Mine"), QStringLiteral("https://example.com/")));
            t.move(16, 0);
            QCOMPARE(t.data(t.index(0), SiteTester::NameRole).toString(), QStringLiteral("Mine"));
            QVERIFY(t.update(1, QStringLiteral("谷歌"), QStringLiteral("https://www.google.com/generate_204")));
            t.remove(2);
            t.setTimeoutMs(8000);
            QVERIFY(t.customized());
        }
        {
            AppSettings s;
            SiteTester t(&s);
            QCOMPARE(t.count(), 16);
            QCOMPARE(t.data(t.index(0), SiteTester::NameRole).toString(), QStringLiteral("Mine"));
            QCOMPARE(t.data(t.index(1), SiteTester::NameRole).toString(), QStringLiteral("谷歌"));
            QCOMPARE(t.data(t.index(1), SiteTester::BrandRole).toString(), QString());
            QCOMPARE(t.timeoutMs(), 8000);
            t.restoreDefaults();
            QVERIFY(!t.customized());
            QVERIFY(s.siteTests().isEmpty());
        }
    }
};

QTEST_MAIN(TestSiteTest)
#include "test_site_test.moc"

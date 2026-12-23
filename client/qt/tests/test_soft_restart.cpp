// An expected daemon restart is a soft disconnect (#109): on the daemon's `restarting` event the last status
// stays (greyed by !connected), the banner reads restartText, and the stream reconnects every 250 ms instead of
// backing off; a restart that never comes back turns into a plain disconnect after the grace period.
#include <QElapsedTimer>
#include <QFile>
#include <QPointer>
#include <QSignalSpy>
#include <QTcpServer>
#include <QTcpSocket>
#include <QTemporaryDir>
#include <QTest>
#include <QTimer>
#include <memory>

#include "api/event_stream.h"
#include "core/backend.h"

namespace {

const QByteArray kStatus =
    R"({"revision":3,"mode":"rule","tun":{"enabled":false,"available":true},"systemProxy":{"enabled":true},"ports":{"mixed":7897},"dataplane":{"running":true}})";

// /api/v1/client/events streams one `state` and stays open; every other path answers 200 {}.
class FakeDaemon : public QTcpServer {
public:
    QList<QPointer<QTcpSocket>> streams;
    QList<QPointer<QTcpSocket>> all; // keep-alive ones too: the process going away closes every socket
    int eventOpens = 0;
    FakeDaemon() {
        connect(this, &QTcpServer::newConnection, this, [this] {
            while (QTcpSocket *s = nextPendingConnection()) {
                all << s;
                auto buf = std::make_shared<QByteArray>();
                connect(s, &QTcpSocket::readyRead, s, [this, s, buf] {
                    *buf += s->readAll();
                    if (!buf->contains("\r\n\r\n")) return;
                    const QByteArray path = buf->split(' ').value(1);
                    buf->clear();
                    if (path.contains("/events")) {
                        ++eventOpens;
                        streams << s;
                        s->write("HTTP/1.1 200 OK\r\nContent-Type: text/event-stream\r\nConnection: close\r\n\r\n"
                                 "event: state\ndata: " + kStatus + "\n\n");
                        return;
                    }
                    const QByteArray body = path.endsWith("/status") ? kStatus : QByteArray("{}");
                    s->write("HTTP/1.1 200 OK\r\nContent-Type: application/json\r\nContent-Length: " +
                             QByteArray::number(body.size()) + "\r\n\r\n" + body);
                });
            }
        });
    }
    // what hx-pxyd does on shutdown (#108): `restarting`, then the stream ends and nobody listens for a while
    void restart() {
        for (const auto &s : std::as_const(streams))
            if (s) {
                s->write("event: restarting\ndata: {\"reason\":\"shutdown\"}\n\n");
                s->flush();
                s->disconnectFromHost();
            }
        for (const auto &s : std::as_const(all))
            if (s && !streams.contains(s)) s->abort();
        streams.clear();
        all.clear();
        close();
    }
};

} // namespace

class TestSoftRestart : public QObject {
    Q_OBJECT
    QTemporaryDir m_tmp;
    FakeDaemon m_daemon;
    quint16 m_port = 0;

private slots:
    void initTestCase() {
        QVERIFY(m_daemon.listen(QHostAddress::LocalHost));
        m_port = m_daemon.serverPort();
        QFile tok(m_tmp.filePath("tok"));
        QVERIFY(tok.open(QIODevice::WriteOnly));
        tok.write("t0ken\n");
        tok.close();
        qputenv("HX_PXY_URL", QStringLiteral("http://127.0.0.1:%1").arg(m_port).toUtf8());
        qputenv("HX_PXY_CLIENT_TOKEN_FILE", tok.fileName().toUtf8());
        qputenv("XDG_CONFIG_HOME", m_tmp.filePath("config").toUtf8());
    }

    void fastRetrySchedule() {
        QCOMPARE(api::EventStream::kFastRetryMs, 250);
        QCOMPARE(api::EventStream::kFastRetries, 20);
        QCOMPARE(api::EventStream::backoffMs(1), 500); // the plain backoff is unchanged
    }

    void restartKeepsStatusAndReconnectsFast() {
        AppSettings settings;
        Backend backend(&settings);
        backend.start();
        QTRY_VERIFY_WITH_TIMEOUT(backend.connected() && backend.status()->valid(), 5000);
        QCOMPARE(backend.status()->mixedPort(), 7897);

        m_daemon.restart();
        QTRY_VERIFY_WITH_TIMEOUT(!backend.connected(), 3000);
        QVERIFY(backend.restarting());
        QCOMPARE(backend.restartText(), QString("后台正在重启…"));
        // nothing cleared: the last status stays on screen, greyed
        QVERIFY(backend.status()->valid());
        QCOMPARE(backend.status()->mixedPort(), 7897);

        // the new daemon answers 600 ms later; a 250 ms retry finds it well before the old 500/1000 ms backoff
        QTest::qWait(600);
        const int opens = m_daemon.eventOpens;
        QVERIFY(m_daemon.listen(QHostAddress::LocalHost, m_port));
        QElapsedTimer back;
        back.start();
        QTRY_VERIFY_WITH_TIMEOUT(backend.connected(), 3000);
        QVERIFY2(back.elapsed() < 700, qPrintable(QString::number(back.elapsed())));
        QVERIFY(m_daemon.eventOpens > opens);
        QVERIFY(!backend.restarting());
    }

    void restartThatNeverReturnsBecomesDisconnect() {
        AppSettings settings;
        Backend backend(&settings);
        backend.start();
        QTRY_VERIFY_WITH_TIMEOUT(backend.connected() && backend.status()->valid(), 5000);
        backend.expectRestart(QStringLiteral("正在重启后台以应用 TUN 权限…"));
        QCOMPARE(backend.restartText(), QString("正在重启后台以应用 TUN 权限…"));
        m_daemon.restart();
        QTRY_VERIFY_WITH_TIMEOUT(!backend.connected(), 3000);
        QVERIFY(backend.status()->valid());
        QTRY_VERIFY_WITH_TIMEOUT(!backend.restarting(), Backend::kRestartGraceMs + 2000);
        QVERIFY(!backend.status()->valid());
        QVERIFY(m_daemon.listen(QHostAddress::LocalHost, m_port));
    }
};

QTEST_GUILESS_MAIN(TestSoftRestart)
#include "test_soft_restart.moc"

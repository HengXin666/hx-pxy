// SSE parsing across arbitrary chunk boundaries, CRLF / CR line ends, comments and multi-line data.
#include <QElapsedTimer>
#include <QTest>

#include "api/event_stream.h"
#include "api/sse_parser.h"

using namespace api;

class TestSseParser : public QObject {
    Q_OBJECT
private:
    static QList<SseEvent> feedInChunks(const QByteArray &stream, int chunk) {
        SseParser p;
        QList<SseEvent> out;
        for (int i = 0; i < stream.size(); i += chunk) out += p.feed(stream.mid(i, chunk));
        return out;
    }

private slots:
    void basic() {
        SseParser p;
        const auto ev = p.feed("event: state\ndata: {\"a\":1}\n\n: ping\n\nevent: traffic\ndata: {}\n\n");
        QCOMPARE(ev.size(), 2);
        QCOMPARE(ev[0].event, QByteArray("state"));
        QCOMPARE(ev[0].data, QByteArray("{\"a\":1}"));
        QCOMPARE(ev[1].event, QByteArray("traffic"));
    }

    void everyChunkBoundary_data() {
        QTest::addColumn<int>("chunk");
        for (int c : {1, 2, 3, 5, 7, 13, 64, 4096}) QTest::newRow(QByteArray::number(c)) << c;
    }
    void everyChunkBoundary() {
        QFETCH(int, chunk);
        const QByteArray stream =
            "event: state\r\ndata: {\"mode\":\"rule\"}\r\n\r\n"
            ": heartbeat\r\n\r\n"
            "event: log\rdata: line1\rdata: line2\r\r"
            "data: no event name\n\n"
            "event: groups\ndata:[1,2]\nid: 9\n\n"
            "event: partial\ndata: never finished";
        const auto ev = feedInChunks(stream, chunk);
        QCOMPARE(ev.size(), 4);
        QCOMPARE(ev[0].event, QByteArray("state"));
        QCOMPARE(ev[0].data, QByteArray("{\"mode\":\"rule\"}"));
        QCOMPARE(ev[1].event, QByteArray("log"));
        QCOMPARE(ev[1].data, QByteArray("line1\nline2"));
        QCOMPARE(ev[2].event, QByteArray("message"));
        QCOMPARE(ev[2].data, QByteArray("no event name"));
        QCOMPARE(ev[3].data, QByteArray("[1,2]"));  // no space after colon
        QCOMPARE(ev[3].id, QByteArray("9"));
    }

    void crlfSplitBetweenChunks() {
        SseParser p;
        QCOMPARE(p.feed("data: a\r").size(), 0);
        QCOMPARE(p.feed("\n\r").size(), 1);  // the \n belongs to the previous \r; then \r ends the blank line
        QCOMPARE(p.feed("\ndata: b\n\n").size(), 1);
    }

    void bigEventStaysLinear() {
        // A 2000-row connections payload arrives in many small chunks.
        QByteArray big(700 * 1024, 'x');
        const QByteArray stream = "event: connections\ndata: " + big + "\n\n";
        SseParser p;
        QList<SseEvent> out;
        QElapsedTimer t;
        t.start();
        for (int i = 0; i < stream.size(); i += 1400) out += p.feed(stream.mid(i, 1400));
        QCOMPARE(out.size(), 1);
        QCOMPARE(out[0].data.size(), big.size());
        QVERIFY2(t.elapsed() < 500, "parser rescans the partial line on every chunk");
        QCOMPARE(p.pending(), 0);
    }

    void emptyDataStillDispatches() {
        SseParser p;
        const auto ev = p.feed("event: x\ndata\n\n");
        QCOMPARE(ev.size(), 1);
        QVERIFY(ev[0].data.isEmpty());
        QCOMPARE(p.feed("event: only-name\n\n").size(), 0);  // no data field: nothing dispatched
    }

    void backoff() {
        QCOMPARE(EventStream::backoffMs(0), 0);
        QCOMPARE(EventStream::backoffMs(1), 500);
        QCOMPARE(EventStream::backoffMs(2), 1000);
        QCOMPARE(EventStream::backoffMs(5), 8000);
        QCOMPARE(EventStream::backoffMs(50), 10000);
    }
};

QTEST_GUILESS_MAIN(TestSseParser)
#include "test_sse_parser.moc"

// Incremental text/event-stream parser (WHATWG SSE): feed arbitrary chunks, get whole events back.
#pragma once

#include <QByteArray>
#include <QList>

namespace api {

struct SseEvent {
    QByteArray event;  // "message" when the stream gave no event: field
    QByteArray data;   // data: lines joined with '\n'
    QByteArray id;
};

class SseParser {
public:
    // Returns the events completed by this chunk; partial lines and events are kept for the next call.
    QList<SseEvent> feed(const QByteArray &chunk);
    void reset();
    // Bytes held waiting for a line end; bounded by kMaxPending (a runaway line is dropped).
    qsizetype pending() const { return m_buf.size(); }

    static constexpr qsizetype kMaxPending = 16 * 1024 * 1024;

private:
    void line(const QByteArray &l, QList<SseEvent> *out);

    QByteArray m_buf;
    qsizetype m_scan = 0;
    bool m_skipLf = false;  // last chunk ended in '\r'; a leading '\n' belongs to it
    QByteArray m_event, m_data, m_id;
    bool m_hasData = false;
};

}  // namespace api

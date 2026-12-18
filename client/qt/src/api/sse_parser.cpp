#include "api/sse_parser.h"

namespace api {

void SseParser::reset() {
    m_buf.clear();
    m_scan = 0;
    m_skipLf = false;
    m_event.clear();
    m_data.clear();
    m_id.clear();
    m_hasData = false;
}

QList<SseEvent> SseParser::feed(const QByteArray &chunk) {
    QList<SseEvent> out;
    m_buf.append(chunk);
    const char *d = m_buf.constData();
    const qsizetype n = m_buf.size();
    qsizetype lineStart = 0;
    qsizetype i = m_scan;  // bytes before m_scan were already searched for a line end
    while (i < n) {
        if (m_skipLf) {
            m_skipLf = false;
            if (d[i] == '\n') {
                lineStart = ++i;
                continue;
            }
        }
        const char c = d[i];
        if (c != '\n' && c != '\r') {
            ++i;
            continue;
        }
        line(QByteArray(d + lineStart, i - lineStart), &out);
        if (c == '\r') {
            if (i + 1 < n) {
                if (d[i + 1] == '\n') ++i;
            } else {
                m_skipLf = true;
            }
        }
        lineStart = ++i;
    }
    // Keep only the partial line; remember it has been searched so big events stay linear.
    if (lineStart > 0) m_buf.remove(0, lineStart);
    m_scan = m_buf.size();
    if (m_buf.size() > kMaxPending) {
        m_buf.clear();
        m_scan = 0;
    }
    return out;
}

void SseParser::line(const QByteArray &l, QList<SseEvent> *out) {
    if (l.isEmpty()) {  // blank line dispatches
        if (m_hasData) out->append({m_event.isEmpty() ? QByteArray("message") : m_event, m_data, m_id});
        m_event.clear();
        m_data.clear();
        m_hasData = false;
        return;
    }
    if (l.startsWith(':')) return;  // comment / heartbeat
    const qsizetype colon = l.indexOf(':');
    QByteArray field = colon < 0 ? l : l.left(colon);
    QByteArray value = colon < 0 ? QByteArray() : l.mid(colon + 1);
    if (value.startsWith(' ')) value.remove(0, 1);
    if (field == "event") {
        m_event = value;
    } else if (field == "data") {
        if (m_hasData) m_data.append('\n');
        m_data.append(value);
        m_hasData = true;
    } else if (field == "id") {
        m_id = value;
    }
}

}  // namespace api

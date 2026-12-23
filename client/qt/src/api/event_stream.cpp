#include "api/event_stream.h"

#include <QNetworkAccessManager>
#include <QNetworkReply>

#include "api/api_client.h"

namespace api {

namespace {
// The daemon sends a heartbeat comment every 15 s; three missed beats means the stream is dead.
constexpr int kSilenceMs = 45000;
}  // namespace

EventStream::EventStream(ApiClient *api, QStringList topics, QObject *parent)
    : QObject(parent), m_api(api), m_topics(std::move(topics)) {
    m_retry.setSingleShot(true);
    connect(&m_retry, &QTimer::timeout, this, &EventStream::open);
    m_watchdog.setSingleShot(true);
    m_watchdog.setInterval(kSilenceMs);
    connect(&m_watchdog, &QTimer::timeout, this, [this] {
        if (m_reply) m_reply->abort();
    });
}

EventStream::~EventStream() { stop(); }

int EventStream::backoffMs(int failures) {
    if (failures <= 0) return 0;
    const int ms = 500 << qMin(failures - 1, 5);
    return qMin(ms, 10000);
}

void EventStream::setTopics(const QStringList &topics) {
    if (topics == m_topics) return;
    m_topics = topics;
    if (m_running) restart();
}

void EventStream::start() {
    if (m_running) return;
    m_running = true;
    m_failures = 0;
    open();
}

void EventStream::stop() {
    m_running = false;
    m_retry.stop();
    m_watchdog.stop();
    if (m_reply) {
        QNetworkReply *r = m_reply;
        m_reply = nullptr;
        r->disconnect(this);
        r->abort();
    }
    m_parser.reset();
    setConnected(false);
}

void EventStream::restart() {
    const bool was = m_running;
    stop();
    if (was) start();
}

void EventStream::open() {
    if (!m_running || m_reply) return;
    m_parser.reset();
    QNetworkRequest req = m_api->request("/events?topics=" + m_topics.join(','));
    req.setRawHeader("Accept", "text/event-stream");
    req.setRawHeader("Cache-Control", "no-cache");
    req.setTransferTimeout(0);  // long-lived; the watchdog handles silence
    req.setAttribute(QNetworkRequest::CacheLoadControlAttribute, QNetworkRequest::AlwaysNetwork);
    m_reply = m_api->network()->get(req);
    connect(m_reply, &QNetworkReply::readyRead, this, &EventStream::onReadyRead);
    connect(m_reply, &QNetworkReply::finished, this, &EventStream::onFinished);
    m_watchdog.start();
}

void EventStream::onReadyRead() {
    if (!m_reply) return;
    const int status = m_reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
    if (status != 200) return;  // the error body is read in onFinished
    m_watchdog.start();
    if (!m_connected) {
        m_failures = 0;
        m_fastLeft = 0;
        setConnected(true);
        emit opened();
    }
    const auto events = m_parser.feed(m_reply->readAll());
    for (const auto &e : events) {
        // #108: hx-pxyd says it is shutting down for a restart before it closes the stream
        if (e.event == "restarting") expectRestart();
        emit event(e.event, e.data);
        if (!m_reply) return;  // a handler stopped us
    }
}

void EventStream::onFinished() {
    QNetworkReply *r = m_reply;
    m_reply = nullptr;
    m_watchdog.stop();
    if (!r) return;
    const int status = r->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
    QString code, message;
    if (status == 0) {
        code = QStringLiteral("network");
        message = r->errorString();
    } else if (status != 200) {
        Reply::parseError(r->readAll(), &code, &message);
        if (code.isEmpty()) code = QStringLiteral("http_%1").arg(status);
    } else {
        code = QStringLiteral("stream_closed");
    }
    r->deleteLater();
    setConnected(false);
    if (!m_running) return;
    emit failed(code, message);
    scheduleReconnect();
}

void EventStream::expectRestart() { m_fastLeft = kFastRetries; }

void EventStream::scheduleReconnect() {
    if (m_fastLeft > 0) {
        --m_fastLeft;
        m_retry.start(kFastRetryMs);
        return;
    }
    ++m_failures;
    m_retry.start(backoffMs(m_failures));
}

void EventStream::setConnected(bool c) {
    if (c == m_connected) return;
    m_connected = c;
    emit connectedChanged(c);
}

}  // namespace api

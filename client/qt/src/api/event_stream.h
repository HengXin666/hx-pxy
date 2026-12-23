// One SSE subscription to /events?topics=... with reconnect, exponential backoff and a silence watchdog.
#pragma once

#include <QElapsedTimer>
#include <QObject>
#include <QPointer>
#include <QStringList>
#include <QTimer>

#include "api/sse_parser.h"

class QNetworkReply;

namespace api {

class ApiClient;

class EventStream : public QObject {
    Q_OBJECT
    Q_PROPERTY(bool connected READ connected NOTIFY connectedChanged)
public:
    EventStream(ApiClient *api, QStringList topics, QObject *parent = nullptr);
    ~EventStream() override;

    void setTopics(const QStringList &topics);
    QStringList topics() const { return m_topics; }
    bool connected() const { return m_connected; }
    bool running() const { return m_running; }

    void start();
    void stop();
    // Drop the current connection and open a new one now (base URL or token changed).
    void restart();

    // Backoff for the n-th consecutive failure, in ms: 500, 1000, 2000 ... capped at 10 s.
    static int backoffMs(int failures);
    // An expected daemon restart (the `restarting` event, or the launcher restarting it): the next reconnects
    // come every kFastRetryMs, up to kFastRetries times, before the exponential backoff takes over.
    void expectRestart();
    bool fastRetrying() const { return m_fastLeft > 0; }
    static constexpr int kFastRetryMs = 250;
    static constexpr int kFastRetries = 20;

signals:
    void event(const QByteArray &name, const QByteArray &data);
    void connectedChanged(bool connected);
    // Each time a connection is (re)established; consumers refetch what the stream does not push.
    void opened();
    void failed(const QString &code, const QString &message);

private:
    void open();
    void onReadyRead();
    void onFinished();
    void setConnected(bool c);
    void scheduleReconnect();

    ApiClient *m_api;
    QStringList m_topics;
    QPointer<QNetworkReply> m_reply;
    SseParser m_parser;
    QTimer m_retry;
    QTimer m_watchdog;
    int m_failures = 0;
    int m_fastLeft = 0;
    bool m_running = false;
    bool m_connected = false;
};

}  // namespace api

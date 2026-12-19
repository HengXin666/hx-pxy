// 网速测试: GET /speedtest (SSE) through one node, with the live rate history for a graph. One test at a time;
// cancel() closes the stream, which cancels the download in hx-pxyd. docs/CLIENT_API.md §3.5.
#pragma once

#include <QList>
#include <QObject>
#include <QPointer>

#include "api/sse_parser.h"

class QNetworkReply;
class UiPrefs;
namespace api {
class ApiClient;
}

class SpeedTest : public QObject {
    Q_OBJECT
    Q_PROPERTY(QString state READ state NOTIFY changed)  // idle | running | done | error | canceled
    Q_PROPERTY(bool running READ running NOTIFY changed)
    Q_PROPERTY(QString target READ target NOTIFY changed)  // what was asked (node or group)
    Q_PROPERTY(QString node READ node NOTIFY changed)      // the node actually tested
    Q_PROPERTY(double rate READ rate NOTIFY changed)       // bytes/s, the latest window
    Q_PROPERTY(double average READ average NOTIFY changed)
    Q_PROPERTY(double peak READ peak NOTIFY changed)
    Q_PROPERTY(double bytes READ bytes NOTIFY changed)
    Q_PROPERTY(int elapsedMs READ elapsedMs NOTIFY changed)
    Q_PROPERTY(int ttfbMs READ ttfbMs NOTIFY changed)
    Q_PROPERTY(double progress READ progress NOTIFY changed)  // 0..1 toward the byte or time cap
    Q_PROPERTY(QList<qreal> series READ series NOTIFY changed)
    Q_PROPERTY(QString message READ message NOTIFY changed)   // error text, or how it ended
public:
    SpeedTest(api::ApiClient *api, UiPrefs *prefs, QObject *parent = nullptr);
    ~SpeedTest() override;

    Q_INVOKABLE void start(const QString &proxy);
    Q_INVOKABLE void cancel();
    Q_INVOKABLE void reset();

    QString state() const { return m_state; }
    bool running() const { return m_state == QLatin1String("running"); }
    QString target() const { return m_target; }
    QString node() const { return m_node; }
    double rate() const { return m_rate; }
    double average() const { return m_avg; }
    double peak() const { return m_peak; }
    double bytes() const { return m_bytes; }
    int elapsedMs() const { return m_elapsed; }
    int ttfbMs() const { return m_ttfb; }
    double progress() const;
    QList<qreal> series() const { return m_series; }
    QString message() const { return m_message; }

    // Applies one SSE event (start / progress / done / error); public for tests.
    void handleEvent(const QByteArray &name, const QByteArray &data);

signals:
    void changed();
    void finished(bool ok, const QString &text);

private:
    void onReadyRead();
    void onFinished();
    void finish(const QString &state, const QString &message);

    api::ApiClient *m_api;
    UiPrefs *m_prefs;
    QPointer<QNetworkReply> m_reply;
    api::SseParser m_parser;
    QString m_state = QStringLiteral("idle");
    QString m_target, m_node, m_message;
    double m_rate = 0, m_avg = 0, m_peak = 0, m_bytes = 0;
    double m_maxBytes = 0;
    int m_maxSeconds = 0, m_elapsed = 0, m_ttfb = 0;
    QList<qreal> m_series;
};

#include "core/speed_test.h"

#include <QJsonDocument>
#include <QJsonObject>
#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <QUrlQuery>

#include "api/api_client.h"
#include "core/error_text.h"
#include "core/format.h"
#include "core/view_prefs.h"

SpeedTest::SpeedTest(api::ApiClient *api, UiPrefs *prefs, QObject *parent) : QObject(parent), m_api(api), m_prefs(prefs) {}

SpeedTest::~SpeedTest() {
    if (m_reply) m_reply->abort();
}

double SpeedTest::progress() const {
    double p = 0;
    if (m_maxBytes > 0) p = std::max(p, m_bytes / m_maxBytes);
    if (m_maxSeconds > 0) p = std::max(p, m_elapsed / (m_maxSeconds * 1000.0));
    if (m_state == QLatin1String("done")) p = 1;
    return std::clamp(p, 0.0, 1.0);
}

void SpeedTest::reset() {
    if (running()) return;
    m_state = QStringLiteral("idle");
    m_target.clear();
    m_node.clear();
    m_message.clear();
    m_rate = m_avg = m_peak = m_bytes = 0;
    m_elapsed = m_ttfb = 0;
    m_series.clear();
    emit changed();
}

void SpeedTest::start(const QString &proxy) {
    if (running() || proxy.isEmpty()) return;
    reset();
    m_target = proxy;
    m_state = QStringLiteral("running");
    m_parser.reset();
    QUrlQuery q;
    q.addQueryItem(QStringLiteral("proxy"), proxy);
    if (m_prefs) {
        q.addQueryItem(QStringLiteral("url"), m_prefs->speedTestUrl());
        q.addQueryItem(QStringLiteral("maxSeconds"), QString::number(m_prefs->speedTestSeconds()));
        q.addQueryItem(QStringLiteral("maxBytes"), QString::number(qint64(m_prefs->speedTestMaxMB()) * 1000 * 1000));
    }
    // QUrlQuery leaves '&' and '=' inside values alone; the test URL carries its own query, so encode it fully
    QString query;
    for (const auto &[k, v] : q.queryItems(QUrl::FullyDecoded))
        query += (query.isEmpty() ? QString() : QStringLiteral("&")) + k + QLatin1Char('=') + QString::fromLatin1(QUrl::toPercentEncoding(v));
    QNetworkRequest req = m_api->request(QStringLiteral("/speedtest?") + query);
    req.setRawHeader("Accept", "text/event-stream");
    req.setTransferTimeout(0);
    m_reply = m_api->network()->get(req);
    connect(m_reply, &QNetworkReply::readyRead, this, &SpeedTest::onReadyRead);
    connect(m_reply, &QNetworkReply::finished, this, &SpeedTest::onFinished);
    emit changed();
}

void SpeedTest::cancel() {
    if (!running()) return;
    finish(QStringLiteral("canceled"), QStringLiteral("已取消"));
}

void SpeedTest::onReadyRead() {
    if (!m_reply) return;
    const int status = m_reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
    if (status != 200) return;  // the error body is read in onFinished
    for (const auto &e : m_parser.feed(m_reply->readAll())) handleEvent(e.event, e.data);
}

void SpeedTest::onFinished() {
    QNetworkReply *reply = m_reply;
    if (!reply) return;
    if (running()) {
        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        if (status != 200) {
            QString code, message;
            api::Reply::parseError(reply->readAll(), &code, &message);
            if (status == 0) code = QStringLiteral("network");
            finish(QStringLiteral("error"), errtext::forCode(code.isEmpty() ? QStringLiteral("http_%1").arg(status) : code,
                                                             message.isEmpty() ? reply->errorString() : message));
        } else {
            for (const auto &e : m_parser.feed(reply->readAll())) handleEvent(e.event, e.data);
            if (running()) finish(QStringLiteral("error"), QStringLiteral("测速连接中断"));
        }
    }
    reply->deleteLater();
}

void SpeedTest::handleEvent(const QByteArray &name, const QByteArray &data) {
    const QJsonObject o = QJsonDocument::fromJson(data).object();
    if (name == "start") {
        m_node = o.value("node").toString();
        m_maxBytes = o.value("maxBytes").toDouble();
        m_maxSeconds = o.value("maxSeconds").toInt();
    } else if (name == "progress") {
        m_bytes = o.value("bytes").toDouble();
        m_elapsed = o.value("elapsedMs").toInt();
        m_rate = o.value("bytesPerSec").toDouble();
        m_avg = o.value("avgBytesPerSec").toDouble();
        m_peak = std::max(m_peak, m_rate);
        m_series << m_rate;
        if (m_series.size() > 400) m_series.removeFirst();
    } else if (name == "done") {
        m_bytes = o.value("bytes").toDouble();
        m_elapsed = o.value("elapsedMs").toInt();
        m_ttfb = o.value("ttfbMs").toInt();
        m_avg = o.value("avgBytesPerSec").toDouble();
        m_peak = std::max(m_peak, o.value("peakBytesPerSec").toDouble());
        m_rate = m_avg;
        const QString reason = o.value("reason").toString();
        finish(QStringLiteral("done"), reason == QLatin1String("size_cap")   ? QStringLiteral("达到下载上限")
                                       : reason == QLatin1String("time_cap") ? QStringLiteral("达到时间上限")
                                                                             : QStringLiteral("文件下载完成"));
        return;
    } else if (name == "error") {
        const QString code = o.value("code").toString();
        finish(code == QLatin1String("canceled") ? QStringLiteral("canceled") : QStringLiteral("error"),
               code == QLatin1String("speedtest_failed") ? QStringLiteral("测速失败: %1").arg(o.value("message").toString())
                                                        : o.value("message").toString());
        return;
    }
    emit changed();
}

void SpeedTest::finish(const QString &state, const QString &message) {
    m_state = state;
    m_message = message;
    if (m_reply) {
        QNetworkReply *r = m_reply;
        m_reply = nullptr;
        r->disconnect(this);
        r->abort();
        r->deleteLater();
    }
    emit changed();
    const bool ok = state == QLatin1String("done");
    emit finished(ok, ok ? QStringLiteral("%1 平均 %2/s, 峰值 %3/s").arg(m_node, fmt::bytes(qint64(m_avg)), fmt::bytes(qint64(m_peak)))
                         : message);
}

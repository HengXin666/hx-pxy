#include "core/site_probe.h"

#include <QNetworkRequest>

namespace sitetest {

/**
 * Qt 客户端的「测试」页由客户端自己经本机代理端口发请求, 不走 hx-pxyd
 * .agents/notes/implemented/feature/2026-12-19-client-site-tests.md
 */
QString reasonFor(QNetworkReply::NetworkError e) {
    switch (e) {
    case QNetworkReply::ConnectionRefusedError: return QStringLiteral("refused");
    case QNetworkReply::HostNotFoundError: return QStringLiteral("dns");
    case QNetworkReply::SslHandshakeFailedError: return QStringLiteral("tls");
    case QNetworkReply::RemoteHostClosedError: return QStringLiteral("closed");
    case QNetworkReply::TimeoutError: return QStringLiteral("timeout");
    case QNetworkReply::OperationCanceledError: return QStringLiteral("canceled");
    case QNetworkReply::ProxyConnectionRefusedError:
    case QNetworkReply::ProxyConnectionClosedError:
    case QNetworkReply::ProxyNotFoundError:
    case QNetworkReply::ProxyTimeoutError:
    case QNetworkReply::ProxyAuthenticationRequiredError:
    case QNetworkReply::UnknownProxyError: return QStringLiteral("proxy");
    default: return QStringLiteral("network");
    }
}

}  // namespace sitetest

using sitetest::Outcome;
using sitetest::Result;

SiteProbe::SiteProbe(QUrl url, const QNetworkProxy &proxy, int timeoutMs, QObject *parent)
    : QObject(parent), m_url(std::move(url)), m_timeoutMs(timeoutMs) {
    m_nam.setProxy(proxy);  // NoProxy for 直连: never the environment's http_proxy
    m_nam.setRedirectPolicy(QNetworkRequest::ManualRedirectPolicy);
    m_timer.setSingleShot(true);
    connect(&m_timer, &QTimer::timeout, this, [this] {
        finish({Outcome::Timeout, 0, 0, QStringLiteral("timeout"), {}});
    });
}

SiteProbe::~SiteProbe() { drop(); }

void SiteProbe::start() {
    m_clock.start();
    m_timer.start(m_timeoutMs);  // one budget for HEAD and its GET fallback
    send(false);
}

void SiteProbe::cancel() { finish({Outcome::Canceled, 0, 0, QStringLiteral("canceled"), {}}); }

void SiteProbe::send(bool get) {
    drop();
    m_get = get;
    QNetworkRequest req(m_url);
    req.setAttribute(QNetworkRequest::CacheLoadControlAttribute, QNetworkRequest::AlwaysNetwork);
    req.setRawHeader("User-Agent", "Mozilla/5.0 (X11; Linux x86_64) hx-pxy-client");
    req.setRawHeader("Cache-Control", "no-cache");
    if (get) req.setRawHeader("Range", "bytes=0-0");
    m_reply = get ? m_nam.get(req) : m_nam.head(req);
    connect(m_reply, &QNetworkReply::metaDataChanged, this, &SiteProbe::onHeaders);
    connect(m_reply, &QNetworkReply::finished, this, &SiteProbe::onFinished);
}

void SiteProbe::onHeaders() {
    if (m_done || !m_reply) return;
    const QVariant code = m_reply->attribute(QNetworkRequest::HttpStatusCodeAttribute);
    if (!code.isValid()) return;
    const int status = code.toInt();
    if (!m_get && (status == 405 || status == 501)) {
        send(true);
        return;
    }
    finish({Outcome::Ok, qMax(1, int(m_clock.elapsed())), status, {}, {}});
}

void SiteProbe::onFinished() {
    if (m_done || !m_reply) return;
    if (m_reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).isValid()) {
        onHeaders();  // 4xx / 5xx end with an error but still answered
        return;
    }
    const QNetworkReply::NetworkError e = m_reply->error();
    const QString reason = sitetest::reasonFor(e == QNetworkReply::NoError ? QNetworkReply::UnknownNetworkError : e);
    finish({reason == QLatin1String("timeout") ? Outcome::Timeout : Outcome::Fail, 0, 0, reason,
            m_reply->errorString()});
}

void SiteProbe::finish(Result r) {
    if (m_done) return;
    m_done = true;
    m_timer.stop();
    drop();
    emit finished(r);
}

void SiteProbe::drop() {
    if (!m_reply) return;
    QNetworkReply *reply = m_reply;
    m_reply = nullptr;
    reply->disconnect(this);
    reply->abort();
    reply->deleteLater();
}

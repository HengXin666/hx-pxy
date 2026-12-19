#include "core/exit_ip.h"

#include <QJsonDocument>
#include <QJsonObject>
#include <QNetworkProxy>
#include <QNetworkReply>
#include <QNetworkRequest>

/**
 * 概览的出口 IP 由客户端经混合端口按需查询, 不轮询
 * .agents/notes/implemented/feature/2026-12-19-client-exit-ip.md
 */
ExitIpProbe::ExitIpProbe(QObject *parent) : QObject(parent) {
    const QString env = qEnvironmentVariable("HX_PXY_EXIT_IP_URL");
    m_direct = !env.isEmpty();
    m_url = m_direct ? env : QStringLiteral("https://api.ip.sb/geoip");
}

void ExitIpProbe::setProxyHost(const QString &h) {
    if (h == m_proxyHost) return;
    m_proxyHost = h;
    emit configChanged();
}

void ExitIpProbe::setProxyPort(int p) {
    if (p == m_proxyPort) return;
    m_proxyPort = p;
    emit configChanged();
}

void ExitIpProbe::setUrl(const QString &u) {
    if (u == m_url) return;
    m_url = u;
    emit configChanged();
}

void ExitIpProbe::setTimeoutMs(int ms) {
    if (ms == m_timeoutMs) return;
    m_timeoutMs = ms;
    emit configChanged();
}

void ExitIpProbe::refresh() {
    if (m_reply) {
        QNetworkReply *old = m_reply;
        m_reply = nullptr;
        old->disconnect(this);
        old->abort();
        old->deleteLater();
    }
    if (!m_direct && m_proxyPort > 0)
        m_nam.setProxy(QNetworkProxy(QNetworkProxy::HttpProxy, m_proxyHost, quint16(m_proxyPort)));
    else
        m_nam.setProxy(QNetworkProxy::NoProxy);
    QNetworkRequest req{QUrl(m_url)};
    req.setTransferTimeout(m_timeoutMs);
    req.setRawHeader("Accept", "application/json");
    req.setHeader(QNetworkRequest::UserAgentHeader, QStringLiteral("hx-pxy-client"));
    QNetworkReply *reply = m_nam.get(req);
    m_reply = reply;
    connect(reply, &QNetworkReply::finished, this, [this, reply] { finished(reply); });
    m_error.clear();
    emit changed();
}

void ExitIpProbe::finished(QNetworkReply *reply) {
    reply->deleteLater();
    if (reply != m_reply) return;
    m_reply = nullptr;
    const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
    if (reply->error() == QNetworkReply::OperationCanceledError || reply->error() == QNetworkReply::TimeoutError)
        m_error = QStringLiteral("查询超时");
    else if (reply->error() != QNetworkReply::NoError)
        m_error = status > 0 ? QStringLiteral("查询失败 (HTTP %1)").arg(status) : QStringLiteral("查询失败");
    else if (!parse(reply->readAll()))
        m_error = QStringLiteral("返回格式无法识别");
    emit changed();
}

bool ExitIpProbe::parse(const QByteArray &body) {
    const QJsonObject o = QJsonDocument::fromJson(body).object();
    // ip.sb: ip, country, country_code, city, isp, asn (number), timezone
    // ip-api: query, country, countryCode, city, isp, as ("AS123 Name"), timezone
    const QString ip = o.value("ip").toString(o.value("query").toString());
    if (ip.isEmpty()) return false;
    m_ip = ip;
    m_country = o.value("country").toString();
    m_countryCode = o.value("country_code").toString(o.value("countryCode").toString()).toUpper();
    m_city = o.value("city").toString();
    m_isp = o.value("isp").toString(o.value("organization").toString(o.value("org").toString()));
    const QJsonValue asn = o.value("asn");
    if (asn.isDouble()) m_asn = QStringLiteral("AS%1").arg(qint64(asn.toDouble()));
    else m_asn = o.value("as").toString().section(QLatin1Char(' '), 0, 0);
    m_timezone = o.value("timezone").toString();
    return true;
}

QString ExitIpProbe::mask(const QString &ip) {
    if (ip.isEmpty()) return {};
    if (ip.contains(QLatin1Char(':'))) {
        const QStringList p = ip.split(QLatin1Char(':'));
        return p.value(0) + QLatin1Char(':') + p.value(1) + QStringLiteral(":*");
    }
    const QStringList p = ip.split(QLatin1Char('.'));
    if (p.size() != 4) return QStringLiteral("***");
    return p[0] + QLatin1Char('.') + p[1] + QStringLiteral(".*.*");
}

QString ExitIpProbe::flag(const QString &countryCode) {
    if (countryCode.size() != 2) return {};
    QString out;
    for (QChar ch : countryCode.toUpper()) {
        if (ch < QLatin1Char('A') || ch > QLatin1Char('Z')) return {};
        const char32_t cp = 0x1F1E6 + (ch.unicode() - 'A');
        out += QString::fromUcs4(&cp, 1);
    }
    return out;
}

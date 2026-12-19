// 出口 IP: one GET to a geo-IP service through the mixed port, so the answer is the address sites see for the
// current node. Only on demand (first show, the refresh button, a node change): no polling.
// Answers of https://api.ip.sb/geoip and http://ip-api.com/json are both understood.
// HX_PXY_EXIT_IP_URL replaces the service and goes direct (tests, the mock's /mock/geoip).
#pragma once

#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <QObject>
#include <QPointer>


class ExitIpProbe : public QObject {
    Q_OBJECT
    // where the mixed port listens; port 0 = no proxy (straight out, the machine's own address)
    Q_PROPERTY(QString proxyHost READ proxyHost WRITE setProxyHost NOTIFY configChanged)
    Q_PROPERTY(int proxyPort READ proxyPort WRITE setProxyPort NOTIFY configChanged)
    Q_PROPERTY(QString url READ url WRITE setUrl NOTIFY configChanged)
    Q_PROPERTY(int timeoutMs READ timeoutMs WRITE setTimeoutMs NOTIFY configChanged)
    Q_PROPERTY(bool loading READ loading NOTIFY changed)
    Q_PROPERTY(bool valid READ valid NOTIFY changed)
    Q_PROPERTY(QString ip READ ip NOTIFY changed)
    Q_PROPERTY(QString maskedIp READ maskedIp NOTIFY changed)
    Q_PROPERTY(QString country READ country NOTIFY changed)
    Q_PROPERTY(QString countryCode READ countryCode NOTIFY changed)
    Q_PROPERTY(QString city READ city NOTIFY changed)
    Q_PROPERTY(QString isp READ isp NOTIFY changed)
    Q_PROPERTY(QString asn READ asn NOTIFY changed)
    Q_PROPERTY(QString timezone READ timezone NOTIFY changed)
    Q_PROPERTY(QString error READ error NOTIFY changed)
public:
    explicit ExitIpProbe(QObject *parent = nullptr);

    QString proxyHost() const { return m_proxyHost; }
    void setProxyHost(const QString &h);
    int proxyPort() const { return m_proxyPort; }
    void setProxyPort(int p);
    QString url() const { return m_url; }
    void setUrl(const QString &u);
    int timeoutMs() const { return m_timeoutMs; }
    void setTimeoutMs(int ms);

    bool loading() const { return m_reply != nullptr; }
    bool valid() const { return !m_ip.isEmpty(); }
    QString ip() const { return m_ip; }
    QString maskedIp() const { return mask(m_ip); }
    QString country() const { return m_country; }
    QString countryCode() const { return m_countryCode; }
    QString city() const { return m_city; }
    QString isp() const { return m_isp; }
    QString asn() const { return m_asn; }
    QString timezone() const { return m_timezone; }
    QString error() const { return m_error; }

    // Starts a lookup; a running one is dropped. The last answer stays shown until the new one lands.
    Q_INVOKABLE void refresh();

    // 203.0.113.47 -> 203.0.*.*; 2001:db8:1:2::5 -> 2001:db8:*
    static QString mask(const QString &ip);
    // the flag emoji of an ISO 3166 code ("JP" -> 🇯🇵), "" when not two letters
    Q_INVOKABLE static QString flag(const QString &countryCode);

signals:
    void configChanged();
    void changed();

private:
    void finished(QNetworkReply *reply);
    bool parse(const QByteArray &body);

    QNetworkAccessManager m_nam;
    QPointer<QNetworkReply> m_reply;
    QString m_proxyHost = QStringLiteral("127.0.0.1");
    int m_proxyPort = 0;
    QString m_url;
    bool m_direct = false;  // HX_PXY_EXIT_IP_URL set
    int m_timeoutMs = 8000;
    QString m_ip, m_country, m_countryCode, m_city, m_isp, m_asn, m_timezone, m_error;
};

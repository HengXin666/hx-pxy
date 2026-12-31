// 泄露检测: POST /leak-check and PUT /strict-mode (docs/CLIENT_API.md §3.11). The daemon only reads when it checks, so
// the page also works while Clash Verge owns the TUN; strict mode is stored and takes effect only under hx-pxy's own
// TUN. Created by LeakPage.qml with the backend; the parsing is static and unit-tested (tests/test_leak_check.cpp).
#pragma once

#include <QJsonObject>
#include <QList>
#include <QObject>
#include <QPointer>
#include <QVariantList>
#include <QVariantMap>

class QNetworkReply;
namespace api {
class ApiClient;
}

class LeakCheck : public QObject {
    Q_OBJECT
    // the Backend whose ApiClient the checks go through
    Q_PROPERTY(QObject *backend READ backend WRITE setBackend NOTIFY changed)
    Q_PROPERTY(bool running READ running NOTIFY changed)
    Q_PROPERTY(bool done READ done NOTIFY changed)
    Q_PROPERTY(bool leaking READ leaking NOTIFY changed)
    Q_PROPERTY(QString tunOwner READ tunOwner NOTIFY changed)       // hx-pxy | foreign | none
    Q_PROPERTY(QString ownerText READ ownerText NOTIFY changed)     // one line for the page subtitle
    // [{hop, label, severity}] app → tun → rule → group → node → exit
    Q_PROPERTY(QVariantList path READ path NOTIFY changed)
    // [{id, hop, severity, title, detail}], leaks first
    Q_PROPERTY(QVariantList findings READ findings NOTIFY changed)
    // [{process, connections, direct, udpFallback}]
    Q_PROPERTY(QVariantList processes READ processes NOTIFY changed)
    // [{id, name, rule, chain: [..], nodeUdp: -1 unknown | 0 | 1, exit, severity, detail}] tcp udp quic dns doh ipv6
    Q_PROPERTY(QVariantList protocols READ protocols NOTIFY changed)
    // the result as the page draws it (leak_view.h): seven check cards, the path once overall and once per
    // protocol with the leaking hops marked, and the one-click fix
    Q_PROPERTY(QVariantList checks READ checks NOTIFY changed)
    Q_PROPERTY(QVariantList chains READ chains NOTIFY changed)
    Q_PROPERTY(QVariantMap fix READ fix NOTIFY changed)
    // the proxied exits (TCP and UDP through hx-diag) were skipped: the diagnosis listener is not open yet
    Q_PROPERTY(bool proxySkipped READ proxySkipped NOTIFY changed)
    Q_PROPERTY(int leakCount READ leakCount NOTIFY changed)
    Q_PROPERTY(int warnCount READ warnCount NOTIFY changed)
    Q_PROPERTY(bool strictEnabled READ strictEnabled NOTIFY changed)
    Q_PROPERTY(QString strictIpv6 READ strictIpv6 NOTIFY changed)   // block | proxy
    Q_PROPERTY(bool strictActive READ strictActive NOTIFY changed)
    Q_PROPERTY(bool strictBusy READ strictBusy NOTIFY changed)
    Q_PROPERTY(QString error READ error NOTIFY changed)
public:
    struct Hop {
        QString hop, label, severity;
    };
    struct Finding {
        QString id, hop, severity, title, detail;
    };
    struct Process {
        QString name;
        int connections = 0, direct = 0, udpFallback = 0;
    };
    struct Protocol {
        QString id, name, rule, exit, severity, detail;
        QStringList chain;
        int nodeUdp = -1;
    };
    struct Exit {
        QString ip, location, error;
        bool ok = false, skipped = false;
    };
    struct Route {
        QString target, interface;
    };
    struct Result {
        bool leaking = false, strictActive = false, strictEnabled = false;
        QString tunOwner, strictIpv6;
        QStringList foreignTun;
        QList<Hop> path;
        QList<Finding> findings;
        QList<Process> processes;
        QList<Protocol> protocols;
        Exit self, selfIpv6, selfUdp, proxy, proxyUdp;
        QString dnsResolver, timeZone, country, language;
        QList<Route> routes;
        bool proxySkipped = false;
        bool valid = false;
    };

    explicit LeakCheck(QObject *parent = nullptr);
    ~LeakCheck() override;

    QObject *backend() const { return m_backend; }
    void setBackend(QObject *backend);
    // for tests and the backend: the client every request uses
    void setApi(api::ApiClient *api) { m_api = api; }

    Q_INVOKABLE void start();
    // opens the diagnosis listener with one diagnosis (one config apply, the user's click), then checks, so the
    // proxied TCP and UDP exits are measured
    Q_INVOKABLE void startWithProxy();
    // stores strict mode (ipv6 block | proxy), then checks again so the page shows its effect
    Q_INVOKABLE void setStrict(bool enabled, const QString &ipv6);
    // reads the stored strict mode from GET /status before the first check
    Q_INVOKABLE void loadStrict();

    bool running() const { return !m_reply.isNull() || m_preparing; }
    bool done() const { return m_result.valid; }
    bool leaking() const { return m_result.leaking; }
    QString tunOwner() const { return m_result.tunOwner; }
    QString ownerText() const { return ownerLine(m_result); }
    QVariantList path() const;
    QVariantList findings() const;
    QVariantList processes() const;
    QVariantList protocols() const;
    QVariantList checks() const;
    QVariantList chains() const;
    QVariantMap fix() const;
    // runs the fix() kind: strict turns strict mode on, proxy opens the diagnosis listener, tun the TUN
    Q_INVOKABLE void applyFix();
    bool proxySkipped() const { return m_result.proxySkipped; }
    int leakCount() const { return count(QStringLiteral("leak")); }
    int warnCount() const { return count(QStringLiteral("warn")); }
    bool strictEnabled() const { return m_strictEnabled; }
    QString strictIpv6() const { return m_strictIpv6; }
    bool strictActive() const { return m_result.strictActive; }
    bool strictBusy() const { return m_strictBusy; }
    QString error() const { return m_error; }

    static Result parse(const QJsonObject &o);
    static QString ownerLine(const Result &r);
    static QString hopLabel(const QString &hop);
    // Shows a parsed answer; public for tests.
    void apply(const Result &r);

signals:
    void changed();

private:
    void onFinished();
    int count(const QString &severity) const;
    void readStrict(const QJsonObject &status);

    QPointer<QObject> m_backend;
    api::ApiClient *m_api = nullptr;
    QPointer<QNetworkReply> m_reply;
    Result m_result;
    bool m_strictEnabled = false, m_strictBusy = false, m_preparing = false;
    QString m_strictIpv6 = QStringLiteral("block");
    QString m_error;
};

// 测试 page model: brand tiles that check whether a site answers, and how fast, through the client's proxy
// port (or directly, to compare). One row per item; results update their row in place. Nothing runs until
// test() / testAll(); at most `concurrency` requests at once, each bounded by timeoutMs; cancel() stops all.
// Items (add / edit / remove / reorder / restore defaults) persist in AppSettings; results do not.
// Wiring (main.cpp): constructed with AppSettings, fed the proxy port from ClientStatus, context property
// `siteTester`. Why it tests from the client: .agents/notes/implemented/feature/2026-12-19-client-site-tests.md
#pragma once

#include <QAbstractListModel>
#include <QDateTime>
#include <QHash>
#include <QNetworkProxy>
#include <QStringList>

#include "core/site_items.h"
#include "core/site_probe.h"

class AppSettings;

class SiteTester : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int count READ count NOTIFY countChanged)
    Q_PROPERTY(bool running READ running NOTIFY progressChanged)
    Q_PROPERTY(int pending READ pending NOTIFY progressChanged)  // queued + in flight
    Q_PROPERTY(int okCount READ okCount NOTIFY resultsChanged)
    Q_PROPERTY(int testedCount READ testedCount NOTIFY resultsChanged)
    Q_PROPERTY(int timeoutMs READ timeoutMs WRITE setTimeoutMs NOTIFY timeoutMsChanged)
    Q_PROPERTY(bool viaProxy READ viaProxy WRITE setViaProxy NOTIFY routeChanged)
    Q_PROPERTY(int proxyPort READ proxyPort NOTIFY routeChanged)
    Q_PROPERTY(bool customized READ customized NOTIFY countChanged)  // the list differs from the defaults
public:
    enum Roles {
        IdRole = Qt::UserRole + 1,
        NameRole,
        UrlRole,
        HostRole,
        BrandRole,
        StateRole,       // "result" in QML: idle | ok | fail | timeout, the last finished one
        DelayRole,       // ms for ok, else 0
        HttpStatusRole,  // ok only
        ReasonRole,      // fail / timeout reason code (site_probe.h)
        DetailRole,
        BusyRole,        // queued or in flight
        TestedAtRole,
    };
    static constexpr int kDefaultConcurrency = 6;
    static constexpr int kDefaultTimeoutMs = 5000;

    explicit SiteTester(AppSettings *settings = nullptr, QObject *parent = nullptr);
    ~SiteTester() override;

    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    int count() const { return int(m_rows.size()); }
    bool running() const { return pending() > 0; }
    int pending() const { return int(m_queue.size() + m_running.size()); }
    int okCount() const;
    int testedCount() const;
    int timeoutMs() const { return m_timeoutMs; }
    void setTimeoutMs(int ms);
    bool viaProxy() const { return m_viaProxy; }
    void setViaProxy(bool on);
    int proxyPort() const { return m_proxy.port(); }
    bool customized() const;
    QList<SiteItem> items() const;

    // The proxy 经代理 tests go through (127.0.0.1:<mixed port>, HttpProxy); port 0 = none, they fail "noproxy".
    void setProxy(const QString &host, int port, QNetworkProxy::ProxyType type = QNetworkProxy::HttpProxy);
    void setConcurrency(int n) { m_concurrency = qMax(1, n); }

    Q_INVOKABLE void test(int row);
    Q_INVOKABLE void testAll();
    Q_INVOKABLE void cancel();
    // false (and nothing changes) when the name is empty or the URL is not http(s)
    Q_INVOKABLE bool add(const QString &name, const QString &url, const QString &brand = {});
    Q_INVOKABLE bool update(int row, const QString &name, const QString &url, const QString &brand = {});
    Q_INVOKABLE void remove(int row);
    Q_INVOKABLE void move(int from, int to);
    Q_INVOKABLE void restoreDefaults();
    Q_INVOKABLE bool validUrl(const QString &url) const { return siteitems::validUrl(url); }

    // Screenshot mode only: plausible finished results (the mock has no internet), one tile still testing.
    void seedDemo();

signals:
    void countChanged();
    void progressChanged();
    void resultsChanged();
    void timeoutMsChanged();
    void routeChanged();
    void allFinished();

private:
    struct Row {
        Row() = default;
        explicit Row(SiteItem i) : item(std::move(i)) {}
        SiteItem item;
        QString state = QStringLiteral("idle");
        int delay = 0, httpStatus = 0;
        QString reason, detail;
        bool busy = false;
        QDateTime at;
    };
    int rowOf(const QString &id) const;
    void enqueue(int row);
    void pump();
    void onResult(const QString &id, const sitetest::Result &r);
    void abortRow(const QString &id);
    void touch(int row);
    void persist();

    AppSettings *m_settings;
    QList<Row> m_rows;
    QStringList m_queue;                  // ids waiting
    QHash<QString, SiteProbe *> m_running;  // id -> probe in flight
    QNetworkProxy m_proxy{QNetworkProxy::HttpProxy, QStringLiteral("127.0.0.1"), 0};
    int m_concurrency = kDefaultConcurrency;
    int m_timeoutMs = kDefaultTimeoutMs;
    bool m_viaProxy = true;
    bool m_pumping = false;
};

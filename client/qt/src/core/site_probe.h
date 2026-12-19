// One 测试 page request: HEAD the URL (GET with Range: bytes=0-0 when HEAD is refused with 405 / 501) through a
// given proxy or none, and time it to the response headers. Any HTTP status counts as reachable; redirects are
// not followed (a 301 already proves the path works). Its own QNetworkAccessManager, so every test opens a
// fresh connection instead of timing a warm one from the previous run.
#pragma once

#include <QElapsedTimer>
#include <QNetworkAccessManager>
#include <QNetworkProxy>
#include <QNetworkReply>
#include <QObject>
#include <QPointer>
#include <QTimer>
#include <QUrl>

namespace sitetest {

enum class Outcome { Ok, Fail, Timeout, Canceled };

struct Result {
    Outcome outcome = Outcome::Fail;
    int ms = 0;          // to the response headers, Ok only
    int httpStatus = 0;  // Ok only
    // Fail reason: refused | dns | tls | proxy | closed | network | noproxy; "timeout" / "canceled" otherwise
    QString reason;
    QString detail;      // Qt's error text, for the tooltip
};

// Reason code for a failed reply (the error table above). Public for tests.
QString reasonFor(QNetworkReply::NetworkError e);

}  // namespace sitetest

class SiteProbe : public QObject {
    Q_OBJECT
public:
    SiteProbe(QUrl url, const QNetworkProxy &proxy, int timeoutMs, QObject *parent = nullptr);
    ~SiteProbe() override;

    void start();
    // Stops now and reports Canceled.
    void cancel();

signals:
    // Exactly once per started probe.
    void finished(const sitetest::Result &r);

private:
    void send(bool get);
    void onHeaders();
    void onFinished();
    void finish(sitetest::Result r);
    void drop();

    QUrl m_url;
    int m_timeoutMs;
    QNetworkAccessManager m_nam;
    QPointer<QNetworkReply> m_reply;
    QElapsedTimer m_clock;
    QTimer m_timer;
    bool m_get = false, m_done = false;
};

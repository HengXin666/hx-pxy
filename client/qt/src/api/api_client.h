// REST client for /api/v1/client (docs/CLIENT_API.md): bearer token, JSON in C++, error codes, If-Match on writes.
#pragma once

#include <QByteArray>
#include <QJsonDocument>
#include <QNetworkRequest>
#include <QObject>
#include <QPointer>
#include <QUrl>
#include <functional>

class QNetworkAccessManager;
class QNetworkReply;

namespace api {

struct Reply {
    int status = 0;     // HTTP status; 0 = transport error
    QString code;       // error slug from {"error":{"code"}}; "network" for transport errors
    QString message;    // human text, only for display
    QByteArray body;
    bool ok() const { return status >= 200 && status < 300; }
    QJsonDocument json() const { return QJsonDocument::fromJson(body); }

    // Splits an error body into code + message; accepts {"error":{...}} and the short {"code":...} form.
    static void parseError(const QByteArray &body, QString *code, QString *message);
};

class ApiClient : public QObject {
    Q_OBJECT
public:
    using Callback = std::function<void(const Reply &)>;

    explicit ApiClient(QObject *parent = nullptr);

    void setBaseUrl(const QString &url);
    QString baseUrl() const { return m_base; }
    void setToken(const QByteArray &token) { m_token = token; }
    bool hasToken() const { return !m_token.isEmpty(); }
    QByteArray token() const { return m_token; }
    // Path prefix after the base URL: /api/v1/client (default) or /api/v1 for the server routes (节点 page).
    void setPrefix(const QString &prefix) { m_prefix = prefix; }

    // Last revision the daemon reported. Authoritative sources (state event, GET /status) set it;
    // response headers only move it forward, so a late reply cannot roll it back.
    quint64 revision() const { return m_revision; }
    void setRevision(quint64 r);

    QNetworkRequest request(const QString &path) const;
    QNetworkAccessManager *network() const { return m_nam; }

    // `context` guards the callback: when it is destroyed the callback is not run.
    void get(const QString &path, QObject *context, Callback cb);
    // Writes to §3 resources carry If-Match; pass ifMatch=false for actions that change no revisioned state
    // (delay tests, closing connections), so they never fail with revision_conflict.
    void sendJson(const QByteArray &method, const QString &path, const QJsonDocument &body, QObject *context,
                  Callback cb, bool ifMatch = true);
    void sendText(const QByteArray &method, const QString &path, const QString &text, QObject *context, Callback cb);
    void del(const QString &path, QObject *context, Callback cb, bool ifMatch = true);

    // Percent-encodes one path segment (group names carry CJK and emoji).
    static QString seg(const QString &s);

signals:
    void revisionChanged(quint64 revision);
    void unauthorized();

private:
    void send(const QByteArray &method, const QString &path, const QByteArray &body, const QByteArray &contentType,
              QObject *context, Callback cb, bool ifMatch);
    void finish(QNetworkReply *reply, QObject *context, const Callback &cb);

    QNetworkAccessManager *m_nam;
    QString m_base;
    QByteArray m_token;
    QString m_prefix = QStringLiteral("/api/v1/client");
    quint64 m_revision = 0;
};

}  // namespace api

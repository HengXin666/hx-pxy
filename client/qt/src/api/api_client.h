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

    // The connection target of the server routes (docs/CLIENT_UNIFY.md §6.3 Target): this daemon's /api/v1, or a
    // remote managed through it at /api/v1/remotes/{id}/api. `publicBase` is where the target's token-addressed
    // routes (/sub/<token>) are fetched: unused for this daemon (its own base), the remote's https URL, or empty
    // when the remote is only reachable through the daemon's ssh tunnel. Set on the main client; pages follow it.
    void setServerTarget(const QString &remoteId, const QString &publicBase);
    QString serverPrefix() const;
    bool serverRemote() const { return !m_remoteId.isEmpty(); }
    QString serverRemoteId() const { return m_remoteId; }
    QString serverPublicBase() const { return serverRemote() ? m_remotePublic : m_base; }
    // Copies base URL, token and the server prefix of `main`: what every server page does before a request.
    void followServer(const ApiClient &main);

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
    QString m_remoteId;
    QString m_remotePublic;
    quint64 m_revision = 0;
};

}  // namespace api

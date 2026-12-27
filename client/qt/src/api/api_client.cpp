#include "api/api_client.h"

#include <QJsonObject>
#include <QNetworkAccessManager>
#include <QNetworkReply>

namespace api {

namespace {
constexpr int kTimeoutMs = 15000;
// A write can restart the data plane (mode, TUN, profile switch); the daemon finishes or rolls it back within
// bounded time whatever we do, so waiting gets its real answer instead of an "unreachable" guess at 15 s.
constexpr int kWriteTimeoutMs = 95000;
}  // namespace

void Reply::parseError(const QByteArray &body, QString *code, QString *message) {
    const QJsonObject o = QJsonDocument::fromJson(body).object();
    const QJsonObject e = o.value("error").isObject() ? o.value("error").toObject() : o;
    *code = e.value("code").toString();
    *message = e.value("message").toString();
}

ApiClient::ApiClient(QObject *parent) : QObject(parent), m_nam(new QNetworkAccessManager(this)) {
    m_nam->setAutoDeleteReplies(true);
}

void ApiClient::setBaseUrl(const QString &url) {
    m_base = url;
    while (m_base.endsWith('/')) m_base.chop(1);
}

void ApiClient::setServerTarget(const QString &remoteId, const QString &publicBase) {
    m_remoteId = remoteId;
    m_remotePublic = publicBase;
    while (m_remotePublic.endsWith('/')) m_remotePublic.chop(1);
}

QString ApiClient::serverPrefix() const {
    return m_remoteId.isEmpty() ? QStringLiteral("/api/v1") : QStringLiteral("/api/v1/remotes/") + seg(m_remoteId) + QStringLiteral("/api");
}

void ApiClient::followServer(const ApiClient &main) {
    setBaseUrl(main.baseUrl());
    setToken(main.token());
    setPrefix(main.serverPrefix());
}

void ApiClient::setRevision(quint64 r) {
    if (r == m_revision) return;
    m_revision = r;
    emit revisionChanged(r);
}

QString ApiClient::seg(const QString &s) { return QString::fromLatin1(QUrl::toPercentEncoding(s)); }

QNetworkRequest ApiClient::request(const QString &path) const {
    QNetworkRequest req(QUrl(m_base + m_prefix + path));
    if (!m_token.isEmpty()) req.setRawHeader("Authorization", "Bearer " + m_token);
    req.setRawHeader("Accept", "application/json");
    req.setTransferTimeout(kTimeoutMs);
    return req;
}

void ApiClient::get(const QString &path, QObject *context, Callback cb) {
    QNetworkReply *reply = m_nam->get(request(path));
    finish(reply, context, cb);
}

void ApiClient::del(const QString &path, QObject *context, Callback cb, bool ifMatch) {
    send("DELETE", path, {}, {}, context, std::move(cb), ifMatch);
}

void ApiClient::sendJson(const QByteArray &method, const QString &path, const QJsonDocument &body, QObject *context,
                         Callback cb, bool ifMatch) {
    send(method, path, body.toJson(QJsonDocument::Compact), "application/json", context, std::move(cb), ifMatch);
}

void ApiClient::sendText(const QByteArray &method, const QString &path, const QString &text, QObject *context,
                         Callback cb) {
    send(method, path, text.toUtf8(), "text/plain; charset=utf-8", context, std::move(cb), true);
}

void ApiClient::send(const QByteArray &method, const QString &path, const QByteArray &body,
                     const QByteArray &contentType, QObject *context, Callback cb, bool ifMatch) {
    QNetworkRequest req = request(path);
    req.setTransferTimeout(kWriteTimeoutMs);
    if (!contentType.isEmpty()) req.setHeader(QNetworkRequest::ContentTypeHeader, contentType);
    // Every write carries the revision this frontend last saw; the daemon answers 409 when another frontend moved it.
    if (ifMatch) req.setRawHeader("If-Match", QByteArray::number(m_revision));
    QNetworkReply *reply = m_nam->sendCustomRequest(req, method, body);
    finish(reply, context, cb);
}

void ApiClient::finish(QNetworkReply *reply, QObject *context, const Callback &cb) {
    QPointer<QObject> guard(context);
    const bool guarded = context != nullptr;
    connect(reply, &QNetworkReply::finished, this, [this, reply, guard, guarded, cb] {
        Reply r;
        r.status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        r.body = reply->readAll();
        const QByteArray rev = reply->rawHeader("X-HX-Revision");
        if (!rev.isEmpty()) {
            bool ok = false;
            const quint64 v = rev.toULongLong(&ok);
            if (ok && v > m_revision) setRevision(v);
        }
        if (r.status == 0) {
            r.code = QStringLiteral("network");
            r.message = reply->errorString();
        } else if (!r.ok()) {
            Reply::parseError(r.body, &r.code, &r.message);
            if (r.code.isEmpty()) r.code = QStringLiteral("http_%1").arg(r.status);
            if (r.message.isEmpty()) r.message = reply->errorString();
            if (r.status == 401) emit unauthorized();
        }
        if (guarded && !guard) return;
        if (cb) cb(r);
    });
}

}  // namespace api

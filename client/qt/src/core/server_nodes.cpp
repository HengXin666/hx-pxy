#include "core/server_nodes.h"

#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>

#include "api/api_client.h"
#include "core/error_text.h"

using api::ApiClient;
using api::Reply;

ServerNodes::ServerNodes(ApiClient *main, QObject *parent)
    : QObject(parent), m_main(main), m_api(new ApiClient(this)), m_nodes(new ServerNodeModel(this)) {
    m_api->setPrefix(QStringLiteral("/api/v1"));
}

void ServerNodes::sync() {
    m_api->setBaseUrl(m_main->baseUrl());
    m_api->setToken(m_main->token());
}

void ServerNodes::setError(const QString &e) {
    if (e == m_error) return;
    m_error = e;
    emit errorChanged();
}

void ServerNodes::refresh() {
    sync();
    m_loading = true;
    emit busyChanged();
    m_api->get(QStringLiteral("/subscriptions?limit=500"), this, [this](const Reply &r) {
        if (!r.ok()) return setError(errtext::forCode(r.code, r.message));
        QVariantList list;
        for (const auto &v : r.json().object().value("items").toArray()) {
            const QJsonObject o = v.toObject();
            list << QVariantMap{{"id", o.value("id").toString()},
                                {"name", o.value("name").toString()},
                                {"type", o.value("source_type").toString()},
                                {"enabled", o.value("enabled").toBool()},
                                {"failures", o.value("consecutive_failures").toInt()}};
        }
        m_sources = list;
        emit sourcesChanged();
    });
    m_api->get(QStringLiteral("/nodes?view=summary&limit=1000"), this, [this](const Reply &r) {
        m_loading = false;
        emit busyChanged();
        if (!r.ok()) return setError(errtext::forCode(r.code, r.message));
        setError({});
        m_nodes->replace(r.json().object().value("items").toArray());
    });
}

void ServerNodes::addInline(const QString &name, const QString &text) {
    sync();
    const QJsonObject body{{"name", name},
                           {"source_type", "inline"},
                           {"source_class", "pool"},
                           {"enabled", true},
                           {"source_config", QJsonObject{{"inline", text}}}};
    m_api->sendJson("POST", QStringLiteral("/subscriptions"), QJsonDocument(body), this,
                    [this](const Reply &r) {
                        if (!r.ok()) return emit added(false, errtext::forCode(r.code, r.message));
                        const QString id = r.json().object().value("id").toString();
                        emit added(true, {});
                        if (id.isEmpty()) return refresh();
                        refreshSource(id);  // pull the nodes out of the new source right away
                    },
                    false);
}

void ServerNodes::addLinks(const QString &name, const QString &text) {
    if (text.trimmed().isEmpty()) return emit added(false, tr("没有内容"));
    addInline(name.trimmed().isEmpty() ? tr("手动节点") : name.trimmed(), text.trimmed());
}

QString ServerNodes::sshInline(const QVariantMap &form) {
    const QString host = form.value("host").toString().trimmed();
    const QString user = form.value("user").toString().trimmed();
    bool okPort = false;
    const int port = form.value("port").toString().trimmed().isEmpty() ? 22 : form.value("port").toInt(&okPort);
    if (host.isEmpty() || user.isEmpty() || (!okPort && !form.value("port").toString().trimmed().isEmpty()) ||
        port < 1 || port > 65535)
        return {};
    QString name = form.value("name").toString().trimmed();
    if (name.isEmpty()) name = user + '@' + host;
    QJsonObject proxy{{"name", name}, {"type", "ssh"}, {"server", host}, {"port", port}, {"username", user}};
    const QString password = form.value("password").toString();
    const QString key = form.value("privateKey").toString().trimmed();
    if (!password.isEmpty()) proxy.insert("password", password);
    if (!key.isEmpty()) proxy.insert("private-key", key);
    return QString::fromUtf8(QJsonDocument(QJsonObject{{"proxies", QJsonArray{proxy}}}).toJson(QJsonDocument::Indented));
}

void ServerNodes::addSsh(const QVariantMap &form) {
    const QString text = sshInline(form);
    if (text.isEmpty()) return emit added(false, tr("主机, 用户名必填, 端口 1-65535"));
    const QString name = form.value("name").toString().trimmed();
    addInline(name.isEmpty() ? QStringLiteral("SSH %1").arg(form.value("host").toString().trimmed()) : name, text);
}

void ServerNodes::refreshSource(const QString &id) {
    sync();
    m_api->sendJson("POST", QStringLiteral("/subscriptions/%1/refresh").arg(ApiClient::seg(id)), QJsonDocument(QJsonObject{}),
                    this, [this](const Reply &r) {
                        if (!r.ok()) setError(errtext::forCode(r.code, r.message));
                        refresh();
                    },
                    false);
}

void ServerNodes::removeSource(const QString &id) {
    sync();
    m_api->del(QStringLiteral("/subscriptions/%1").arg(ApiClient::seg(id)), this, [this](const Reply &r) {
        if (!r.ok()) setError(errtext::forCode(r.code, r.message));
        refresh();
    }, false);
}

void ServerNodes::checkAll() {
    const QStringList ids = m_nodes->ids();
    if (ids.isEmpty() || m_checking) return;
    sync();
    m_checking = true;
    emit busyChanged();
    QJsonArray arr;
    for (const auto &id : ids) arr << id;
    m_api->sendJson("POST", QStringLiteral("/nodes"), QJsonDocument(QJsonObject{{"node_ids", arr}}), this,
                    [this](const Reply &r) {
                        m_checking = false;
                        emit busyChanged();
                        if (!r.ok()) setError(errtext::forCode(r.code, r.message));
                        refresh();
                    },
                    false);
}

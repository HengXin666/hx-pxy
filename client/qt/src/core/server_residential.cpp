#include "core/server_residential.h"

#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>

#include "api/api_client.h"
#include "core/error_text.h"
#include "models/residential_rows.h"

using api::ApiClient;
using api::Reply;

ServerResidential::ServerResidential(ApiClient *main, QObject *parent)
    : QObject(parent),
      m_main(main),
      m_api(new ApiClient(this)),
      m_providers(new KeyedRowModel({"id", "name", "vendor", "protocol", "rotationText", "regionText", "gatewayText",
                                     "upstreamText", "sessionText", "credentials", "enabled", "version", "testText",
                                     "testing"},
                                    this)),
      m_channels(new KeyedRowModel({"id", "name", "providerText", "sticky", "modeText", "regionText", "kindText",
                                    "endpointText", "endpointWarn", "sessionText", "exitIp", "rotateCount", "version",
                                    "rotating"},
                                   this)) {
    m_api->setPrefix(QStringLiteral("/api/v1"));
}

void ServerResidential::sync() {
    m_api->setBaseUrl(m_main->baseUrl());
    m_api->setToken(m_main->token());
}

void ServerResidential::begin() {
    if (m_pending++ == 0) emit loadingChanged();
}

void ServerResidential::end() {
    if (--m_pending == 0) emit loadingChanged();
}

void ServerResidential::setError(const QString &e) {
    if (e == m_error) return;
    m_error = e;
    emit errorChanged();
}

void ServerResidential::refresh() {
    sync();
    setError({});
    begin();
    m_api->get(QStringLiteral("/proxy-groups"), this, [this](const Reply &g) {
        const QJsonArray groups = g.json().object().value("items").toArray();
        m_api->get(QStringLiteral("/residential/providers"), this, [this, groups](const Reply &r) {
            end();
            if (!r.ok()) return setError(errtext::forCode(r.code, r.message));
            applyProviders(r.json().object().value("items").toArray(), groups);
        });
    });
    begin();
    m_api->get(QStringLiteral("/residential/channels"), this, [this](const Reply &r) {
        end();
        if (!r.ok()) return setError(errtext::forCode(r.code, r.message));
        applyChannels(r.json().object().value("items").toArray());
    });
}

void ServerResidential::applyProviders(const QJsonArray &items, const QJsonArray &groups) {
    QHash<QString, QString> names;
    for (const auto &v : groups) names.insert(v.toObject().value("id").toString(), v.toObject().value("name").toString());
    QList<QVariantMap> rows;
    for (const auto &v : items) rows << residential::providerRow(v.toObject(), names);
    m_providers->replace(rows);
}

void ServerResidential::applyChannels(const QJsonArray &items) {
    QList<QVariantMap> rows;
    for (const auto &v : items) rows << residential::channelRow(v.toObject());
    m_channels->replace(rows);
}

void ServerResidential::testProvider(const QString &id) {
    sync();
    m_providers->patch(id, {{"testing", true}});
    m_api->sendJson("POST", QStringLiteral("/residential/providers/%1/test").arg(ApiClient::seg(id)),
                    QJsonDocument(QJsonObject{}), this,
                    [this, id](const Reply &r) {
                        const QString text = r.ok() ? residential::testText(r.json().object())
                                                    : errtext::forCode(r.code, r.message);
                        m_providers->patch(id, {{"testing", false}, {"testText", text}});
                        emit result(text, !r.ok() || !r.json().object().value("success").toBool());
                    },
                    false);
}

void ServerResidential::rotateChannel(const QString &id) {
    sync();
    m_channels->patch(id, {{"rotating", true}});
    m_api->sendJson("POST", QStringLiteral("/residential/channels/%1/rotate").arg(ApiClient::seg(id)),
                    QJsonDocument(QJsonObject{}), this,
                    [this, id](const Reply &r) {
                        m_channels->patch(id, {{"rotating", false}});
                        emit result(r.ok() ? residential::rotateText(r.json().object()) : errtext::forCode(r.code, r.message),
                                    !r.ok());
                        if (r.ok()) refresh();
                    },
                    false);
}

void ServerResidential::removeAt(KeyedRowModel *model, const QString &path, const QString &id) {
    const int row = model->rowOf(id);
    if (row < 0) return;
    sync();
    const int version = model->at(row).value("version").toInt();
    m_api->del(QStringLiteral("%1/%2?version=%3").arg(path, ApiClient::seg(id)).arg(version), this,
               [this](const Reply &r) {
                   if (!r.ok()) setError(errtext::forCode(r.code, r.message));
                   refresh();
               },
               false);
}

void ServerResidential::removeProvider(const QString &id) {
    removeAt(m_providers, QStringLiteral("/residential/providers"), id);
}

void ServerResidential::removeChannel(const QString &id) {
    removeAt(m_channels, QStringLiteral("/residential/channels"), id);
}

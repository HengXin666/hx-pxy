#include "core/server_residential.h"

#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>

#include "api/api_client.h"
#include "core/error_text.h"
#include "models/residential_form.h"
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

void ServerResidential::sync() { m_api->followServer(*m_main); }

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
    if (m_catalog.isEmpty()) {
        m_api->get(QStringLiteral("/residential/presets"), this, [this](const Reply &r) {
            if (r.ok()) applyPresets(r.json().object());
        });
    }
    begin();
    m_api->get(QStringLiteral("/proxy-groups"), this, [this](const Reply &g) {
        const QJsonArray groups = g.json().object().value("items").toArray();
        m_groups = groups;
        emit choicesChanged();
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
    m_rawProviders.clear();
    m_providerOrder = items;
    for (const auto &v : items) {
        rows << residential::providerRow(v.toObject(), names);
        m_rawProviders.insert(v.toObject().value("id").toString(), v.toObject());
    }
    m_providers->replace(rows);
}

void ServerResidential::applyChannels(const QJsonArray &items) {
    QList<QVariantMap> rows;
    m_rawChannels.clear();
    for (const auto &v : items) {
        rows << residential::channelRow(v.toObject());
        m_rawChannels.insert(v.toObject().value("id").toString(), v.toObject());
    }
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

void ServerResidential::applyPresets(const QJsonObject &catalog) {
    m_catalog = catalog;
    emit choicesChanged();
}

QVariantList ServerResidential::presets() const {
    QVariantList out;
    for (const auto &v : m_catalog.value("items").toArray()) {
        const QJsonObject p = v.toObject();
        out << QVariantMap{{"vendor", p.value("vendor").toString()}, {"label", p.value("label").toString()},
                           {"verified", p.value("verified").toBool()}};
    }
    return out;
}

QStringList ServerResidential::workerProtocols() const {
    QStringList out;
    for (const auto &v : m_catalog.value("worker_protocols").toArray()) out << v.toString();
    return out;
}

QVariantList ServerResidential::groupChoices() const {
    QVariantList out;
    for (const auto &v : m_groups) {
        const QJsonObject g = v.toObject();
        if (g.value("enabled").toBool()) out << QVariantMap{{"id", g.value("id").toString()}, {"name", g.value("name").toString()}};
    }
    return out;
}

QVariantMap ServerResidential::providerForm(const QString &id) const {
    if (!id.isEmpty()) return resform::providerForm(m_rawProviders.value(id));
    // a new provider starts from the BestProxy preset, as on the Web console
    return applyPreset(resform::providerForm(), QStringLiteral("bestproxy"));
}

QVariantMap ServerResidential::applyPreset(const QVariantMap &form, const QString &vendor) const {
    QJsonObject preset;
    for (const auto &v : m_catalog.value("items").toArray())
        if (v.toObject().value("vendor").toString() == vendor) preset = v.toObject();
    QVariantMap f = resform::applyPreset(form, preset, vendor);
    f.insert("id", form.value("id"));
    f.insert("version", form.value("version"));
    return f;
}

QStringList ServerResidential::protocolChoices(const QString &rotationMode) const {
    return resform::protocolChoices(rotationMode, workerProtocols());
}

QString ServerResidential::providerProblem(const QVariantMap &form) const {
    const QString p = resform::providerProblem(form);
    if (!p.isEmpty()) return p;
    if (!protocolChoices(form.value("rotationMode").toString()).contains(form.value("protocol").toString()))
        return QStringLiteral("这种轮换模式不支持协议 %1").arg(form.value("protocol").toString().toUpper());
    return {};
}

QVariantMap ServerResidential::channelForm(const QString &id) const {
    if (!id.isEmpty()) return resform::channelForm(m_rawChannels.value(id));
    // the first enabled provider, else the first one
    QJsonObject pick;
    for (const auto &v : m_providerOrder) {
        if (pick.isEmpty() || (!pick.value("enabled").toBool() && v.toObject().value("enabled").toBool())) pick = v.toObject();
    }
    return resform::channelForm({}, pick);
}

QVariantMap ServerResidential::withProvider(const QVariantMap &form, const QString &providerId) const {
    return resform::withProvider(form, m_rawProviders.value(providerId));
}

QString ServerResidential::channelProblem(const QVariantMap &form) const { return resform::channelProblem(form); }

void ServerResidential::save(const QString &kind, const QString &path, const QString &id, const QJsonObject &body) {
    sync();
    m_api->sendJson(id.isEmpty() ? "POST" : "PUT", id.isEmpty() ? path : path + QLatin1Char('/') + ApiClient::seg(id),
                    QJsonDocument(body), this,
                    [this, kind, id](const Reply &r) {
                        emit saved(kind, r.ok(), r.ok() ? QString() : errtext::forCode(r.code, r.message));
                        if (!r.ok()) return;
                        const QString what = kind == QLatin1String("provider") ? QStringLiteral("供应商") : QStringLiteral("渠道");
                        emit result(id.isEmpty() ? QStringLiteral("已新建%1").arg(what) : QStringLiteral("%1已保存").arg(what), false);
                        refresh();
                    },
                    false);
}

void ServerResidential::saveProvider(const QVariantMap &form) {
    const QString problem = providerProblem(form);
    if (!problem.isEmpty()) return emit saved(QStringLiteral("provider"), false, problem);
    save(QStringLiteral("provider"), QStringLiteral("/residential/providers"), form.value("id").toString(), resform::providerBody(form));
}

void ServerResidential::saveChannel(const QVariantMap &form) {
    const QString problem = channelProblem(form);
    if (!problem.isEmpty()) return emit saved(QStringLiteral("channel"), false, problem);
    save(QStringLiteral("channel"), QStringLiteral("/residential/channels"), form.value("id").toString(), resform::channelBody(form));
}

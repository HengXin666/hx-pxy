#include "core/server_egress.h"

#include <QJsonDocument>
#include <QJsonObject>

#include "api/api_client.h"
#include "core/error_text.h"
#include "models/exit_rows.h"

using api::ApiClient;
using api::Reply;

ServerEgress::ServerEgress(ApiClient *main, QObject *parent)
    : QObject(parent),
      m_main(main),
      m_api(new ApiClient(this)),
      m_interfaces(new KeyedRowModel({"id", "name", "kind", "kindText", "up", "addresses", "bound"}, this)),
      m_aliases(new KeyedRowModel({"id", "name", "enabled", "priority", "ruleCount", "matchText", "usedBy"}, this)) {
    m_api->setPrefix(QStringLiteral("/api/v1"));
}

void ServerEgress::sync() {
    m_api->setBaseUrl(m_main->baseUrl());
    m_api->setToken(m_main->token());
}

void ServerEgress::begin() {
    if (m_pending++ == 0) emit loadingChanged();
}

void ServerEgress::end() {
    if (--m_pending == 0) emit loadingChanged();
}

void ServerEgress::setError(const QString &e) {
    if (e == m_error) return;
    m_error = e;
    emit errorChanged();
}

void ServerEgress::refresh() {
    sync();
    setError({});
    begin();
    m_api->get(QStringLiteral("/dataplane/status"), this, [this](const Reply &r) {
        end();
        if (!r.ok()) return setError(errtext::forCode(r.code, r.message));
        applyStatus(r.json().object());
    });
    begin();
    m_api->get(QStringLiteral("/system/network/inspect"), this, [this](const Reply &r) {
        end();
        if (!r.ok()) return setError(errtext::forCode(r.code, r.message));
        applyInspect(r.json().object());
    });
    begin();
    m_api->get(QStringLiteral("/proxy-groups"), this, [this](const Reply &g) {
        const QJsonArray groups = g.json().object().value("items").toArray();
        m_api->get(QStringLiteral("/routing-rules"), this, [this, groups](const Reply &r) {
            end();
            if (!r.ok()) return setError(errtext::forCode(r.code, r.message));
            applyRules(r.json().object(), groups);
        });
    });
}

void ServerEgress::applyStatus(const QJsonObject &status) {
    m_bound = status.value("egress_interface").toString();
    m_running = status.value("running").toBool();
    emit egressChanged();
    rebuildInterfaces();
}

void ServerEgress::applyInspect(const QJsonObject &snapshot) {
    m_ifaces = snapshot.value("interfaces").toArray();
    m_tun = snapshot.value("tun_available").toBool();
    emit egressChanged();
    rebuildInterfaces();
}

void ServerEgress::rebuildInterfaces() {
    QList<QVariantMap> rows;
    for (const auto &v : std::as_const(m_ifaces)) rows << exitrows::interfaceRow(v.toObject(), m_bound);
    // the bound interface first, then the rest in the daemon's order
    std::stable_sort(rows.begin(), rows.end(), [](const QVariantMap &a, const QVariantMap &b) {
        return a.value("bound").toBool() && !b.value("bound").toBool();
    });
    m_interfaces->replace(rows);
}

void ServerEgress::applyRules(const QJsonObject &config, const QJsonArray &groups) {
    m_ruleSets = config.value("rule_sets").toArray();
    m_groupsRaw = groups;
    exitrows::Names names;
    for (const auto &v : groups) names.insert(v.toObject().value("id").toString(), v.toObject().value("name").toString());
    QList<QVariantMap> rows;
    for (const auto &v : std::as_const(m_ruleSets)) rows << exitrows::aliasRow(v.toObject(), names);
    std::stable_sort(rows.begin(), rows.end(), [](const QVariantMap &a, const QVariantMap &b) {
        return a.value("priority").toInt() < b.value("priority").toInt();
    });
    m_aliases->replace(rows);
}

QJsonObject ServerEgress::aliasEnabledBody(const QString &id, bool on) const {
    QJsonArray sets;
    for (const auto &v : m_ruleSets) {
        QJsonObject set = v.toObject();
        if (set.value("id").toString() == id) set.insert("enabled", on);
        sets << set;
    }
    return QJsonObject{{"rule_sets", sets}};
}

void ServerEgress::setAliasEnabled(const QString &id, bool on) {
    sync();
    m_aliases->patch(id, {{"enabled", on}});
    m_api->sendJson("PUT", QStringLiteral("/routing-rules"), QJsonDocument(aliasEnabledBody(id, on)), this,
                    [this](const Reply &r) {
                        if (!r.ok()) {
                            setError(errtext::forCode(r.code, r.message));
                            return refresh();
                        }
                        applyRules(r.json().object(), m_groupsRaw);
                    },
                    false);
}

#include "core/used_by.h"

#include <QJsonArray>
#include <QJsonDocument>

#include "api/api_client.h"
#include "core/node_board.h"

UsedBy::UsedBy(api::ApiClient *client, QObject *parent) : QObject(parent), m_client(client) {}

QString UsedBy::nodeName(const QString &fingerprint) { return QStringLiteral("hx-node-") + fingerprint.trimmed().left(16); }

void UsedBy::apply(const QByteArray &body) {
    const QJsonObject view = QJsonDocument::fromJson(body).object();
    m_consumers = {};
    for (const auto &v : view.value("consumers").toArray()) {
        const QString key = v.toObject().value("key").toString();
        if (!key.isEmpty()) m_consumers.insert(key, v.toObject());
    }
    // consumers went through it now, recent in the window (a superset); live ones first, each key once
    const auto flowOf = [](const QJsonObject &o) {
        Flow flow;
        for (const auto &k : o.value("consumers").toArray())
            if (!flow.keys.contains(k.toString())) flow.keys << k.toString();
        flow.live = int(flow.keys.size());
        for (const auto &k : o.value("recent").toArray())
            if (!flow.keys.contains(k.toString())) flow.keys << k.toString();
        return flow;
    };
    m_groups.clear();
    m_nodes.clear();
    for (const auto &v : view.value("groups").toArray()) m_groups.insert(v.toObject().value("name").toString(), flowOf(v.toObject()));
    for (const auto &v : view.value("nodes").toArray()) m_nodes.insert(v.toObject().value("name").toString(), flowOf(v.toObject()));
    m_available = true;
    ++m_revision;
    emit changed();
}

void UsedBy::refresh() {
    if (!m_client || m_busy) return;
    if (m_client->serverRemote()) {  // a remote's pages: its traffic is not in this daemon's ledger
        m_groups.clear();
        m_nodes.clear();
        m_available = false;
        ++m_revision;
        emit changed();
        return;
    }
    m_busy = true;
    m_client->get(QStringLiteral("/usage?window=24h"), this, [this](const api::Reply &r) {
        m_busy = false;
        if (r.ok()) apply(r.body);
    });
}

QVariantList UsedBy::chips(const Flow &flow, int limit) const {
    QVariantList out;
    for (int i = 0; i < flow.keys.size() && out.size() < limit; ++i) {
        QVariantMap chip = NodeBoard::consumerChip(flow.keys.at(i), m_consumers);
        chip.insert("live", i < flow.live);
        out << chip;
    }
    return out;
}

QVariantList UsedBy::group(const QString &name, int limit) const { return chips(m_groups.value(name), limit); }

QVariantList UsedBy::node(const QString &fingerprint, int limit) const { return chips(m_nodes.value(nodeName(fingerprint)), limit); }

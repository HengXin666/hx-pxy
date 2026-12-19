// 出口 page, 网卡 and 站点别名 parts (docs/CLIENT_UNIFY.md §7 出口): the interface the managed Mihomo binds for
// outbound traffic (/api/v1/dataplane/status egress_interface, re-resolved by the daemon as the host changes) with
// the host's interfaces (/api/v1/system/network/inspect), and the site aliases of /api/v1/routing-rules. On the
// desktop an alias only acts on inbound-scoped traffic (listeners bound to a group), never on TUN / system proxy.
#pragma once

#include <QJsonArray>
#include <QObject>

#include "models/keyed_row_model.h"

namespace api { class ApiClient; }

class ServerEgress : public QObject {
    Q_OBJECT
    Q_PROPERTY(KeyedRowModel *interfaces READ interfaces CONSTANT)
    Q_PROPERTY(KeyedRowModel *aliases READ aliases CONSTANT)
    Q_PROPERTY(QString bound READ bound NOTIFY egressChanged)
    Q_PROPERTY(bool dataplaneRunning READ dataplaneRunning NOTIFY egressChanged)
    Q_PROPERTY(bool tunAvailable READ tunAvailable NOTIFY egressChanged)
    Q_PROPERTY(bool loading READ loading NOTIFY loadingChanged)
    Q_PROPERTY(QString error READ error NOTIFY errorChanged)
public:
    explicit ServerEgress(api::ApiClient *main, QObject *parent = nullptr);

    KeyedRowModel *interfaces() const { return m_interfaces; }
    KeyedRowModel *aliases() const { return m_aliases; }
    QString bound() const { return m_bound; }
    bool dataplaneRunning() const { return m_running; }
    bool tunAvailable() const { return m_tun; }
    bool loading() const { return m_pending > 0; }
    QString error() const { return m_error; }

    Q_INVOKABLE void refresh();
    Q_INVOKABLE void setAliasEnabled(const QString &id, bool on);

    // Reply bodies -> state; public so tests drive them without a daemon.
    void applyStatus(const QJsonObject &status);
    void applyInspect(const QJsonObject &snapshot);
    void applyRules(const QJsonObject &config, const QJsonArray &groups);
    // the rule_sets of the last GET with one alias switched; the PUT body of setAliasEnabled
    QJsonObject aliasEnabledBody(const QString &id, bool on) const;

signals:
    void egressChanged();
    void loadingChanged();
    void errorChanged();

private:
    void sync();
    void begin();
    void end();
    void setError(const QString &e);
    void rebuildInterfaces();

    api::ApiClient *m_main;
    api::ApiClient *m_api;
    KeyedRowModel *m_interfaces;
    KeyedRowModel *m_aliases;
    QJsonArray m_ifaces;
    QJsonArray m_ruleSets;
    QJsonArray m_groupsRaw;
    QString m_bound;
    bool m_running = false;
    bool m_tun = false;
    int m_pending = 0;
    QString m_error;
};

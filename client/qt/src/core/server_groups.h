// 出口 page, 代理组 part (docs/CLIENT_UNIFY.md §7 出口): hx-pxy's own proxy groups through /api/v1/proxy-groups.
// Rows come from exitrows::groupRow; a row's members are fetched when it is expanded. A create whose name the
// active profile already uses is flagged before saving (profileClash) and the daemon's 422 name_conflict is
// reported inline through saved().
#pragma once

#include <QHash>
#include <QJsonArray>
#include <QJsonObject>
#include <QObject>
#include <QSet>
#include <QVariantList>

#include "models/exit_rows.h"
#include "models/keyed_row_model.h"

namespace api { class ApiClient; }
class GroupModel;

class ServerGroups : public QObject {
    Q_OBJECT
    Q_PROPERTY(KeyedRowModel *groups READ groups CONSTANT)
    Q_PROPERTY(QVariantList subscriptions READ subscriptions NOTIFY choicesChanged)
    Q_PROPERTY(QVariantList groupChoices READ groupChoices NOTIFY choicesChanged)
    Q_PROPERTY(bool loading READ loading NOTIFY loadingChanged)
    Q_PROPERTY(QString error READ error NOTIFY errorChanged)
public:
    // `main` is the profile API client (base URL and token); `running` the data plane's groups, for profileClash.
    ServerGroups(api::ApiClient *main, const GroupModel *running, QObject *parent = nullptr);

    KeyedRowModel *groups() const { return m_groups; }
    QVariantList subscriptions() const { return m_subscriptions; }
    QVariantList groupChoices() const;
    bool loading() const { return m_pending > 0; }
    QString error() const { return m_error; }

    Q_INVOKABLE void refresh();
    Q_INVOKABLE void setExpanded(const QString &id, bool on);
    Q_INVOKABLE void select(const QString &id, const QString &member);
    // keys: name, strategy, subscriptionIds, groupIds, dialerId (exitrows::createBody)
    Q_INVOKABLE void create(const QVariantMap &form);
    Q_INVOKABLE void setEnabled(const QString &id, bool on);
    Q_INVOKABLE void remove(const QString &id);
    // true when the active profile already has a group or proxy with this name
    Q_INVOKABLE bool profileClash(const QString &name) const;

    // Reply bodies -> state; public so tests drive them without a daemon.
    void applyGroups(const QJsonArray &items);
    void applySubscriptions(const QJsonArray &items);
    void applyNodes(const QJsonArray &items) { m_labels = exitrows::nodeLabels(items); }
    void applyMembers(const QString &id, const QJsonObject &view);
    // GET /api/v1/listeners items and the client's /listeners/usage (known=false: remote or older daemon) -> usersText
    void applyUsers(const QJsonArray &listeners, const relayusage::Entries &usage, bool known);
    static QString saveError(const QString &code, const QString &message, const QString &name);

signals:
    void choicesChanged();
    void loadingChanged();
    void errorChanged();
    // ok=false: `error` is the text to show in the dialog, `code` the daemon's error code
    void saved(bool ok, const QString &error, const QString &code);

private:
    void sync();
    void setError(const QString &e);
    void begin();
    void end();
    void loadMembers(const QString &id);
    void loadUsers();

    api::ApiClient *m_main;
    api::ApiClient *m_api;
    const GroupModel *m_running;
    KeyedRowModel *m_groups;
    QHash<QString, QJsonObject> m_raw;  // id -> listed group, for PUT bodies
    exitrows::Names m_subNames, m_groupNames, m_labels;
    QVariantList m_subscriptions;
    QSet<QString> m_expanded;
    QJsonArray m_listeners;
    relayusage::Entries m_usage;
    bool m_usageKnown = false;
    int m_pending = 0;
    QString m_error;
};

// The user's own node groups (docs/CLIENT_API.md §3.4.4): nodes picked across subscriptions that Mihomo chooses
// among (url-test fastest, fallback first alive, load-balance spread) or the user picks (select). List, create or
// replace, delete; every write carries If-Match and reloads the list. Members are picked through `members`, a
// TargetSearch over GLOBAL, so the dialog stays fast with thousands of nodes.
#pragma once

#include <QJsonObject>
#include <QObject>
#include <QStringList>
#include <QVariantMap>

#include "core/target_search.h"
#include "models/keyed_row_model.h"

namespace api {
class ApiClient;
struct Reply;
}  // namespace api

class NodeGroups : public QObject {
    Q_OBJECT
    Q_PROPERTY(KeyedRowModel *groups READ groups CONSTANT)
    Q_PROPERTY(TargetSearch *members READ members CONSTANT)
    Q_PROPERTY(QStringList names READ names NOTIFY changed)
    Q_PROPERTY(bool loading READ loading NOTIFY stateChanged)
    Q_PROPERTY(QString error READ error NOTIFY stateChanged)
public:
    explicit NodeGroups(api::ApiClient *api, QObject *parent = nullptr);

    KeyedRowModel *groups() const { return m_rows; }
    TargetSearch *members() const { return m_members; }
    QStringList names() const;
    bool loading() const { return m_loading; }
    QString error() const { return m_error; }

    Q_INVOKABLE void refresh();
    // Form keys: name, type, proxies (list), interval, tolerance, strategy. "" when it can be sent.
    Q_INVOKABLE QString formError(const QVariantMap &form) const;
    // The saved group as a form (editing); a new group's defaults when the name is unknown.
    Q_INVOKABLE QVariantMap formOf(const QString &name) const;
    // PUT /node-groups/{name}; saved(ok, error) answers the dialog.
    Q_INVOKABLE void save(const QVariantMap &form);
    // DELETE /node-groups/{name}; removed(ok, error).
    Q_INVOKABLE void remove(const QString &name);

    // The PUT body of a form: only the fields its type takes.
    static QJsonObject bodyOf(const QVariantMap &form);
    // Error text of a failed write; group_referenced names what still uses the group.
    static QString failureText(const api::Reply &r);
    void applyList(const QJsonArray &list);

signals:
    void changed();
    void stateChanged();
    void saved(bool ok, const QString &error);
    void removed(bool ok, const QString &error);

private:
    api::ApiClient *m_api;
    KeyedRowModel *m_rows;
    TargetSearch *m_members;
    bool m_loading = false;
    QString m_error;
};

// The searchable list behind the 规则拓扑 picker and the node group member picker. Search and paging run in
// hx-pxyd (GET /groups/{name}/members, docs/CLIENT_API.md §3.3.2), so a pool of thousands of nodes never comes
// over whole: 100 rows a page, the next page when the list is scrolled to its end.
// With `group` empty it lists every possible target from GLOBAL: DIRECT / REJECT, the user's node groups,
// the subscription and egress groups, then the nodes, each row tagged with its section; with `group` set it
// lists that group's members and marks its current pick.
#pragma once

#include <QJsonArray>
#include <QJsonObject>
#include <QObject>
#include <QStringList>
#include <QTimer>
#include <QVariantMap>

#include "models/keyed_row_model.h"

namespace api {
class ApiClient;
}

class TargetSearch : public QObject {
    Q_OBJECT
    Q_PROPERTY(KeyedRowModel *results READ results CONSTANT)
    Q_PROPERTY(QString group READ group WRITE setGroup NOTIFY groupChanged)
    Q_PROPERTY(QString query READ query WRITE setQuery NOTIFY queryChanged)
    // the user's node groups, listed in their own section (and found by name even when GLOBAL lacks them)
    Q_PROPERTY(QStringList userGroups READ userGroups WRITE setUserGroups NOTIFY userGroupsChanged)
    // a name to mark as picked (the rule's target, or the group's current member)
    Q_PROPERTY(QString current READ current WRITE setCurrent NOTIFY currentChanged)
    // names to hide (a node group's own name, so it cannot contain itself)
    Q_PROPERTY(QStringList exclude READ exclude WRITE setExclude NOTIFY userGroupsChanged)
    Q_PROPERTY(int total READ total NOTIFY stateChanged)
    Q_PROPERTY(bool loading READ loading NOTIFY stateChanged)
    Q_PROPERTY(bool hasMore READ hasMore NOTIFY stateChanged)
    Q_PROPERTY(QString error READ error NOTIFY stateChanged)
public:
    static constexpr int kPage = 100;

    explicit TargetSearch(api::ApiClient *api, QObject *parent = nullptr);

    KeyedRowModel *results() const { return m_results; }
    QString group() const { return m_group; }
    void setGroup(const QString &g);
    QString query() const { return m_query; }
    void setQuery(const QString &q);
    QStringList userGroups() const { return m_userGroups; }
    void setUserGroups(const QStringList &names);
    QString current() const { return m_current; }
    void setCurrent(const QString &name);
    QStringList exclude() const { return m_exclude; }
    void setExclude(const QStringList &names);
    int total() const { return m_total; }
    bool loading() const { return m_loading; }
    bool hasMore() const { return m_loaded < m_total; }
    QString error() const { return m_error; }

    // First page now (the picker opened); loadMore the next one.
    Q_INVOKABLE void reload();
    Q_INVOKABLE void loadMore();

    // Path of one members page.
    static QString pathFor(const QString &group, const QString &query, int offset);
    // One page of members -> rows: builtins and user groups first on the first page of the target list, the
    // members in server order, placeholders and excluded names dropped, a name listed once.
    static QList<QVariantMap> rowsFor(const QJsonArray &items, bool targets, bool firstPage, const QString &query,
                                      const QStringList &userGroups, const QStringList &exclude,
                                      const QString &current);
    // Applies one members reply (tests call it without a daemon).
    void applyPage(const QJsonObject &page, bool first);

signals:
    void groupChanged();
    void queryChanged();
    void userGroupsChanged();
    void currentChanged();
    void stateChanged();

private:
    void fetch(int offset);
    void setError(const QString &e);

    api::ApiClient *m_api;
    KeyedRowModel *m_results;
    QTimer m_debounce;
    QString m_group, m_query, m_current, m_error;
    QStringList m_userGroups, m_exclude;
    int m_total = 0, m_loaded = 0, m_generation = 0;
    bool m_loading = false;
};

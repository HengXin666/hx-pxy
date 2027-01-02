// 规则拓扑 page (#252, docs/CLIENT_API.md §3.4.3): every compiled rule in match order and where it goes, paged
// and filtered by hx-pxyd (search, target, kind, hits only, changed only). While the page is on screen the loaded
// rules are refetched every few seconds for their live hits and rate and updated in place. retarget() moves one
// rule to another group, node, DIRECT or REJECT (PUT /topology/rules/target) and the row changes at once.
// `picker` is the searchable target list of the floating picker; `nodeGroups` the user's own groups.
#pragma once

#include <QJsonObject>
#include <QObject>
#include <QTimer>
#include <QVariantMap>

#include "core/node_groups.h"
#include "core/target_search.h"
#include "models/topology_rules.h"

namespace api {
class ApiClient;
}

class RuleTopology : public QObject {
    Q_OBJECT
    Q_PROPERTY(TopologyRuleRows *rows READ rows CONSTANT)
    Q_PROPERTY(TargetSearch *picker READ picker CONSTANT)
    Q_PROPERTY(NodeGroups *nodeGroups READ nodeGroups CONSTANT)
    Q_PROPERTY(bool active READ active WRITE setActive NOTIFY activeChanged)
    Q_PROPERTY(QString query READ query WRITE setQuery NOTIFY filterChanged)
    Q_PROPERTY(QString target READ target WRITE setTarget NOTIFY filterChanged)
    Q_PROPERTY(QString kind READ kind WRITE setKind NOTIFY filterChanged)
    Q_PROPERTY(bool hitsOnly READ hitsOnly WRITE setHitsOnly NOTIFY filterChanged)
    Q_PROPERTY(bool editedOnly READ editedOnly WRITE setEditedOnly NOTIFY filterChanged)
    Q_PROPERTY(bool loading READ loading NOTIFY summaryChanged)
    Q_PROPERTY(QString error READ error NOTIFY summaryChanged)
    Q_PROPERTY(int allRules READ allRules NOTIFY summaryChanged)
    Q_PROPERTY(int total READ total NOTIFY summaryChanged)
    Q_PROPERTY(bool hasMore READ hasMore NOTIFY summaryChanged)
    Q_PROPERTY(bool hitsKnown READ hitsKnown NOTIFY summaryChanged)
    Q_PROPERTY(int connections READ connections NOTIFY summaryChanged)
    Q_PROPERTY(QVariantMap kinds READ kinds NOTIFY summaryChanged)
public:
    static constexpr int kPage = 200;
    static constexpr int kMaxPage = 500;  // the daemon's limit cap; a live refetch covers at most this many rows
    static constexpr int kLiveMs = 3000;

    explicit RuleTopology(api::ApiClient *api, QObject *parent = nullptr);

    TopologyRuleRows *rows() const { return m_rows; }
    TargetSearch *picker() const { return m_picker; }
    NodeGroups *nodeGroups() const { return m_groups; }
    bool active() const { return m_active; }
    void setActive(bool on);
    QString query() const { return m_query; }
    void setQuery(const QString &q);
    QString target() const { return m_target; }
    void setTarget(const QString &t);
    QString kind() const { return m_kind; }
    void setKind(const QString &k);
    bool hitsOnly() const { return m_hitsOnly; }
    void setHitsOnly(bool on);
    bool editedOnly() const { return m_editedOnly; }
    void setEditedOnly(bool on);
    bool loading() const { return m_loading; }
    QString error() const { return m_error; }
    int allRules() const { return m_allRules; }
    int total() const { return m_total; }
    bool hasMore() const { return m_rows->rowCount() < m_total; }
    bool hitsKnown() const { return m_hitsKnown; }
    int connections() const { return m_connections; }
    QVariantMap kinds() const { return m_kinds; }

    // First page with the current filters (view reset).
    Q_INVOKABLE void reload();
    Q_INVOKABLE void loadMore();
    // PUT /topology/rules/target; `kind` is what the picker row said the target is (group, node, direct, ...).
    // An empty target puts the rule back on its subscription target.
    Q_INVOKABLE void retarget(int ruleIndex, const QString &target, const QString &kind);
    // The group a rule points at: name type now size user rules; empty when not a listed group.
    Q_INVOKABLE QVariantMap groupInfo(const QString &name) const;
    Q_INVOKABLE void clearFilters();

    // Query string of one page (tests).
    QString pathFor(int offset, int limit) const;
    // Applies one GET /topology answer: reset, append (next page) or live (refresh the loaded rows in place).
    enum class Apply { Reset, Append, Live };
    void applyPage(const QJsonObject &page, Apply how);

signals:
    void activeChanged();
    void filterChanged();
    void summaryChanged();
    // after a retarget: ok, the text for a toast
    void retargeted(bool ok, const QString &message);

private:
    void fetch(int offset, int limit, Apply how);
    void liveTick();
    void filtersMoved();

    api::ApiClient *m_api;
    TopologyRuleRows *m_rows;
    TargetSearch *m_picker;
    NodeGroups *m_groups;
    QTimer m_live, m_debounce, m_revisionDebounce;
    bool m_active = false, m_hitsOnly = false, m_editedOnly = false, m_loading = false, m_hitsKnown = false;
    QString m_query, m_target, m_kind, m_error;
    int m_allRules = 0, m_total = 0, m_connections = 0, m_generation = 0, m_writes = 0;
    QVariantMap m_kinds;
};

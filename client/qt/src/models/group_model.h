// Proxy groups for the 代理 page; each row owns a NodeModel with its members. A `groups` event replaces the
// content; when the group list is unchanged the rows and their node models update in place (no flicker).
#pragma once

#include <QAbstractListModel>
#include <QSet>

#include "api/types.h"
#include "models/route_summary.h"

class NodeModel;

class GroupModel : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int count READ rowCount NOTIFY countChanged)
    Q_PROPERTY(QString filter READ filter WRITE setFilter NOTIFY filterChanged)
    Q_PROPERTY(bool showGlobal READ showGlobal WRITE setShowGlobal NOTIFY showGlobalChanged)
    // node order in every group: config | name | latency; hideUnreachable hides timed-out nodes (not the selected)
    Q_PROPERTY(QString sortMode READ sortMode WRITE setSortMode NOTIFY viewChanged)
    Q_PROPERTY(bool hideUnreachable READ hideUnreachable WRITE setHideUnreachable NOTIFY viewChanged)
    // groups the user hid for the active profile (CLIENT_API §3.3.1): left out unless showHidden
    Q_PROPERTY(bool showHidden READ showHidden WRITE setShowHidden NOTIFY showHiddenChanged)
    Q_PROPERTY(int hiddenCount READ hiddenCount NOTIFY countChanged)
    // one ISO region every group shows ("" = all) and the regions the members read as, most nodes first:
    // [{code, label, flag, count}]
    Q_PROPERTY(QString region READ region WRITE setRegion NOTIFY regionChanged)
    Q_PROPERTY(QVariantList regions READ regions NOTIFY regionsChanged)
    // the routing overview (route_summary.h): mode, MATCH / GLOBAL entry, its chain, rule counts per layer
    Q_PROPERTY(QString routeMode READ routeMode NOTIFY routeChanged)
    Q_PROPERTY(QString routeEntry READ routeEntry NOTIFY routeChanged)
    Q_PROPERTY(QStringList routeChain READ routeChain NOTIFY routeChanged)
    Q_PROPERTY(QVariantList routeLayers READ routeLayers NOTIFY routeChanged)
    Q_PROPERTY(int ruleTotal READ ruleTotal NOTIFY routeChanged)
public:
    enum Role {
        NameRole = Qt::UserRole + 1,
        TypeRole,
        NowRole,
        NowDelayTextRole,
        NowDelayRole,
        IconRole,
        NodesRole,
        NodeCountRole,
        SelectableRole,
        TestingRole,
        ExpandedRole,
        ProgressRole,  // "3/18" while a streaming latency test runs, else ""
        AliveCountRole,
        UserHiddenRole,
        RoleTextRole,  // what the group is used for (兜底 / 被 N 条规则使用 / 只在全局模式生效 ...)
        OnChainRole,   // on the chain unmatched traffic takes right now
        RuleCountRole,
    };

    // A group bigger than this never opens by itself (the page would build a tile per member on open); the
    // user opens it, and the grid then builds only the tiles in view.
    static constexpr int kAutoExpandLimit = 300;

    explicit GroupModel(QObject *parent = nullptr);

    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    void replace(const QList<api::Group> &groups);
    // sticky = a client-side measurement (real latency) that survives the next `groups` refresh until a newer
    // test of the same node; non-sticky results (Mihomo's URL test) drop the sticky value of those nodes.
    void applyDelays(const QHash<QString, int> &delays, bool sticky = false);
    void setTesting(const QString &group, bool on);
    // progress text in the header and the members still being measured (spinners)
    void setProgress(const QString &group, const QString &progress, const QSet<QString> &pending);
    // a single-node test (latency pill click) started / ended: its tile spins in every group that holds it
    void setNodeTesting(const QString &node, bool on);
    bool nodeTesting(const QString &node) const { return m_single.contains(node); }
    // member names in config order, and the group's current selection ("" when unknown)
    QStringList memberNames(const QString &group) const;
    QString nowOf(const QString &group) const;

    Q_INVOKABLE void setExpanded(const QString &group, bool on);
    Q_INVOKABLE void expandAll(bool on);

    QString filter() const { return m_filter; }
    void setFilter(const QString &f);
    bool showGlobal() const { return m_showGlobal; }
    void setShowGlobal(bool on);
    QString sortMode() const { return m_sortMode; }
    void setSortMode(const QString &m);
    bool hideUnreachable() const { return m_hideUnreachable; }
    bool showHidden() const { return m_showHidden; }
    void setShowHidden(bool on);
    int hiddenCount() const;
    void setHideUnreachable(bool on);
    // member names of a group that a latency test should measure: the members the page shows for it (filter,
    // region, 隐藏超时), without DIRECT / REJECT and info entries
    QStringList testableMembers(const QString &group) const;

    QString region() const { return m_region; }
    void setRegion(const QString &code);
    QVariantList regions() const { return m_regions; }
    void setRules(const QList<api::Rule> &rules);
    void setMode(const QString &mode);
    QString routeMode() const { return m_route.mode; }
    QString routeEntry() const { return m_route.entry; }
    QStringList routeChain() const { return m_route.chain; }
    QVariantList routeLayers() const;
    int ruleTotal() const { return m_route.total; }

    // Every group from the last event, hidden ones included (the tray builds its menus from this).
    const QList<api::Group> &all() const { return m_all; }

signals:
    void countChanged();
    void filterChanged();
    void showGlobalChanged();
    void showHiddenChanged();
    void viewChanged();
    void regionChanged();
    void regionsChanged();
    void routeChanged();

private:
    struct Row {
        api::Group group;
        NodeModel *nodes = nullptr;
    };
    QList<api::Group> visibleOf(const QList<api::Group> &groups) const;
    void rebuild(const QList<api::Group> &visible);
    int rowOf(const QString &name) const;
    static int delayOf(const api::Group &g);
    void applyView(NodeModel *nodes) const;
    QList<api::Group> withOverlay(QList<api::Group> groups) const;
    void updateRegions();
    void updateRoutes();

    QList<api::Group> m_all;
    QList<Row> m_rows;
    QSet<QString> m_testing;
    // Remembered by name across resets. Groups start folded except the one in use (the first manual group, the
    // one 概览 · 当前节点 shows), so the page opens on the node that carries the traffic.
    QSet<QString> m_collapsed;
    QSet<QString> m_opened;
    bool expandedOf(int row) const;
    int primaryRow() const;
    QString m_filter;
    bool m_showGlobal = false;
    QString m_sortMode = QStringLiteral("config");
    bool m_hideUnreachable = false;
    bool m_showHidden = false;
    QHash<QString, int> m_overlay;          // sticky real-latency results by node name
    QHash<QString, QString> m_progress;     // group -> "3/18"
    QSet<QString> m_single;                 // nodes a single-node test is measuring
    QString m_region;
    QVariantList m_regions;
    QList<api::Rule> m_rules;
    QString m_mode;
    routes::Summary m_route;
};

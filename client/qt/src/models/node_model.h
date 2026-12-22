// The members of one proxy group, as the 代理 page's node grid shows them. Updated in place when the member
// list is unchanged (selection and delay updates), reset only when members change.
#pragma once

#include <QAbstractListModel>
#include <QSet>

#include "api/types.h"
#include "models/node_filter.h"

class NodeModel : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int count READ rowCount NOTIFY countChanged)
public:
    enum Role { NameRole = Qt::UserRole + 1, TypeRole, UdpRole, DelayRole, AliveRole, DelayTextRole, SelectedRole, TestingRole,
                FlagRole,    // leading flag emoji of the name, or ""
                LabelRole,   // the name without that flag
                BrandRole }; // product mark the name mentions (brand::forName), or ""
    enum class Sort { Config, Name, Latency };

    explicit NodeModel(QObject *parent = nullptr);

    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    void setNodes(const QList<api::ProxyNode> &nodes, const QString &now);
    void setFilter(const QString &text);
    // Order (config order, name, latency with timeouts and untested last) and whether timed-out nodes are hidden
    // (the selected one always stays). Resets only when the visible order actually changes.
    void setView(Sort sort, bool hideDead);
    // The nodes a streaming test is still waiting for (spinner on their tiles); empty for none.
    void setPending(const QSet<QString> &names);
    // Nodes a single-node test (a click on its latency pill) is measuring; shown like pending ones.
    void setSingleTesting(const QSet<QString> &names);
    // Updates delays for any member named in `delays`; returns true when something changed.
    bool applyDelays(const QHash<QString, int> &delays);

    const QList<api::ProxyNode> &all() const { return m_all; }
    // visible row of the member named `name`, -1 when filtered out or absent (定位 scrolls the grid to it)
    Q_INVOKABLE int rowOf(const QString &name) const;

    static QString delayText(int delay, bool tested);

signals:
    void countChanged();

private:
    QList<int> computeVisible() const;
    void rebuildVisible();
    // Recomputes the visible rows; resets when the order changed, else reports `changed` rows.
    void refreshVisible(const QList<int> &changedAll, const QList<int> &roles);
    bool accepts(const api::ProxyNode &n) const;
    void emitTesting(const QSet<QString> &before);
    static bool sameRows(QList<int> a, QList<int> b);
    void moveTo(const QList<int> &next);  // reorders m_visible with row moves (tiles glide, no rebuild)

    QList<api::ProxyNode> m_all;
    QList<int> m_visible;  // indexes into m_all
    QString m_now;
    QString m_filter;
    NodeFilter m_parsed;
    QSet<QString> m_pending;
    QSet<QString> m_single;
    Sort m_sort = Sort::Config;
    bool m_hideDead = false;
};

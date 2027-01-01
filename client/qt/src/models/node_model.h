// The members of one proxy group, as the 代理 page's node grid shows them. Updated in place when the member
// list is unchanged (selection and delay updates), reset only when members change. Updates are linear in the
// group size (a name index and a row index instead of searching rows), for groups of ten thousand members
#pragma once

#include <QAbstractListModel>
#include <QHash>
#include <QSet>

#include "api/types.h"
#include "models/node_filter.h"

class NodeModel : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int count READ rowCount NOTIFY countChanged)
    // visible members a latency test measures (no DIRECT / REJECT, no info entry)
    Q_PROPERTY(int testableCount READ testableCount NOTIFY countChanged)
public:
    enum Role { NameRole = Qt::UserRole + 1, TypeRole, UdpRole, DelayRole, AliveRole, DelayTextRole, SelectedRole, TestingRole,
                FlagRole,    // leading flag emoji of the name, or ""
                LabelRole,   // the name without that flag
                BrandRole,   // product mark the name mentions (brand::forName), or ""
                RegionRole,  // ISO code the daemon read from the name, or ""
                SourceRole }; // 中文 place and origin for the tile's second line: 日本 · 出口组 · 代理组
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
    // Only members of this ISO region (the selected one always stays); "" for every region.
    void setRegion(const QString &region);
    // Visible members a latency test measures, in view order.
    QStringList testable() const;
    int testableCount() const { return int(testable().size()); }
    static bool measurable(const api::ProxyNode &n);
    static QString regionName(const QString &code);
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
    // A change to more rows than this is batched: a reorder is one reset instead of row moves (a view handles
    // each move on its own), changed rows are reported in ranges
    static constexpr int kFewRows = 64;

    QList<int> computeVisible() const;
    void setVisible(QList<int> next);  // also rebuilds m_rowOf
    void reindex();                    // rebuilds m_index from m_all
    // dataChanged for these members (indexes into m_all), in row ranges
    void emitChanged(const QList<int> &changedAll, const QList<int> &roles);
    QList<bool> keptInPlace(const QList<int> &next) const;  // per entry of next: stays without a move
    // Recomputes the visible rows; resets when the order changed, else reports `changed` rows.
    void refreshVisible(const QList<int> &changedAll, const QList<int> &roles);
    bool accepts(const api::ProxyNode &n) const;
    void emitTesting(const QSet<QString> &before);
    static bool sameRows(QList<int> a, QList<int> b);
    void moveTo(const QList<int> &next, const QList<bool> &keep);  // row moves (tiles glide, no rebuild)

    QList<api::ProxyNode> m_all;
    QList<int> m_visible;  // indexes into m_all
    QList<int> m_rowOf;    // m_all index -> visible row, -1 when filtered out
    QHash<QString, int> m_index;  // member name -> m_all index
    QString m_now;
    QString m_filter;
    NodeFilter m_parsed;
    QSet<QString> m_pending;
    QSet<QString> m_single;
    Sort m_sort = Sort::Config;
    bool m_hideDead = false;
    QString m_region;
};

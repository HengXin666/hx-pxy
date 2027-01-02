// 节点看板 (docs/CLIENT_API.md §3.13): every node of the running profile, the groups with their health and
// subscription, and who uses them (GET /usage §3.4.2), read only while the page is open. The daemon filters and
// pages the seven thousand rows; this keeps one page, the facets and the selection, and sends batch actions
// (标签, 停用 / 启用, 加入组) by names or by the whole filter. Parsing and labels are static and unit-tested
// (tests/test_node_board.cpp); NodeBoardPage.qml draws it.
#pragma once

#include <QJsonArray>
#include <QJsonObject>
#include <QObject>
#include <QPointer>
#include <QSet>
#include <QStringList>
#include <QTimer>
#include <QVariantList>
#include <QVariantMap>

namespace api {
class ApiClient;
}

class NodeBoard : public QObject {
    Q_OBJECT
    Q_PROPERTY(QObject *backend READ backend WRITE setBackend NOTIFY changed)
    // polls the shown tab every 5 s while true (the page sets it from its visibility)
    Q_PROPERTY(bool active READ active WRITE setActive NOTIFY changed)
    Q_PROPERTY(QString tab READ tab WRITE setTab NOTIFY changed)  // nodes | groups | consumers | flow
    Q_PROPERTY(QVariantMap filter READ filter NOTIFY changed)      // q region exitCountry band grade type state tag group consumer inUse sort
    // one page of rows, see nodeRow(); total is every node, matched the filtered count
    Q_PROPERTY(QVariantList nodes READ nodes NOTIFY changed)
    Q_PROPERTY(int total READ total NOTIFY changed)
    Q_PROPERTY(int matched READ matched NOTIFY changed)
    Q_PROPERTY(int offset READ offset NOTIFY changed)
    Q_PROPERTY(int pageSize READ pageSize CONSTANT)
    // {regions, types, states, tags, exitCountries, bands, grades: [{key, label, count}], inUse}
    Q_PROPERTY(QVariantMap facets READ facets NOTIFY changed)
    Q_PROPERTY(QVariantList groups READ groups NOTIFY changed)          // see groupRow()
    Q_PROPERTY(QVariantMap subscription READ subscription NOTIFY changed)  // see subscriptionView(); empty without one
    Q_PROPERTY(QVariantList consumers READ consumers NOTIFY changed)    // see consumerRow()
    Q_PROPERTY(QVariantMap flow READ flow NOTIFY changed)               // {nodes, links} for TopologyGraph, see flowGraph()
    Q_PROPERTY(int selectedCount READ selectedCount NOTIFY changed)
    // the selection is "every node the filter matches" (sent as the filter, resolved by the daemon)
    Q_PROPERTY(bool allMatched READ allMatched NOTIFY changed)
    Q_PROPERTY(bool loading READ loading NOTIFY changed)  // the first answer of the shown tab is not in yet
    Q_PROPERTY(bool busy READ busy NOTIFY changed)        // a batch is on its way
    Q_PROPERTY(QString error READ error NOTIFY changed)
public:
    static constexpr int kPageSize = 100;

    explicit NodeBoard(QObject *parent = nullptr);
    ~NodeBoard() override;

    QObject *backend() const { return m_backend; }
    void setBackend(QObject *backend);
    void setApi(api::ApiClient *api) { m_api = api; }  // tests
    bool active() const { return m_active; }
    void setActive(bool active);
    QString tab() const { return m_tab; }
    void setTab(const QString &tab);
    QVariantMap filter() const { return m_filter; }
    QVariantList nodes() const;
    int total() const { return m_total; }
    int matched() const { return m_matched; }
    int offset() const { return m_offset; }
    int pageSize() const { return kPageSize; }
    QVariantMap facets() const { return m_facets; }
    QVariantList groups() const { return m_groups; }
    QVariantMap subscription() const { return m_subscription; }
    QVariantList consumers() const { return m_consumers; }
    QVariantMap flow() const { return m_flow; }
    int selectedCount() const { return m_allMatched ? m_matched : int(m_selected.size()); }
    bool allMatched() const { return m_allMatched; }
    bool loading() const { return m_loading; }
    bool busy() const { return m_busy; }
    QString error() const { return m_error; }

    Q_INVOKABLE void refresh();
    // one filter field; an empty value clears it. Changing the filter goes back to the first page and clears
    // a select-all, since it no longer names the same nodes
    Q_INVOKABLE void setFilter(const QString &key, const QVariant &value);
    Q_INVOKABLE void clearFilter();
    Q_INVOKABLE void nextPage();
    Q_INVOKABLE void prevPage();
    Q_INVOKABLE void toggle(const QString &name);
    Q_INVOKABLE void selectPage();
    Q_INVOKABLE void selectAllMatched();
    Q_INVOKABLE void clearSelection();
    // tag | untag (arg = the tag), disable | enable, group (arg = the group name)
    Q_INVOKABLE void batch(const QString &action, const QString &arg = QString());
    // shows every node one consumer used: the 节点 tab filtered by it
    Q_INVOKABLE void showConsumer(const QString &key);

    // labels and icons, shared with the page
    static QString kindIcon(const QString &kind);   // app monitor, agent sparkles, service send, device wifi, local house
    static QString kindLabel(const QString &kind);
    static QString protocolLabel(const QString &type);
    static QString stateLabel(const QString &state);
    static QString stateTone(const QString &state);  // Badge tone
    static QString groupTypeLabel(const QString &type);
    // purity band of the IP audit (CLIENT_API §3.13): native-residential clean fair polluted unknown
    static QString bandLabel(const QString &band);
    static QString bandTone(const QString &band);  // Badge tone
    static QString actionText(const QString &action, int changed, const QString &arg);
    // JSON → what QML draws; consumers maps a key to its identity (the answer's "consumers")
    static QVariantMap consumerChip(const QString &key, const QJsonObject &consumers);
    static QVariantMap nodeRow(const QJsonObject &node, const QJsonObject &consumers, const QJsonArray &regions);
    static QVariantMap groupRow(const QJsonObject &group, const QJsonObject &consumers);
    static QVariantMap subscriptionView(const QJsonObject &profile, qint64 nowSecs);
    static QVariantMap consumerRow(const QJsonObject &consumer);
    static QVariantMap facetsView(const QJsonObject &facets);
    // 使用者 → 代理组 → 节点 for TopologyGraph from GET /usage consumers: the busiest maxConsumers live ones, link
    // values their live rate split over their chains by connections; ids c:<key>, g:<group>, n:<node>
    static QVariantMap flowGraph(const QJsonArray &consumers, int maxConsumers);
    // the query string of GET /board/nodes for this filter and offset
    static QString nodesPath(const QVariantMap &filter, int offset, int limit);
    // Applies answers; public for tests
    void applyNodes(const QJsonObject &page);
    void applyGroups(const QJsonObject &view);
    void applyUsage(const QJsonObject &view);

signals:
    void changed();
    // one line for a toast after a batch
    void batchDone(const QString &text);

private:
    void load(bool quiet);
    void fail(const QString &code, const QString &message);

    QPointer<QObject> m_backend;
    api::ApiClient *m_api = nullptr;
    QTimer m_poll;
    bool m_active = false, m_loading = false, m_busy = false, m_allMatched = false, m_inFlight = false;
    QString m_tab = QStringLiteral("nodes"), m_error;
    QVariantMap m_filter, m_facets, m_subscription, m_flow;
    QList<QVariantMap> m_rows;
    QVariantList m_groups, m_consumers;
    QSet<QString> m_selected;
    int m_total = 0, m_matched = 0, m_offset = 0, m_seq = 0;
};

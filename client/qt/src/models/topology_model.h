// 拓扑: the live connections folded into four columns for HX-UI-Qt TopologyGraph: 入口 (the listener a
// connection entered by, else its process) → 规则 (type + payload) → 代理组 (the outermost chain hop when the
// chain has one) → 出口 (the final hop: a node, DIRECT, REJECT). Link values are the connections' current rate,
// their count or their bytes so far (`metric`). Rebuilt at most once a second, only while `active` and only when
// the source changed; nodes / links are replaced only when they differ, so an idle graph does not repaint.
// See .agents/notes/implemented/feature/2026-12-19-client-topology.md
#pragma once

#include <QHash>
#include <QPointer>
#include <QTimer>
#include <QVariantList>

#include "api/types.h"
// full types: QPointer members and moc's pointer properties need them
#include "core/client_status.h"
#include "models/connection_model.h"
#include "models/group_model.h"

class TopologyModel : public QObject {
    Q_OBJECT
    Q_PROPERTY(ConnectionModel *source READ source WRITE setSource NOTIFY sourceChanged)
    Q_PROPERTY(GroupModel *groups READ groups WRITE setGroups NOTIFY sourceChanged)
    Q_PROPERTY(ClientStatus *status READ status WRITE setStatus NOTIFY sourceChanged)
    // rate (bytes/s, up + down) | count (connections) | total (bytes so far, up + down)
    Q_PROPERTY(QString metric READ metric WRITE setMetric NOTIFY metricChanged)
    Q_PROPERTY(bool active READ active WRITE setActive NOTIFY activeChanged)
    Q_PROPERTY(QVariantList nodes READ nodes NOTIFY graphChanged)
    Q_PROPERTY(QVariantList links READ links NOTIFY graphChanged)
    // what the graph shows in total (sum over the 入口 column) and over how many connections
    Q_PROPERTY(double total READ total NOTIFY graphChanged)
    Q_PROPERTY(int connections READ connections NOTIFY graphChanged)
public:
    enum class Metric { Rate, Count, Total };
    // Listener ports from the status, to name a connection's inbound by the port it came in on.
    struct Ports {
        int mixed = 0, socks = 0, http = 0, shared = 0, entry = 0;
        bool systemProxy = false;
    };
    struct GroupInfo {
        QString type, now;
    };
    struct Context {
        Ports ports;
        QHash<QString, GroupInfo> groups;   // by group name
        QHash<QString, QString> nodeTypes;  // member name -> protocol (vless, trojan, ...)
    };
    struct Inbound {
        QString key, label, sublabel, icon, tone, filter;
    };
    struct Graph {
        QVariantList nodes, links;
        QHash<QString, QString> filters;  // node id -> text for the 连接 page filter
        double total = 0;
        int connections = 0;
    };

    explicit TopologyModel(QObject *parent = nullptr);

    ConnectionModel *source() const { return m_source; }
    void setSource(ConnectionModel *m);
    GroupModel *groups() const { return m_groups; }
    void setGroups(GroupModel *m);
    ClientStatus *status() const { return m_status; }
    void setStatus(ClientStatus *s);
    QString metric() const;
    void setMetric(const QString &m);
    bool active() const { return m_active; }
    void setActive(bool on);
    QVariantList nodes() const { return m_graph.nodes; }
    QVariantList links() const { return m_graph.links; }
    double total() const { return m_graph.total; }
    int connections() const { return m_graph.connections; }

    // The 连接 page filter text for a node ("" for a folded 「其他」 node or an unknown id).
    Q_INVOKABLE QString filterFor(const QString &id) const { return m_graph.filters.value(id); }
    // Rebuild now (the timer calls this when the source changed).
    Q_INVOKABLE void rebuild();

    // Pure parts, for tests.
    static Graph aggregate(const ConnectionModel &rows, const Context &ctx, Metric metric);
    static Inbound inboundOf(const api::Connection &c, const Ports &ports);
    // Mihomo reports rule types as "RuleSet", "DomainSuffix", "GeoIP"; people know them as in the config
    static QString ruleType(const QString &type);

signals:
    void sourceChanged();
    void metricChanged();
    void activeChanged();
    void graphChanged();

private:
    void markDirty();
    void markContextDirty();
    void watch(QObject *model);
    void tick();
    Context context();

    QPointer<ConnectionModel> m_source;
    QPointer<GroupModel> m_groups;
    QPointer<ClientStatus> m_status;
    Metric m_metric = Metric::Rate;
    bool m_active = false;
    bool m_dirty = true;
    bool m_contextDirty = true;
    Context m_ctx;
    Graph m_graph;
    QTimer m_timer;
};

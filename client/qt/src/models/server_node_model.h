// The server node inventory (GET /api/v1/nodes, docs/CLIENT_UNIFY.md §7 节点) for the 节点 page: name, protocol,
// lifecycle state, last latency, the sources a node came from and its fingerprint (被谁使用 matches on it).
// replace() keeps rows in place when the id list is unchanged, so a refetch after a check does not reset the view.
#pragma once

#include <QAbstractListModel>
#include <QJsonArray>
#include <QStringList>

struct ServerNode {
    QString id, name, protocol, state, error, fingerprint;  // fingerprint: hx-node-<its first 16> in Mihomo
    int latencyMs = -1;  // -1: never measured
    QStringList sources;
    static ServerNode fromJson(const QJsonObject &o);
    bool operator==(const ServerNode &) const = default;
};

class ServerNodeModel : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int count READ rowCount NOTIFY countChanged)
    Q_PROPERTY(int healthy READ healthy NOTIFY countChanged)
public:
    enum Role { IdRole = Qt::UserRole + 1, NameRole, ProtocolRole, StateRole, StateTextRole, LatencyRole, SourcesRole, ErrorRole, FingerprintRole };

    explicit ServerNodeModel(QObject *parent = nullptr);
    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    void replace(const QJsonArray &items);
    // the next page of a paged list (节点 page: one source opened, or a search)
    void append(const QJsonArray &items);
    void clear();
    QStringList ids() const;
    int healthy() const;
    const ServerNode &at(int row) const { return m_rows.at(row); }

    // lifecycle_state -> 中文 (candidate 待检测, healthy 可用, ...)
    static QString stateText(const QString &state);

signals:
    void countChanged();

private:
    QList<ServerNode> m_rows;
};

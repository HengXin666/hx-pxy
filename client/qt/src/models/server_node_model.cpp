#include "models/server_node_model.h"

#include <QJsonObject>

ServerNode ServerNode::fromJson(const QJsonObject &o) {
    ServerNode n;
    n.id = o.value("id").toString();
    n.name = o.value("display_name").toString();
    n.protocol = o.value("protocol").toString();
    n.state = o.value("lifecycle_state").toString();
    n.error = o.value("last_error_message").toString();
    n.fingerprint = o.value("fingerprint").toString().trimmed();
    if (o.contains("last_latency_ms")) n.latencyMs = o.value("last_latency_ms").toInt(-1);
    for (const auto &v : o.value("sources").toArray()) {
        const QString s = v.toObject().value("subscription_name").toString();
        if (!s.isEmpty() && !n.sources.contains(s)) n.sources << s;
    }
    return n;
}

ServerNodeModel::ServerNodeModel(QObject *parent) : QAbstractListModel(parent) {}

int ServerNodeModel::rowCount(const QModelIndex &parent) const { return parent.isValid() ? 0 : int(m_rows.size()); }

QString ServerNodeModel::stateText(const QString &state) {
    if (state == "healthy") return QStringLiteral("可用");
    if (state == "degraded") return QStringLiteral("降级");
    if (state == "quarantined") return QStringLiteral("隔离");
    if (state == "disabled") return QStringLiteral("已禁用");
    if (state == "retired") return QStringLiteral("已退役");
    return QStringLiteral("待检测");
}

QVariant ServerNodeModel::data(const QModelIndex &index, int role) const {
    if (!index.isValid() || index.row() >= m_rows.size()) return {};
    const auto &n = m_rows.at(index.row());
    switch (role) {
    case IdRole: return n.id;
    case NameRole: return n.name;
    case ProtocolRole: return n.protocol;
    case StateRole: return n.state;
    case StateTextRole: return stateText(n.state);
    case LatencyRole: return n.latencyMs;
    case SourcesRole: return n.sources.join(QStringLiteral(", "));
    case ErrorRole: return n.error;
    case FingerprintRole: return n.fingerprint;
    }
    return {};
}

QHash<int, QByteArray> ServerNodeModel::roleNames() const {
    return {{IdRole, "nodeId"},           {NameRole, "name"},       {ProtocolRole, "protocol"},
            {StateRole, "state"},         {StateTextRole, "stateText"}, {LatencyRole, "latency"},
            {SourcesRole, "sources"},     {ErrorRole, "error"},         {FingerprintRole, "fingerprint"}};
}

void ServerNodeModel::replace(const QJsonArray &items) {
    QList<ServerNode> next;
    next.reserve(items.size());
    for (const auto &v : items) next << ServerNode::fromJson(v.toObject());
    bool sameIds = next.size() == m_rows.size();
    for (qsizetype i = 0; sameIds && i < next.size(); ++i) sameIds = next[i].id == m_rows[i].id;
    if (sameIds) {
        for (qsizetype i = 0; i < next.size(); ++i) {
            if (next[i] == m_rows[i]) continue;
            m_rows[i] = next[i];
            emit dataChanged(index(int(i)), index(int(i)));
        }
        emit countChanged();  // healthy may have moved
        return;
    }
    beginResetModel();
    m_rows = std::move(next);
    endResetModel();
    emit countChanged();
}

void ServerNodeModel::append(const QJsonArray &items) {
    if (items.isEmpty()) return;
    beginInsertRows({}, int(m_rows.size()), int(m_rows.size() + items.size() - 1));
    for (const auto &v : items) m_rows << ServerNode::fromJson(v.toObject());
    endInsertRows();
    emit countChanged();
}

void ServerNodeModel::clear() {
    if (m_rows.isEmpty()) return;
    beginResetModel();
    m_rows.clear();
    endResetModel();
    emit countChanged();
}

QStringList ServerNodeModel::ids() const {
    QStringList out;
    for (const auto &n : m_rows) out << n.id;
    return out;
}

int ServerNodeModel::healthy() const {
    int n = 0;
    for (const auto &r : m_rows) n += r.state == QLatin1String("healthy");
    return n;
}

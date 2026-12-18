#include "models/node_model.h"

NodeModel::NodeModel(QObject *parent) : QAbstractListModel(parent) {}

int NodeModel::rowCount(const QModelIndex &parent) const { return parent.isValid() ? 0 : int(m_visible.size()); }

QString NodeModel::delayText(int delay, bool tested) {
    if (!tested) return QStringLiteral("-");
    if (delay <= 0) return QStringLiteral("超时");
    return QStringLiteral("%1 ms").arg(delay);
}

QVariant NodeModel::data(const QModelIndex &index, int role) const {
    if (!index.isValid() || index.row() >= m_visible.size()) return {};
    const auto &n = m_all.at(m_visible.at(index.row()));
    const bool tested = n.delay > 0 || !n.alive;  // delay 0 while alive = not tested yet
    switch (role) {
    case NameRole: return n.name;
    case TypeRole: return n.type;
    case UdpRole: return n.udp;
    case DelayRole: return n.delay;
    case AliveRole: return n.alive;
    case DelayTextRole:
        if (n.type == QLatin1String("direct") || n.type == QLatin1String("reject")) return QString();
        return delayText(n.delay, tested);
    case SelectedRole: return n.name == m_now;
    default: return {};
    }
}

QHash<int, QByteArray> NodeModel::roleNames() const {
    return {{NameRole, "name"},   {TypeRole, "type"},          {UdpRole, "udp"},          {DelayRole, "delay"},
            {AliveRole, "alive"}, {DelayTextRole, "delayText"}, {SelectedRole, "selected"}};
}

bool NodeModel::accepts(const api::ProxyNode &n) const {
    return m_filter.isEmpty() || n.name.contains(m_filter, Qt::CaseInsensitive) ||
           n.type.contains(m_filter, Qt::CaseInsensitive);
}

void NodeModel::rebuildVisible() {
    m_visible.clear();
    for (int i = 0; i < m_all.size(); ++i)
        if (accepts(m_all.at(i))) m_visible << i;
}

void NodeModel::setNodes(const QList<api::ProxyNode> &nodes, const QString &now) {
    bool sameMembers = nodes.size() == m_all.size();
    for (int i = 0; sameMembers && i < nodes.size(); ++i) sameMembers = nodes.at(i).name == m_all.at(i).name;
    if (!sameMembers) {
        beginResetModel();
        m_all = nodes;
        m_now = now;
        rebuildVisible();
        endResetModel();
        emit countChanged();
        return;
    }
    const QString oldNow = m_now;
    m_now = now;
    for (int row = 0; row < m_visible.size(); ++row) {
        const int i = m_visible.at(row);
        const bool nodeChanged = !(m_all.at(i) == nodes.at(i));
        const bool selChanged = (m_all.at(i).name == oldNow) != (m_all.at(i).name == now);
        if (nodeChanged) m_all[i] = nodes.at(i);
        if (nodeChanged || selChanged) emit dataChanged(index(row), index(row));
    }
    // Rows filtered out still take the new values.
    for (int i = 0; i < nodes.size(); ++i) m_all[i] = nodes.at(i);
}

void NodeModel::setFilter(const QString &text) {
    if (text == m_filter) return;
    beginResetModel();
    m_filter = text;
    rebuildVisible();
    endResetModel();
    emit countChanged();
}

bool NodeModel::applyDelays(const QHash<QString, int> &delays) {
    bool any = false;
    for (int i = 0; i < m_all.size(); ++i) {
        const auto it = delays.constFind(m_all.at(i).name);
        if (it == delays.cend()) continue;
        auto &n = m_all[i];
        if (n.delay == it.value() && n.alive == (it.value() > 0)) continue;
        n.delay = it.value();
        n.alive = it.value() > 0;
        any = true;
        const int row = int(m_visible.indexOf(i));
        if (row >= 0) emit dataChanged(index(row), index(row), {DelayRole, AliveRole, DelayTextRole});
    }
    return any;
}

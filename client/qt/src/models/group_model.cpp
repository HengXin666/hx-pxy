#include "models/group_model.h"

#include "models/node_model.h"

GroupModel::GroupModel(QObject *parent) : QAbstractListModel(parent) {}

int GroupModel::rowCount(const QModelIndex &parent) const { return parent.isValid() ? 0 : int(m_rows.size()); }

int GroupModel::delayOf(const api::Group &g) {
    for (const auto &n : g.all)
        if (n.name == g.now) return n.alive ? n.delay : 0;
    return -1;
}

QVariant GroupModel::data(const QModelIndex &index, int role) const {
    if (!index.isValid() || index.row() >= m_rows.size()) return {};
    const auto &r = m_rows.at(index.row());
    const auto &g = r.group;
    switch (role) {
    case NameRole: return g.name;
    case TypeRole: return g.type;
    case NowRole: return g.now;
    case NowDelayRole: return delayOf(g);
    case NowDelayTextRole: {
        for (const auto &n : g.all)
            if (n.name == g.now) {
                if (n.type == QLatin1String("direct") || n.type == QLatin1String("reject")) return QString();
                return NodeModel::delayText(n.delay, n.delay > 0 || !n.alive);
            }
        return QString();
    }
    case IconRole: return g.icon;
    case NodesRole: return QVariant::fromValue(static_cast<QObject *>(r.nodes));
    case NodeCountRole: return int(g.all.size());
    case SelectableRole: return g.type == QLatin1String("select");
    case TestingRole: return m_testing.contains(g.name);
    case ExpandedRole: return !m_collapsed.contains(g.name);
    default: return {};
    }
}

QHash<int, QByteArray> GroupModel::roleNames() const {
    return {{NameRole, "name"},         {TypeRole, "type"},
            {NowRole, "now"},           {NowDelayRole, "nowDelay"},
            {NowDelayTextRole, "nowDelayText"}, {IconRole, "icon"},
            {NodesRole, "nodes"},       {NodeCountRole, "nodeCount"},
            {SelectableRole, "selectable"}, {TestingRole, "testing"},
            {ExpandedRole, "expanded"}};
}

QList<api::Group> GroupModel::visibleOf(const QList<api::Group> &groups) const {
    QList<api::Group> out;
    for (const auto &g : groups)
        if (!g.hidden || (m_showGlobal && g.name == QLatin1String("GLOBAL"))) out << g;
    return out;
}

void GroupModel::rebuild(const QList<api::Group> &visible) {
    beginResetModel();
    for (auto &r : m_rows) r.nodes->deleteLater();
    m_rows.clear();
    for (const auto &g : visible) {
        Row r{g, new NodeModel(this)};
        r.nodes->setNodes(g.all, g.now);
        r.nodes->setFilter(m_filter);
        m_rows << r;
    }
    endResetModel();
    emit countChanged();
}

void GroupModel::replace(const QList<api::Group> &groups) {
    m_all = groups;
    const QList<api::Group> visible = visibleOf(groups);
    bool same = visible.size() == m_rows.size();
    for (int i = 0; same && i < visible.size(); ++i) same = visible.at(i).name == m_rows.at(i).group.name;
    if (!same) {
        rebuild(visible);
        return;
    }
    for (int i = 0; i < visible.size(); ++i) {
        auto &r = m_rows[i];
        if (r.group == visible.at(i)) continue;
        r.group = visible.at(i);
        r.nodes->setNodes(r.group.all, r.group.now);
        emit dataChanged(index(i), index(i), {TypeRole, NowRole, NowDelayRole, NowDelayTextRole, IconRole,
                                              NodeCountRole, SelectableRole});
    }
}

void GroupModel::applyDelays(const QHash<QString, int> &delays) {
    for (auto &g : m_all)
        for (auto &n : g.all)
            if (const auto it = delays.constFind(n.name); it != delays.cend()) {
                n.delay = it.value();
                n.alive = it.value() > 0;
            }
    for (int i = 0; i < m_rows.size(); ++i) {
        auto &r = m_rows[i];
        if (!r.nodes->applyDelays(delays)) continue;
        r.group.all = r.nodes->all();
        emit dataChanged(index(i), index(i), {NowDelayRole, NowDelayTextRole});
    }
}

int GroupModel::rowOf(const QString &name) const {
    for (int i = 0; i < m_rows.size(); ++i)
        if (m_rows.at(i).group.name == name) return i;
    return -1;
}

void GroupModel::setTesting(const QString &group, bool on) {
    if (on == m_testing.contains(group)) return;
    if (on) m_testing.insert(group); else m_testing.remove(group);
    const int row = rowOf(group);
    if (row >= 0) emit dataChanged(index(row), index(row), {TestingRole});
}

void GroupModel::setExpanded(const QString &group, bool on) {
    if (on != m_collapsed.contains(group)) return;
    if (on) m_collapsed.remove(group); else m_collapsed.insert(group);
    const int row = rowOf(group);
    if (row >= 0) emit dataChanged(index(row), index(row), {ExpandedRole});
}

void GroupModel::expandAll(bool on) {
    for (const auto &r : m_rows) {
        if (on) m_collapsed.remove(r.group.name); else m_collapsed.insert(r.group.name);
    }
    if (!m_rows.isEmpty()) emit dataChanged(index(0), index(int(m_rows.size()) - 1), {ExpandedRole});
}

void GroupModel::setFilter(const QString &f) {
    if (f == m_filter) return;
    m_filter = f;
    for (auto &r : m_rows) r.nodes->setFilter(f);
    emit filterChanged();
}

void GroupModel::setShowGlobal(bool on) {
    if (on == m_showGlobal) return;
    m_showGlobal = on;
    rebuild(visibleOf(m_all));
    emit showGlobalChanged();
}

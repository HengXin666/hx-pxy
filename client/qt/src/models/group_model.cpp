#include "models/group_model.h"

#include "models/node_model.h"

#include <algorithm>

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
    case ExpandedRole: return expandedOf(index.row());
    case ProgressRole: return m_progress.value(g.name);
    case UserHiddenRole: return g.userHidden;
    case RoleTextRole: return m_route.role.value(g.name);
    case OnChainRole: return m_route.chain.contains(g.name);
    case RuleCountRole: return m_route.ruleCount.value(g.name);
    case AliveCountRole: {
        int alive = 0;
        for (const auto &n : g.all) alive += n.alive && n.delay > 0;
        return alive;
    }
    default: return {};
    }
}

QHash<int, QByteArray> GroupModel::roleNames() const {
    return {{NameRole, "name"},         {TypeRole, "type"},
            {NowRole, "now"},           {NowDelayRole, "nowDelay"},
            {NowDelayTextRole, "nowDelayText"}, {IconRole, "icon"},
            {NodesRole, "nodes"},       {NodeCountRole, "nodeCount"},
            {SelectableRole, "selectable"}, {TestingRole, "testing"},
            {ExpandedRole, "expanded"}, {ProgressRole, "progress"}, {AliveCountRole, "aliveCount"},
            {UserHiddenRole, "userHidden"}, {RoleTextRole, "roleText"}, {OnChainRole, "onChain"},
            {RuleCountRole, "ruleCount"}};
}

QList<api::Group> GroupModel::visibleOf(const QList<api::Group> &groups) const {
    QList<api::Group> out;
    for (const auto &g : groups) {
        if (g.hidden && !(m_showGlobal && g.name == QLatin1String("GLOBAL"))) continue;
        if (g.userHidden && !m_showHidden) continue;
        out << g;
    }
    return out;
}

void GroupModel::rebuild(const QList<api::Group> &visible) {
    beginResetModel();
    for (auto &r : m_rows) r.nodes->deleteLater();
    m_rows.clear();
    for (const auto &g : visible) {
        Row r{g, new NodeModel(this)};
        applyView(r.nodes);
        r.nodes->setNodes(g.all, g.now);
        r.nodes->setFilter(m_filter);
        r.nodes->setRegion(m_region);
        r.nodes->setSingleTesting(m_single);
        m_rows << r;
    }
    endResetModel();
    emit countChanged();
}

QList<api::Group> GroupModel::withOverlay(QList<api::Group> groups) const {
    if (m_overlay.isEmpty()) return groups;
    for (auto &g : groups)
        for (auto &n : g.all)
            if (const auto it = m_overlay.constFind(n.name); it != m_overlay.cend()) {
                n.delay = it.value();
                n.alive = it.value() > 0;
            }
    return groups;
}

void GroupModel::applyView(NodeModel *nodes) const {
    const auto sort = m_sortMode == QLatin1String("name") ? NodeModel::Sort::Name
                    : m_sortMode == QLatin1String("latency") ? NodeModel::Sort::Latency : NodeModel::Sort::Config;
    nodes->setView(sort, m_hideUnreachable);
}

void GroupModel::replace(const QList<api::Group> &incoming) {
    const QList<api::Group> groups = withOverlay(incoming);
    m_all = groups;
    updateRegions();
    updateRoutes();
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
                                              NodeCountRole, SelectableRole, AliveCountRole, UserHiddenRole});
    }
    if (!m_rows.isEmpty()) emit dataChanged(index(0), index(int(m_rows.size()) - 1), {RoleTextRole, OnChainRole, RuleCountRole});
    emit countChanged();  // hiddenCount may have moved without a reset
}

void GroupModel::applyDelays(const QHash<QString, int> &delays, bool sticky) {
    for (auto it = delays.cbegin(); it != delays.cend(); ++it) {
        if (sticky) m_overlay.insert(it.key(), it.value());
        else m_overlay.remove(it.key());
    }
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
        emit dataChanged(index(i), index(i), {NowDelayRole, NowDelayTextRole, AliveCountRole});
    }
}

void GroupModel::setProgress(const QString &group, const QString &progress, const QSet<QString> &pending) {
    if (progress.isEmpty()) m_progress.remove(group);
    else m_progress.insert(group, progress);
    const int row = rowOf(group);
    if (row < 0) return;
    m_rows.at(row).nodes->setPending(pending);
    emit dataChanged(index(row), index(row), {ProgressRole});
}

void GroupModel::setNodeTesting(const QString &node, bool on) {
    if (on == m_single.contains(node)) return;
    if (on) m_single.insert(node); else m_single.remove(node);
    for (auto &r : m_rows) r.nodes->setSingleTesting(m_single);
}

QStringList GroupModel::memberNames(const QString &group) const {
    QStringList out;
    for (const auto &g : m_all)
        if (g.name == group)
            for (const auto &n : g.all) out << n.name;
    return out;
}

QString GroupModel::nowOf(const QString &group) const {
    for (const auto &g : m_all)
        if (g.name == group) return g.now;
    return {};
}

int GroupModel::hiddenCount() const {
    int n = 0;
    for (const auto &g : m_all) n += g.userHidden && !g.hidden;
    return n;
}

void GroupModel::setShowHidden(bool on) {
    if (on == m_showHidden) return;
    m_showHidden = on;
    rebuild(visibleOf(m_all));
    emit showHiddenChanged();
}

QStringList GroupModel::testableMembers(const QString &group) const {
    if (const int row = rowOf(group); row >= 0) return m_rows.at(row).nodes->testable();
    QStringList out;  // a group the page does not show (the tray's menus): every measurable member
    for (const auto &g : m_all)
        if (g.name == group)
            for (const auto &n : g.all)
                if (NodeModel::measurable(n)) out << n.name;
    return out;
}

void GroupModel::setRegion(const QString &code) {
    if (code == m_region) return;
    m_region = code;
    for (auto &r : m_rows) r.nodes->setRegion(code);
    emit regionChanged();
}

// Regions of the subscription's nodes, each node counted once however many groups list it
void GroupModel::updateRegions() {
    QHash<QString, int> counts;
    QSet<QString> seen;
    for (const auto &g : m_all)
        for (const auto &n : g.all)
            if (!n.region.isEmpty() && !n.placeholder && !seen.contains(n.name)) {
                seen.insert(n.name);
                ++counts[n.region];
            }
    QList<QPair<QString, int>> sorted;
    for (auto it = counts.cbegin(); it != counts.cend(); ++it) sorted << qMakePair(it.key(), it.value());
    std::sort(sorted.begin(), sorted.end(), [](const auto &a, const auto &b) {
        return a.second != b.second ? a.second > b.second : a.first < b.first;
    });
    QVariantList next;
    for (const auto &[code, count] : sorted) {
        QString flag;  // regional indicator symbols spell the flag of a two-letter code
        for (const QChar c : code) flag += QString::fromUcs4(std::u32string{char32_t(0x1F1E6 + (c.unicode() - 'A'))}.data(), 1);
        next << QVariantMap{{"code", code}, {"label", NodeModel::regionName(code)}, {"flag", flag}, {"count", count}};
    }
    if (next == m_regions) return;
    m_regions = next;
    emit regionsChanged();
}

void GroupModel::setRules(const QList<api::Rule> &rules) {
    m_rules = rules;
    updateRoutes();
    if (!m_rows.isEmpty()) emit dataChanged(index(0), index(int(m_rows.size()) - 1), {RoleTextRole, OnChainRole, RuleCountRole});
}

void GroupModel::setMode(const QString &mode) {
    if (mode == m_mode) return;
    m_mode = mode;
    updateRoutes();
    if (!m_rows.isEmpty()) emit dataChanged(index(0), index(int(m_rows.size()) - 1), {RoleTextRole, OnChainRole, RuleCountRole});
}

void GroupModel::updateRoutes() {
    routes::Summary next = routes::summarize(m_rules, m_all, m_mode);
    const bool changed = next.mode != m_route.mode || next.entry != m_route.entry || next.chain != m_route.chain ||
                         next.layers != m_route.layers || next.total != m_route.total;
    m_route = std::move(next);
    if (changed) emit routeChanged();
}

QVariantList GroupModel::routeLayers() const {
    QVariantList out;
    for (const auto &l : m_route.layers) out << QVariantMap{{"key", l.key}, {"label", l.label}, {"count", l.count}};
    return out;
}

void GroupModel::setSortMode(const QString &m) {
    if (m == m_sortMode) return;
    m_sortMode = m;
    for (auto &r : m_rows) applyView(r.nodes);
    emit viewChanged();
}

void GroupModel::setHideUnreachable(bool on) {
    if (on == m_hideUnreachable) return;
    m_hideUnreachable = on;
    for (auto &r : m_rows) applyView(r.nodes);
    emit viewChanged();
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

int GroupModel::primaryRow() const {
    for (int i = 0; i < m_rows.size(); ++i) {
        const auto &g = m_rows.at(i).group;
        if (g.type == QLatin1String("select") && g.name != QLatin1String("GLOBAL")) return i;
    }
    return -1;
}

bool GroupModel::expandedOf(int row) const {
    const QString &name = m_rows.at(row).group.name;
    if (m_opened.contains(name)) return true;
    if (m_collapsed.contains(name)) return false;
    return row == primaryRow() && m_rows.at(row).group.all.size() <= kAutoExpandLimit;
}

void GroupModel::setExpanded(const QString &group, bool on) {
    const int row = rowOf(group);
    if (row >= 0 && expandedOf(row) == on) return;
    if (on) { m_opened.insert(group); m_collapsed.remove(group); }
    else { m_opened.remove(group); m_collapsed.insert(group); }
    if (row >= 0) emit dataChanged(index(row), index(row), {ExpandedRole});
}

void GroupModel::expandAll(bool on) {
    for (const auto &r : m_rows) {
        if (on) { m_opened.insert(r.group.name); m_collapsed.remove(r.group.name); }
        else { m_opened.remove(r.group.name); m_collapsed.insert(r.group.name); }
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

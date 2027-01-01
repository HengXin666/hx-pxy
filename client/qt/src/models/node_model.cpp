#include "models/node_model.h"

#include <algorithm>

#include "models/brand_match.h"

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
    case TestingRole: return m_pending.contains(n.name) || m_single.contains(n.name);
    case FlagRole: return brand::flagOf(n.name);
    case LabelRole: return brand::withoutFlag(n.name);
    case BrandRole: return brand::forName(n.name);
    case RegionRole: return n.region;
    case SourceRole: {
        if (n.origin == QLatin1String("egress")) return QStringLiteral("自建出口组");
        if (n.origin == QLatin1String("group")) return QStringLiteral("代理组");
        return regionName(n.region);
    }
    default: return {};
    }
}

int NodeModel::rowOf(const QString &name) const {
    const int i = m_index.value(name, -1);
    return i < 0 ? -1 : m_rowOf.at(i);
}

QHash<int, QByteArray> NodeModel::roleNames() const {
    return {{NameRole, "name"},   {TypeRole, "type"},          {UdpRole, "udp"},          {DelayRole, "delay"},
            {AliveRole, "alive"}, {DelayTextRole, "delayText"}, {SelectedRole, "selected"}, {TestingRole, "testing"},
            {FlagRole, "flag"},   {LabelRole, "label"},         {BrandRole, "brand"},
            {RegionRole, "region"}, {SourceRole, "source"}};
}

bool NodeModel::measurable(const api::ProxyNode &n) {
    return n.type != QLatin1String("direct") && n.type != QLatin1String("reject") && !n.placeholder;
}

QString NodeModel::regionName(const QString &code) {
    static const QHash<QString, QString> names{
        {"HK", "香港"}, {"TW", "台湾"}, {"JP", "日本"}, {"SG", "新加坡"}, {"US", "美国"}, {"KR", "韩国"}, {"GB", "英国"},
        {"DE", "德国"}, {"FR", "法国"}, {"NL", "荷兰"}, {"CA", "加拿大"}, {"AU", "澳大利亚"}, {"RU", "俄罗斯"},
        {"IN", "印度"}, {"TR", "土耳其"}, {"BR", "巴西"}, {"AR", "阿根廷"}, {"VN", "越南"}, {"TH", "泰国"},
        {"MY", "马来西亚"}, {"PH", "菲律宾"}, {"MO", "澳门"}, {"CN", "中国"}};
    return names.value(code, code);
}

QStringList NodeModel::testable() const {
    QStringList out;
    for (int i : m_visible)
        if (measurable(m_all.at(i))) out << m_all.at(i).name;
    return out;
}

void NodeModel::setRegion(const QString &region) {
    if (region == m_region) return;
    m_region = region;
    refreshVisible({}, {});
}

bool NodeModel::accepts(const api::ProxyNode &n) const {
    if (n.name != m_now && n.placeholder) return false;
    if (!m_region.isEmpty() && n.name != m_now && n.region != m_region) return false;
    if (m_hideDead && n.name != m_now && !n.alive && n.type != QLatin1String("direct") && n.type != QLatin1String("reject"))
        return false;
    return m_parsed.accepts(n);
}

QList<int> NodeModel::computeVisible() const {
    QList<int> out;
    out.reserve(m_all.size());
    for (int i = 0; i < m_all.size(); ++i)
        if (accepts(m_all.at(i))) out << i;
    if (m_sort == Sort::Name) {
        std::stable_sort(out.begin(), out.end(), [this](int a, int b) {
            return QString::localeAwareCompare(m_all.at(a).name, m_all.at(b).name) < 0;
        });
    } else if (m_sort == Sort::Latency) {
        // measured fastest first, then timeouts, then untested; ties keep config order
        const auto rank = [this](int i) {
            const auto &n = m_all.at(i);
            if (n.delay > 0) return qint64(n.delay);
            return n.alive ? qint64(2) << 40 : qint64(1) << 40;
        };
        std::stable_sort(out.begin(), out.end(), [&rank](int a, int b) { return rank(a) < rank(b); });
    }
    return out;
}

void NodeModel::setVisible(QList<int> next) {
    m_visible = std::move(next);
    m_rowOf.fill(-1, m_all.size());
    for (int row = 0; row < m_visible.size(); ++row) m_rowOf[m_visible.at(row)] = row;
}

void NodeModel::reindex() {
    m_index.clear();
    m_index.reserve(m_all.size());
    for (int i = 0; i < m_all.size(); ++i) m_index.insert(m_all.at(i).name, i);
}

// A few changed members are reported row by row; many (a `groups` copy after a health check round can touch
// every member of a group of thousands) in contiguous ranges, or once for all rows when most of them changed
void NodeModel::emitChanged(const QList<int> &changedAll, const QList<int> &roles) {
    QList<int> rows;
    rows.reserve(changedAll.size());
    for (int i : changedAll)
        if (const int row = m_rowOf.at(i); row >= 0) rows << row;
    if (rows.size() <= kFewRows) {
        for (int row : rows) emit dataChanged(index(row), index(row), roles);
        return;
    }
    if (rows.size() > m_visible.size() / 4) {
        emit dataChanged(index(0), index(int(m_visible.size()) - 1), roles);
        return;
    }
    std::sort(rows.begin(), rows.end());
    for (int a = 0; a < rows.size();) {
        int b = a;
        while (b + 1 < rows.size() && rows.at(b + 1) == rows.at(b) + 1) ++b;
        emit dataChanged(index(rows.at(a)), index(rows.at(b)), roles);
        a = b + 1;
    }
}

/**
 * 可见行重算后按需逐行通知, 小量换序用行移动, 大量换序一次 reset
 * .agents/notes/implemented/bug-fix/2026-12-28-client-big-groups-linear-updates.md
 */
void NodeModel::refreshVisible(const QList<int> &changedAll, const QList<int> &roles) {
    QList<int> next = computeVisible();
    if (next == m_visible) {
        emitChanged(changedAll, roles);
        return;
    }
    const bool same = sameRows(next, m_visible);
    // Sorted by latency, every result would reorder the grid; while a group test streams the order holds and
    // only the tiles change, then the rows glide to their places once.
    if (same && m_sort == Sort::Latency && !m_pending.isEmpty()) {
        emitChanged(changedAll, roles);
        return;
    }
    if (same) {
        const QList<bool> keep = keptInPlace(next);
        if (keep.count(false) <= kFewRows) {
            moveTo(next, keep);
            emitChanged(changedAll, roles);
            return;
        }
    }
    // A new set of rows, or a reorder of many: one reset; the grid rebuilds only the tiles in view.
    beginResetModel();
    setVisible(std::move(next));
    endResetModel();
    emit countChanged();
}

bool NodeModel::sameRows(QList<int> a, QList<int> b) {
    if (a.size() != b.size()) return false;
    std::sort(a.begin(), a.end());
    std::sort(b.begin(), b.end());
    return a == b;
}

// A longest run of `next` that is already in the current order (longest increasing subsequence of the current
// rows): those members stay, every other one is one row move
QList<bool> NodeModel::keptInPlace(const QList<int> &next) const {
    const int n = int(next.size());
    QList<int> tails, tailAt, prev(n, -1);
    for (int i = 0; i < n; ++i) {
        const int row = m_rowOf.at(next.at(i));
        const int k = int(std::lower_bound(tails.begin(), tails.end(), row) - tails.begin());
        if (k == tails.size()) {
            tails << row;
            tailAt << i;
        } else {
            tails[k] = row;
            tailAt[k] = i;
        }
        prev[i] = k > 0 ? tailAt.at(k - 1) : -1;
    }
    QList<bool> keep(n, false);
    for (int i = tailAt.isEmpty() ? -1 : tailAt.last(); i >= 0; i = prev.at(i)) keep[i] = true;
    return keep;
}

void NodeModel::moveTo(const QList<int> &next, const QList<bool> &keep) {
    for (int i = 0; i < next.size(); ++i) {
        if (keep.at(i)) continue;
        // each moved member lands right after the member before it in `next`
        const int from = int(m_visible.indexOf(next.at(i)));
        int to = 0;
        if (i > 0) {
            const int pred = int(m_visible.indexOf(next.at(i - 1)));
            to = pred > from ? pred : pred + 1;
        }
        if (to == from) continue;
        beginMoveRows({}, from, from, {}, to > from ? to + 1 : to);
        m_visible.move(from, to);
        endMoveRows();
    }
    setVisible(m_visible);
}

void NodeModel::setView(Sort sort, bool hideDead) {
    if (sort == m_sort && hideDead == m_hideDead) return;
    m_sort = sort;
    m_hideDead = hideDead;
    refreshVisible({}, {});
}

void NodeModel::emitTesting(const QSet<QString> &before) {
    const QSet<QString> after = m_pending + m_single;
    QList<int> changed;
    for (const QString &name : before)
        if (!after.contains(name)) changed << m_index.value(name, -1);
    for (const QString &name : after)
        if (!before.contains(name)) changed << m_index.value(name, -1);
    changed.removeAll(-1);
    emitChanged(changed, {TestingRole});
}

void NodeModel::setPending(const QSet<QString> &names) {
    if (names == m_pending) return;
    const QSet<QString> before = m_pending + m_single;
    const bool ended = !m_pending.isEmpty() && names.isEmpty();
    m_pending = names;
    emitTesting(before);
    if (ended) refreshVisible({}, {});  // the order held during the test; settle it now
}

void NodeModel::setSingleTesting(const QSet<QString> &names) {
    if (names == m_single) return;
    const QSet<QString> before = m_pending + m_single;
    m_single = names;
    emitTesting(before);
}

void NodeModel::setNodes(const QList<api::ProxyNode> &nodes, const QString &now) {
    bool sameMembers = nodes.size() == m_all.size();
    for (int i = 0; sameMembers && i < nodes.size(); ++i) sameMembers = nodes.at(i).name == m_all.at(i).name;
    if (!sameMembers) {
        beginResetModel();
        m_all = nodes;
        m_now = now;
        reindex();
        setVisible(computeVisible());
        endResetModel();
        emit countChanged();
        return;
    }
    const QString oldNow = m_now;
    m_now = now;
    QList<int> changed;
    for (int i = 0; i < nodes.size(); ++i) {
        const bool nodeChanged = !(m_all.at(i) == nodes.at(i));
        const bool selChanged = (m_all.at(i).name == oldNow) != (m_all.at(i).name == now);
        if (nodeChanged || selChanged) changed << i;
    }
    if (changed.isEmpty()) return;
    m_all = nodes;  // shares the incoming list instead of copying member by member
    // Rows filtered out still take the new values; a sort by latency or a hidden dead node may reorder.
    refreshVisible(changed, {});
}

void NodeModel::setFilter(const QString &text) {
    if (text == m_filter) return;
    m_filter = text;
    m_parsed = NodeFilter::parse(text);
    refreshVisible({}, {});
}

bool NodeModel::applyDelays(const QHash<QString, int> &delays) {
    QList<int> changed;
    for (auto it = delays.cbegin(); it != delays.cend(); ++it) {
        const int i = m_index.value(it.key(), -1);
        if (i < 0) continue;
        const auto &cur = m_all.at(i);
        if (cur.delay == it.value() && cur.alive == (it.value() > 0)) continue;
        auto &n = m_all[i];
        n.delay = it.value();
        n.alive = it.value() > 0;
        changed << i;
    }
    if (changed.isEmpty()) return false;
    refreshVisible(changed, {DelayRole, AliveRole, DelayTextRole});
    return true;
}

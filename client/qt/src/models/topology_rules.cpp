#include "models/topology_rules.h"

#include "models/brand_match.h"
#include "models/rule_model.h"

/**
 * 规则拓扑的行按规则序号作键, 追加分页与原地刷新都不重置视图
 * .agents/notes/implemented/feature/2027-01-02-rule-topology-qt.md
 */
TopologyRule TopologyRule::fromJson(const QJsonObject &o) {
    TopologyRule r;
    r.index = o.value("index").toInt();
    r.text = o.value("text").toString();
    r.type = o.value("type").toString();
    r.payload = o.value("payload").toString();
    r.target = o.value("target").toString();
    r.targetKind = o.value("targetKind").toString();
    r.source = o.value("source").toString();
    r.fallback = o.value("fallback").toBool();
    r.edited = o.value("edited").toBool();
    r.hits = o.value("hits").toInt();
    r.rate = qint64(o.value("rate").toDouble());
    return r;
}

TopologyGroupInfo TopologyGroupInfo::fromJson(const QJsonObject &o) {
    TopologyGroupInfo g;
    g.name = o.value("name").toString();
    g.type = o.value("type").toString();
    g.now = o.value("now").toString();
    g.size = o.value("size").toInt();
    g.rules = o.value("rules").toInt();
    g.user = o.value("user").toBool();
    return g;
}

TopologyRuleRows::TopologyRuleRows(QObject *parent) : QAbstractListModel(parent) {}

int TopologyRuleRows::rowCount(const QModelIndex &parent) const { return parent.isValid() ? 0 : int(m_rules.size()); }

QVariant TopologyRuleRows::data(const QModelIndex &index, int role) const {
    if (!index.isValid() || index.row() >= m_rules.size()) return {};
    const TopologyRule &r = m_rules.at(index.row());
    switch (role) {
    case RuleIndexRole: return r.index;
    case TextRole: return r.text;
    case RuleTypeRole: return r.type;
    case PayloadRole: return r.payload;
    case TargetRole: return r.target;
    case TargetKindRole: return r.targetKind;
    case SourceRole: return r.source;
    case SourceLabelRole: return RuleModel::sourceLabel(r.source);
    case FallbackRole: return r.fallback;
    case EditedRole: return r.edited;
    case HitsRole: return r.hits;
    case RateRole: return double(r.rate);
    case BusyRole: return m_busy.contains(r.index);
    case BrandRole: return brand::forRule(r.type, r.payload);
    case TargetBrandRole: return r.targetKind == QLatin1String("group") ? brand::forName(r.target) : QString();
    case GroupTypeRole: return m_groups.value(r.target).type;
    case GroupNowRole: return m_groups.value(r.target).now;
    case GroupSizeRole: return m_groups.value(r.target).size;
    case GroupUserRole: return m_groups.value(r.target).user;
    default: return {};
    }
}

QHash<int, QByteArray> TopologyRuleRows::roleNames() const {
    return {{RuleIndexRole, "ruleIndex"},
            {TextRole, "ruleText"},
            {RuleTypeRole, "ruleType"},
            {PayloadRole, "payload"},
            {TargetRole, "target"},
            {TargetKindRole, "targetKind"},
            {SourceRole, "source"},
            {SourceLabelRole, "sourceLabel"},
            {FallbackRole, "fallback"},
            {EditedRole, "edited"},
            {HitsRole, "hits"},
            {RateRole, "rate"},
            {BusyRole, "busy"},
            {BrandRole, "brand"},
            {TargetBrandRole, "targetBrand"},
            {GroupTypeRole, "groupType"},
            {GroupNowRole, "groupNow"},
            {GroupSizeRole, "groupSize"},
            {GroupUserRole, "groupUser"}};
}

void TopologyRuleRows::replace(const QList<TopologyRule> &rules) {
    beginResetModel();
    m_rules = rules;
    m_busy.clear();
    endResetModel();
    emit countChanged();
}

void TopologyRuleRows::append(const QList<TopologyRule> &rules) {
    if (rules.isEmpty()) return;
    const int first = int(m_rules.size());
    beginInsertRows({}, first, first + int(rules.size()) - 1);
    m_rules += rules;
    endInsertRows();
    emit countChanged();
}

bool TopologyRuleRows::refreshPrefix(const QList<TopologyRule> &rules) {
    if (rules.size() > m_rules.size()) return false;
    for (qsizetype i = 0; i < rules.size(); ++i)
        if (rules[i].index != m_rules[i].index) return false;
    for (qsizetype i = 0; i < rules.size(); ++i) {
        if (rules[i] == m_rules[i]) continue;
        m_rules[i] = rules[i];
        emit dataChanged(index(int(i)), index(int(i)));
    }
    return true;
}

void TopologyRuleRows::mergeGroups(const QHash<QString, TopologyGroupInfo> &groups) {
    QSet<QString> changed;
    for (auto it = groups.cbegin(); it != groups.cend(); ++it) {
        if (m_groups.value(it.key()) == it.value()) continue;
        m_groups.insert(it.key(), it.value());
        changed.insert(it.key());
    }
    if (changed.isEmpty()) return;
    for (qsizetype i = 0; i < m_rules.size(); ++i)
        if (changed.contains(m_rules[i].target)) emit dataChanged(index(int(i)), index(int(i)));
}

void TopologyRuleRows::setBusy(int ruleIndex, bool busy) {
    const int row = rowOfIndex(ruleIndex);
    if (busy ? m_busy.contains(ruleIndex) : !m_busy.contains(ruleIndex)) return;
    if (busy)
        m_busy.insert(ruleIndex);
    else
        m_busy.remove(ruleIndex);
    if (row >= 0) emit dataChanged(index(row), index(row), {BusyRole});
}

void TopologyRuleRows::setTarget(int ruleIndex, const QString &text, const QString &target, const QString &kind,
                                 bool edited) {
    const int row = rowOfIndex(ruleIndex);
    if (row < 0) return;
    TopologyRule &r = m_rules[row];
    r.text = text;
    r.target = target;
    r.targetKind = kind;
    r.edited = edited;
    emit dataChanged(index(row), index(row));
}

int TopologyRuleRows::rowOfIndex(int ruleIndex) const {
    // rules arrive in match order, so the index is sorted: binary search
    int lo = 0, hi = int(m_rules.size()) - 1;
    while (lo <= hi) {
        const int mid = (lo + hi) / 2;
        const int v = m_rules[mid].index;
        if (v == ruleIndex) return mid;
        if (v < ruleIndex)
            lo = mid + 1;
        else
            hi = mid - 1;
    }
    return -1;
}

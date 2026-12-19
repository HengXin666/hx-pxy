#include "models/rule_group_model.h"

#include <QDateTime>
#include <QJsonArray>

#include "models/brand_match.h"
#include "models/rule_model.h"

namespace {

RuleItem ruleFrom(const QJsonObject &o) {
    RuleItem r;
    r.index = o.value("index").toInt();
    r.type = o.value("type").toString();
    r.payload = o.value("payload").toString();
    r.proxy = o.value("proxy").toString();
    r.source = o.value("source").toString();
    r.setBehavior = o.value("setBehavior").toString();
    r.setCount = o.value("setCount").toInt();
    return r;
}

RuleGroup groupFrom(const QJsonObject &o) {
    RuleGroup g;
    g.key = o.value("key").toString();
    g.label = o.value("label").toString();
    g.source = o.value("source").toString();
    g.proxy = o.value("proxy").toString();
    g.first = o.value("first").toInt();
    g.last = o.value("last").toInt();
    g.count = o.value("count").toInt();
    g.total = o.value("total").toInt();
    g.ruleSets = o.value("ruleSets").toInt();
    g.coverage = o.value("coverage").toInt();
    for (const auto &v : o.value("rules").toArray()) g.rules << ruleFrom(v.toObject());
    return g;
}

}  // namespace

RuleGroupModel::RuleGroupModel(QObject *parent) : QAbstractListModel(parent) {}

int RuleGroupModel::rowCount(const QModelIndex &parent) const { return parent.isValid() ? 0 : int(m_rows.size()); }

QVariant RuleGroupModel::data(const QModelIndex &index, int role) const {
    if (!index.isValid() || index.row() >= m_rows.size()) return {};
    const Row row = m_rows.at(index.row());
    const RuleGroup &g = m_groups.at(row.group);
    const bool header = row.rule < 0;
    if (role == KindRole) return header ? QStringLiteral("group") : QStringLiteral("rule");
    if (role == KeyRole) return g.key;
    if (header) {
        switch (role) {
        case LabelRole: return g.label;
        case SourceRole: return g.source;
        case SourceLabelRole: return g.source.isEmpty() ? QString() : RuleModel::sourceLabel(g.source);
        case ProxyRole: return g.proxy;
        case CountRole: return g.count;
        case TotalRole: return g.total;
        case RuleSetsRole: return g.ruleSets;
        case CoverageRole: return g.coverage;
        case RangeRole:
            return g.first == g.last ? QStringLiteral("#%1").arg(g.first)
                                     : QStringLiteral("#%1 – #%2").arg(g.first).arg(g.last);
        case ExpandedRole: return m_open.contains(g.key);
        case BrandRole: return brand::forName(g.proxy.isEmpty() ? g.label : g.proxy);
        case ProxyBrandRole: return brand::forName(g.proxy);
        default: return {};
        }
    }
    const RuleItem &r = g.rules.at(row.rule);
    switch (role) {
    case IndexRole: return r.index;
    case TypeRole: return r.type;
    case PayloadRole: return r.payload;
    case ProxyRole: return r.proxy;
    case SourceRole: return r.source;
    case SourceLabelRole: return RuleModel::sourceLabel(r.source);
    case SetTextRole:
        if (r.setBehavior.isEmpty() && r.setCount == 0) return QString();
        return (r.setBehavior.isEmpty() ? QString() : r.setBehavior + QStringLiteral(" · ")) +
               QStringLiteral("%1 条").arg(r.setCount);
    case BrandRole: return brand::forRule(r.type, r.payload);
    case ProxyBrandRole: return brand::forName(r.proxy);
    default: return {};
    }
}

QHash<int, QByteArray> RuleGroupModel::roleNames() const {
    return {{KindRole, "kind"},         {KeyRole, "groupKey"},   {LabelRole, "label"},
            {SourceRole, "source"},     {SourceLabelRole, "sourceLabel"}, {ProxyRole, "proxy"},
            {CountRole, "count"},       {TotalRole, "total"},    {RuleSetsRole, "ruleSets"},
            {CoverageRole, "coverage"}, {RangeRole, "range"},    {ExpandedRole, "expanded"},
            {IndexRole, "ruleIndex"},   {TypeRole, "ruleType"},  {PayloadRole, "payload"},
            {SetTextRole, "setText"},   {BrandRole, "brand"},    {ProxyBrandRole, "proxyBrand"}};
}

void RuleGroupModel::rebuild() {
    beginResetModel();
    m_rows.clear();
    for (int gi = 0; gi < m_groups.size(); ++gi) {
        m_rows << Row{gi, -1};
        if (!m_open.contains(m_groups.at(gi).key)) continue;
        for (int ri = 0; ri < m_groups.at(gi).rules.size(); ++ri) m_rows << Row{gi, ri};
    }
    endResetModel();
}

void RuleGroupModel::replace(const QJsonObject &doc) {
    // A stale answer (the user changed the grouping or query since) is dropped; the newer request follows.
    if (doc.value("by").toString(m_by) != m_by || doc.value("query").toString() != m_query) return;
    m_groups.clear();
    for (const auto &v : doc.value("groups").toArray()) m_groups << groupFrom(v.toObject());
    m_total = doc.value("total").toInt();
    m_matched = doc.value("matched").toInt();
    if (!m_query.isEmpty())
        for (const auto &g : m_groups) m_open.insert(g.key);
    m_loading = false;
    rebuild();
    emit summaryChanged();
}

void RuleGroupModel::setLoading(bool on) {
    if (on == m_loading) return;
    m_loading = on;
    emit summaryChanged();
}

void RuleGroupModel::setBy(const QString &by) {
    if (by == m_by) return;
    m_by = by;
    m_open.clear();  // keys of another grouping mean nothing here
    emit queryChanged();
}

void RuleGroupModel::setQuery(const QString &q) {
    const QString t = q.trimmed();
    if (t == m_query) return;
    if (t.isEmpty() && !m_query.isEmpty()) m_open.clear();  // leaving a search folds back up
    m_query = t;
    emit queryChanged();
}

void RuleGroupModel::toggle(const QString &key) {
    int gi = -1;
    for (int i = 0; i < m_groups.size(); ++i)
        if (m_groups.at(i).key == key) gi = i;
    if (gi < 0) return;
    int header = -1;
    for (int i = 0; i < m_rows.size(); ++i)
        if (m_rows.at(i).group == gi && m_rows.at(i).rule < 0) header = i;
    const int n = int(m_groups.at(gi).rules.size());
    if (m_open.remove(key)) {
        if (n > 0) {
            beginRemoveRows({}, header + 1, header + n);
            m_rows.remove(header + 1, n);
            endRemoveRows();
        }
    } else {
        m_open.insert(key);
        if (n > 0) {
            beginInsertRows({}, header + 1, header + n);
            for (int ri = n - 1; ri >= 0; --ri) m_rows.insert(header + 1, Row{gi, ri});
            endInsertRows();
        }
    }
    emit dataChanged(index(header), index(header), {ExpandedRole});
}

void RuleGroupModel::expandAll(bool on) {
    m_open.clear();
    if (on)
        for (const auto &g : m_groups) m_open.insert(g.key);
    rebuild();
}

// --- providers ---

RuleProviderModel::RuleProviderModel(QObject *parent) : QAbstractListModel(parent) {}

int RuleProviderModel::rowCount(const QModelIndex &parent) const { return parent.isValid() ? 0 : int(m_rows.size()); }

QString RuleProviderModel::updatedText(const QString &iso) {
    if (iso.isEmpty()) return QStringLiteral("未下载");
    const QDateTime t = QDateTime::fromString(iso, Qt::ISODate);
    if (!t.isValid()) return iso;
    return t.toLocalTime().toString(QStringLiteral("MM-dd HH:mm"));
}

QVariant RuleProviderModel::data(const QModelIndex &index, int role) const {
    if (!index.isValid() || index.row() >= m_rows.size()) return {};
    const QJsonObject &p = m_rows.at(index.row());
    switch (role) {
    case NameRole: return p.value("name").toString();
    case BehaviorRole: return p.value("behavior").toString();
    case FormatRole: return p.value("format").toString();
    case VehicleRole: return p.value("vehicleType").toString();
    case RuleCountRole: return p.value("ruleCount").toInt();
    case UpdatedRole: return updatedText(p.value("updatedAt").toString());
    case RefreshingRole: return m_refreshing.contains(p.value("name").toString());
    case BrandRole: return brand::forName(p.value("name").toString());
    default: return {};
    }
}

QHash<int, QByteArray> RuleProviderModel::roleNames() const {
    return {{NameRole, "name"},       {BehaviorRole, "behavior"}, {FormatRole, "format"},
            {VehicleRole, "vehicle"}, {RuleCountRole, "ruleCount"}, {UpdatedRole, "updated"},
            {RefreshingRole, "refreshing"}, {BrandRole, "brand"}};
}

void RuleProviderModel::replace(const QJsonArray &arr) {
    beginResetModel();
    m_rows.clear();
    for (const auto &v : arr) m_rows << v.toObject();
    endResetModel();
    emit countChanged();
}

void RuleProviderModel::update(const QJsonObject &p) {
    const QString name = p.value("name").toString();
    for (int i = 0; i < m_rows.size(); ++i)
        if (m_rows.at(i).value("name").toString() == name) {
            m_rows[i] = p;
            emit dataChanged(index(i), index(i));
        }
}

void RuleProviderModel::setRefreshing(const QString &name, bool on) {
    if (on) m_refreshing.insert(name);
    else m_refreshing.remove(name);
    for (int i = 0; i < m_rows.size(); ++i)
        if (m_rows.at(i).value("name").toString() == name) emit dataChanged(index(i), index(i), {RefreshingRole});
}

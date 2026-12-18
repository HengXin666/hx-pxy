#include "models/rule_model.h"

RuleModel::RuleModel(QObject *parent) : QAbstractListModel(parent) {}

int RuleModel::rowCount(const QModelIndex &parent) const { return parent.isValid() ? 0 : int(m_rows.size()); }

QString RuleModel::sourceLabel(const QString &s) {
    if (s == QLatin1String("profile")) return QStringLiteral("订阅");
    if (s == QLatin1String("client")) return QStringLiteral("客户端");
    if (s.startsWith(QLatin1String("enhancement:"))) return QStringLiteral("增强 · ") + s.mid(12);
    if (s.startsWith(QLatin1String("global:"))) return QStringLiteral("全局 · ") + s.mid(7);
    return s;
}

QVariant RuleModel::data(const QModelIndex &index, int role) const {
    if (!index.isValid() || index.row() >= m_rows.size()) return {};
    const auto &r = m_rows.at(index.row());
    switch (role) {
    case IndexRole: return index.row() + 1;
    case TypeRole: return r.type;
    case PayloadRole: return r.payload;
    case ProxyRole: return r.proxy;
    case SourceRole: return r.source;
    case SourceLabelRole: return sourceLabel(r.source);
    default: return {};
    }
}

QHash<int, QByteArray> RuleModel::roleNames() const {
    return {{IndexRole, "ruleIndex"}, {TypeRole, "type"},     {PayloadRole, "payload"},
            {ProxyRole, "proxy"},     {SourceRole, "source"}, {SourceLabelRole, "sourceLabel"}};
}

void RuleModel::replace(const QList<api::Rule> &rules) {
    beginResetModel();
    m_rows = rules;
    endResetModel();
    emit countChanged();
}

RuleFilter::RuleFilter(RuleModel *src, QObject *parent) : QSortFilterProxyModel(parent), m_src(src) {
    setSourceModel(src);
    connect(this, &QAbstractItemModel::modelReset, this, &RuleFilter::changed);
}

void RuleFilter::setText(const QString &t) {
    if (t == m_text) return;
    m_text = t;
#if QT_VERSION >= QT_VERSION_CHECK(6, 10, 0)
    beginFilterChange();
    endFilterChange(QSortFilterProxyModel::Direction::Rows);
#else
    invalidateRowsFilter();
#endif
    emit changed();
}

bool RuleFilter::filterAcceptsRow(int row, const QModelIndex &) const {
    if (m_text.isEmpty()) return true;
    const auto &r = m_src->at(row);
    const auto has = [this](const QString &s) { return s.contains(m_text, Qt::CaseInsensitive); };
    return has(r.type) || has(r.payload) || has(r.proxy) || has(r.source);
}

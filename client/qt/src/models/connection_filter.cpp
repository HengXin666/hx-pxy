#include "models/connection_filter.h"

#include "models/connection_model.h"

ConnectionFilter::ConnectionFilter(ConnectionModel *source, QObject *parent)
    : QSortFilterProxyModel(parent), m_src(source) {
    setSourceModel(source);
    setDynamicSortFilter(true);
    connect(this, &QAbstractItemModel::rowsInserted, this, &ConnectionFilter::countChanged);
    connect(this, &QAbstractItemModel::rowsRemoved, this, &ConnectionFilter::countChanged);
    connect(this, &QAbstractItemModel::modelReset, this, &ConnectionFilter::countChanged);
    connect(this, &QAbstractItemModel::layoutChanged, this, &ConnectionFilter::countChanged);
    resort();
}

void ConnectionFilter::setFilterText(const QString &t) {
    if (t == m_text) return;
    m_text = t;
    refilter();
}

void ConnectionFilter::setClassFilter(const QString &c) {
    if (c == m_class) return;
    m_class = c;
    refilter();
}

void ConnectionFilter::refilter() {
#if QT_VERSION >= QT_VERSION_CHECK(6, 10, 0)
    beginFilterChange();
    endFilterChange(QSortFilterProxyModel::Direction::Rows);
#else
    invalidateRowsFilter();
#endif
    emit filterTextChanged();
    emit countChanged();
}

void ConnectionFilter::setSortKey(const QString &k) {
    if (k == m_key) return;
    m_key = k;
    resort();
}

void ConnectionFilter::setDescending(bool d) {
    if (d == m_desc) return;
    m_desc = d;
    resort();
}

void ConnectionFilter::toggleSort(const QString &key) {
    if (key == m_key) {
        m_desc = !m_desc;
    } else {
        m_key = key;
        m_desc = !(key == "host" || key == "process" || key == "rule" || key == "chain");
    }
    resort();
}

QString ConnectionFilter::idAt(int row) const {
    const QModelIndex src = mapToSource(index(row, 0));
    return src.isValid() ? m_src->at(src.row()).id : QString();
}

void ConnectionFilter::resort() {
    // lessThan reads m_key; re-sorting with the same column needs invalidate() to pick up a key change.
    invalidate();
    sort(0, m_desc ? Qt::DescendingOrder : Qt::AscendingOrder);
    emit sortChanged();
}

bool ConnectionFilter::filterAcceptsRow(int sourceRow, const QModelIndex &) const {
    const auto &c = m_src->at(sourceRow);
    if (!m_class.isEmpty() && ConnectionModel::chainClass(c.chains) != m_class) return false;
    if (m_text.isEmpty()) return true;
    const auto has = [this](const QString &s) { return s.contains(m_text, Qt::CaseInsensitive); };
    if (has(c.host) || has(c.process) || has(c.destination) || has(c.rulePayload) || has(c.rule) || has(c.inbound) || has(c.source)) return true;
    for (const auto &ch : c.chains)
        if (has(ch)) return true;
    return false;
}

bool ConnectionFilter::lessThan(const QModelIndex &ia, const QModelIndex &ib) const {
    const auto &a = m_src->at(ia.row());
    const auto &b = m_src->at(ib.row());
    if (m_key == QLatin1String("upSpeed")) return a.upSpeed < b.upSpeed;
    if (m_key == QLatin1String("downSpeed")) return a.downSpeed < b.downSpeed;
    if (m_key == QLatin1String("upload")) return a.upload < b.upload;
    if (m_key == QLatin1String("download")) return a.download < b.download;
    if (m_key == QLatin1String("host")) return QString::compare(a.host, b.host, Qt::CaseInsensitive) < 0;
    if (m_key == QLatin1String("process")) return QString::compare(a.process, b.process, Qt::CaseInsensitive) < 0;
    if (m_key == QLatin1String("rule")) return a.rule < b.rule || (a.rule == b.rule && a.rulePayload < b.rulePayload);
    if (m_key == QLatin1String("chain")) return a.chains < b.chains;
    if (a.start != b.start) return a.start < b.start;
    return a.id < b.id;
}

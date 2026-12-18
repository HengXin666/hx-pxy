#include "models/log_model.h"

LogModel::LogModel(int capacity, QObject *parent) : QAbstractListModel(parent), m_cap(capacity) {
    m_batch.setSingleShot(true);
    m_batch.setInterval(120);
    connect(&m_batch, &QTimer::timeout, this, &LogModel::flush);
}

int LogModel::rowCount(const QModelIndex &parent) const { return parent.isValid() ? 0 : int(m_rows.size()); }

int LogModel::levelRank(const QString &level) {
    if (level == QLatin1String("debug")) return 0;
    if (level == QLatin1String("warning") || level == QLatin1String("warn")) return 2;
    if (level == QLatin1String("error") || level == QLatin1String("fatal")) return 3;
    return 1;
}

QVariant LogModel::data(const QModelIndex &index, int role) const {
    if (!index.isValid() || size_t(index.row()) >= m_rows.size()) return {};
    const auto &e = m_rows[size_t(index.row())];
    switch (role) {
    case TimeTextRole: return e.time.toLocalTime().toString(QStringLiteral("HH:mm:ss.zzz"));
    case LevelRole: return e.level;
    case LevelRankRole: return levelRank(e.level);
    case SourceRole: return e.source;
    case MessageRole: return e.message;
    default: return {};
    }
}

QHash<int, QByteArray> LogModel::roleNames() const {
    return {{TimeTextRole, "timeText"}, {LevelRole, "level"}, {LevelRankRole, "levelRank"},
            {SourceRole, "source"},     {MessageRole, "message"}};
}

void LogModel::push(const api::LogEntry &e) {
    m_pending.push_back(e);
    if (m_pending.size() > size_t(m_cap)) m_pending.pop_front();
    if (m_paused) {
        emit heldChanged();
        return;
    }
    if (!m_batch.isActive()) m_batch.start();
}

void LogModel::flush() {
    if (m_paused || m_pending.empty()) return;
    const int incoming = int(m_pending.size());
    // Make room first: drop the oldest rows in one removal.
    const int overflow = int(m_rows.size()) + incoming - m_cap;
    if (overflow > 0) {
        const int drop = qMin(overflow, int(m_rows.size()));
        if (drop > 0) {
            beginRemoveRows({}, 0, drop - 1);
            m_rows.erase(m_rows.begin(), m_rows.begin() + drop);
            endRemoveRows();
        }
    }
    const int first = int(m_rows.size());
    beginInsertRows({}, first, first + incoming - 1);
    for (auto &e : m_pending) m_rows.push_back(std::move(e));
    m_pending.clear();
    endInsertRows();
    emit countChanged();
    emit heldChanged();
}

void LogModel::clear() {
    beginResetModel();
    m_rows.clear();
    m_pending.clear();
    endResetModel();
    emit countChanged();
    emit heldChanged();
}

void LogModel::setPaused(bool p) {
    if (p == m_paused) return;
    m_paused = p;
    emit pausedChanged();
    if (!p) flush();
}

LogFilter::LogFilter(LogModel *src, QObject *parent) : QSortFilterProxyModel(parent) {
    setSourceModel(src);
    connect(this, &QAbstractItemModel::rowsInserted, this, &LogFilter::countChanged);
    connect(this, &QAbstractItemModel::rowsRemoved, this, &LogFilter::countChanged);
    connect(this, &QAbstractItemModel::modelReset, this, &LogFilter::countChanged);
    connect(this, &QAbstractItemModel::layoutChanged, this, &LogFilter::countChanged);
}

void LogFilter::refilter() {
#if QT_VERSION >= QT_VERSION_CHECK(6, 10, 0)
    beginFilterChange();
    endFilterChange(QSortFilterProxyModel::Direction::Rows);
#else
    invalidateRowsFilter();
#endif
    emit changed();
    emit countChanged();
}

void LogFilter::setMinLevel(int l) {
    if (l == m_min) return;
    m_min = l;
    refilter();
}

void LogFilter::setText(const QString &t) {
    if (t == m_text) return;
    m_text = t;
    refilter();
}

bool LogFilter::filterAcceptsRow(int row, const QModelIndex &parent) const {
    const QModelIndex i = sourceModel()->index(row, 0, parent);
    if (i.data(LogModel::LevelRankRole).toInt() < m_min) return false;
    return m_text.isEmpty() || i.data(LogModel::MessageRole).toString().contains(m_text, Qt::CaseInsensitive);
}

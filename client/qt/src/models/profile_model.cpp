#include "models/profile_model.h"

#include "core/format.h"

ProfileModel::ProfileModel(QObject *parent) : QAbstractListModel(parent) {}

int ProfileModel::rowCount(const QModelIndex &parent) const { return parent.isValid() ? 0 : int(m_items.size()); }

QString ProfileModel::relative(const QDateTime &t, const QDateTime &now) {
    if (!t.isValid()) return QStringLiteral("从未");
    const qint64 s = t.secsTo(now);
    if (s < 60) return QStringLiteral("刚刚");
    if (s < 3600) return QStringLiteral("%1 分钟前").arg(s / 60);
    if (s < 86400) return QStringLiteral("%1 小时前").arg(s / 3600);
    return QStringLiteral("%1 天前").arg(s / 86400);
}

QVariant ProfileModel::data(const QModelIndex &index, int role) const {
    if (!index.isValid() || index.row() >= m_items.size()) return {};
    const auto &p = m_items.at(index.row());
    const auto &u = p.usage;
    switch (role) {
    case IdRole: return p.id;
    case NameRole: return p.name;
    case TypeRole: return p.type;
    case UrlRole: return p.type == QLatin1String("local") ? QStringLiteral("本地配置") : p.urlMasked;
    case UpdatedTextRole: return relative(p.updatedAt, QDateTime::currentDateTimeUtc());
    case IntervalTextRole:
        if (p.type != QLatin1String("remote") || p.autoUpdateMinutes <= 0) return QString();
        if (p.autoUpdateMinutes % 60 == 0) return QStringLiteral("每 %1 小时更新").arg(p.autoUpdateMinutes / 60);
        return QStringLiteral("每 %1 分钟更新").arg(p.autoUpdateMinutes);
    case HasUsageRole: return u.present && u.total > 0;
    case UsageFractionRole: return u.total > 0 ? qBound(0.0, double(u.upload + u.download) / double(u.total), 1.0) : 0.0;
    case UsageTextRole:
        return u.present ? QStringLiteral("%1 / %2").arg(fmt::bytes(u.upload + u.download), fmt::bytes(u.total)) : QString();
    case ExpireTextRole:
        return u.expire.isValid() ? QStringLiteral("到期 ") + u.expire.toLocalTime().toString(QStringLiteral("yyyy-MM-dd"))
                                  : QString();
    case LastErrorRole: return p.lastError;
    case ActiveRole: return p.id == m_active;
    default: return {};
    }
}

QHash<int, QByteArray> ProfileModel::roleNames() const {
    return {{IdRole, "profileId"},          {NameRole, "name"},
            {TypeRole, "type"},             {UrlRole, "url"},
            {UpdatedTextRole, "updatedText"}, {IntervalTextRole, "intervalText"},
            {HasUsageRole, "hasUsage"},     {UsageFractionRole, "usageFraction"},
            {UsageTextRole, "usageText"},   {ExpireTextRole, "expireText"},
            {LastErrorRole, "lastError"},   {ActiveRole, "active"}};
}

void ProfileModel::replace(const api::ProfileList &list) {
    beginResetModel();
    m_items = list.items;
    const bool activeMoved = m_active != list.active;
    m_active = list.active;
    endResetModel();
    emit countChanged();
    if (activeMoved) emit activeChanged();
}

void ProfileModel::setActive(const QString &id) {
    if (id == m_active) return;
    m_active = id;
    if (!m_items.isEmpty()) emit dataChanged(index(0), index(int(m_items.size()) - 1), {ActiveRole});
    emit activeChanged();
}

QString ProfileModel::nameOf(const QString &id) const {
    for (const auto &p : m_items)
        if (p.id == id) return p.name;
    return id;
}

QString ProfileModel::activeName() const { return nameOf(m_active); }

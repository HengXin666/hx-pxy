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
    case ExpireDaysRole:
        return u.expire.isValid() ? int(QDateTime::currentDateTimeUtc().secsTo(u.expire) / 86400) : kNoExpiry;
    case UpdatingRole: return m_updating.contains(p.id);
    default: return {};
    }
}

QHash<int, QByteArray> ProfileModel::roleNames() const {
    return {{IdRole, "profileId"},          {NameRole, "name"},
            {TypeRole, "type"},             {UrlRole, "url"},
            {UpdatedTextRole, "updatedText"}, {IntervalTextRole, "intervalText"},
            {HasUsageRole, "hasUsage"},     {UsageFractionRole, "usageFraction"},
            {UsageTextRole, "usageText"},   {ExpireTextRole, "expireText"},
            {LastErrorRole, "lastError"},   {ActiveRole, "active"},
            {ExpireDaysRole, "expireDays"}, {UpdatingRole, "updating"}};
}

/*
 * 订阅卡片原地更新, 只为变了的行发 dataChanged, 卡片动画与滚动位置不丢
 * .agents/notes/implemented/feature/2026-12-19-client-shell-motion.md
 */
void ProfileModel::replace(const api::ProfileList &list) {
    bool sameIds = list.items.size() == m_items.size();
    for (int i = 0; sameIds && i < m_items.size(); ++i) sameIds = m_items.at(i).id == list.items.at(i).id;
    if (sameIds) {
        const bool activeMoved = list.active != m_active;
        m_active = list.active;
        for (int i = 0; i < m_items.size(); ++i) {
            const bool changed = !(m_items.at(i) == list.items.at(i));
            if (changed) m_items[i] = list.items.at(i);
            if (changed || activeMoved) emit dataChanged(index(i), index(i));
        }
        emit activeChanged();  // a rename changes activeName with the same id
        return;
    }
    beginResetModel();
    m_items = list.items;
    m_active = list.active;
    endResetModel();
    emit countChanged();
    emit activeChanged();  // activeName depends on the items too, not just the id
}

int ProfileModel::rowOf(const QString &id) const {
    for (int i = 0; i < m_items.size(); ++i)
        if (m_items.at(i).id == id) return i;
    return -1;
}

void ProfileModel::setUpdating(const QString &id, bool on) {
    if (on == m_updating.contains(id)) return;
    if (on) m_updating.insert(id);
    else m_updating.remove(id);
    const int r = rowOf(id);
    if (r >= 0) emit dataChanged(index(r), index(r), {UpdatingRole});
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

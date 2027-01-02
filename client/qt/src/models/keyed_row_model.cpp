#include "models/keyed_row_model.h"

/**
 * 出口页与住宅 tab 的列表共用按 id 原地更新的行模型
 * .agents/notes/implemented/feature/2026-12-20-client-exit-page.md
 */
KeyedRowModel::KeyedRowModel(QList<QByteArray> roles, QObject *parent)
    : QAbstractListModel(parent), m_roles(std::move(roles)) {
    if (!m_roles.contains("id")) m_roles.prepend("id");
}

int KeyedRowModel::rowCount(const QModelIndex &parent) const { return parent.isValid() ? 0 : int(m_rows.size()); }

QVariant KeyedRowModel::data(const QModelIndex &index, int role) const {
    const int key = role - Qt::UserRole - 1;
    if (!index.isValid() || index.row() >= m_rows.size() || key < 0 || key > m_roles.size()) return {};
    const QByteArray name = key < m_roles.size() ? m_roles.at(key) : QByteArrayLiteral("id");  // rowId
    return m_rows.at(index.row()).value(QString::fromLatin1(name));
}

QHash<int, QByteArray> KeyedRowModel::roleNames() const {
    QHash<int, QByteArray> out;
    for (int i = 0; i < m_roles.size(); ++i) out.insert(Qt::UserRole + 1 + i, m_roles.at(i));
    // "id" collides with QML's id keyword inside delegates; expose it as rowId as well
    out.insert(Qt::UserRole + 1 + int(m_roles.size()), "rowId");
    return out;
}

void KeyedRowModel::replace(QList<QVariantMap> rows) {
    bool sameIds = rows.size() == m_rows.size();
    for (qsizetype i = 0; sameIds && i < rows.size(); ++i) sameIds = rows[i].value("id") == m_rows[i].value("id");
    if (!sameIds) {
        beginResetModel();
        m_rows = std::move(rows);
        endResetModel();
        emit countChanged();
        return;
    }
    for (qsizetype i = 0; i < rows.size(); ++i) {
        // keep fields set by patch() (members loaded on demand) unless the new row carries them
        QVariantMap next = m_rows[i];
        for (auto it = rows[i].cbegin(); it != rows[i].cend(); ++it) next.insert(it.key(), it.value());
        if (next == m_rows[i]) continue;
        m_rows[i] = std::move(next);
        emit dataChanged(index(int(i)), index(int(i)));
    }
}

void KeyedRowModel::append(QList<QVariantMap> rows) {
    if (rows.isEmpty()) return;
    const int first = int(m_rows.size());
    beginInsertRows({}, first, first + int(rows.size()) - 1);
    m_rows += std::move(rows);
    endInsertRows();
    emit countChanged();
}

bool KeyedRowModel::patch(const QString &id, const QVariantMap &fields) {
    const int row = rowOf(id);
    if (row < 0) return false;
    QVariantMap next = m_rows[row];
    for (auto it = fields.cbegin(); it != fields.cend(); ++it) next.insert(it.key(), it.value());
    if (next == m_rows[row]) return true;
    m_rows[row] = std::move(next);
    emit dataChanged(index(row), index(row));
    return true;
}

int KeyedRowModel::rowOf(const QString &id) const {
    for (qsizetype i = 0; i < m_rows.size(); ++i)
        if (m_rows[i].value(QStringLiteral("id")).toString() == id) return int(i);
    return -1;
}

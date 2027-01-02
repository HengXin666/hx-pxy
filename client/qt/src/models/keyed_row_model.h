// A list model over rows keyed by "id", each row a QVariantMap whose keys are the role names. replace() keeps
// rows in place when the id order is unchanged (one dataChanged per changed row), so a refetch does not reset
// the view; patch() changes one row.
#pragma once

#include <QAbstractListModel>
#include <QList>
#include <QVariantMap>

class KeyedRowModel : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int count READ rowCount NOTIFY countChanged)
public:
    KeyedRowModel(QList<QByteArray> roles, QObject *parent = nullptr);

    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    void replace(QList<QVariantMap> rows);
    // Adds rows at the end (the next page of a paged list) without resetting the view.
    void append(QList<QVariantMap> rows);
    // Merges `fields` into the row with this id; false when there is none.
    bool patch(const QString &id, const QVariantMap &fields);
    int rowOf(const QString &id) const;
    Q_INVOKABLE QString idAt(int row) const { return row >= 0 && row < m_rows.size() ? m_rows[row].value("id").toString() : QString(); }
    const QVariantMap &at(int row) const { return m_rows.at(row); }
    const QList<QVariantMap> &rows() const { return m_rows; }

signals:
    void countChanged();

private:
    QList<QByteArray> m_roles;
    QList<QVariantMap> m_rows;
};

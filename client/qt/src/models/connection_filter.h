// Sorting and text filter over ConnectionModel, done in C++ on typed rows (no QVariant per comparison).
#pragma once

#include <QSortFilterProxyModel>

class ConnectionModel;

class ConnectionFilter : public QSortFilterProxyModel {
    Q_OBJECT
    Q_PROPERTY(QString filterText READ filterText WRITE setFilterText NOTIFY filterTextChanged)
    Q_PROPERTY(QString sortKey READ sortKey WRITE setSortKey NOTIFY sortChanged)
    Q_PROPERTY(bool descending READ descending WRITE setDescending NOTIFY sortChanged)
    Q_PROPERTY(int count READ count NOTIFY countChanged)
    // "" (all) | direct | proxy | reject: only connections whose final hop is of that class
    Q_PROPERTY(QString classFilter READ classFilter WRITE setClassFilter NOTIFY filterTextChanged)
public:
    explicit ConnectionFilter(ConnectionModel *source, QObject *parent = nullptr);

    QString filterText() const { return m_text; }
    void setFilterText(const QString &t);
    QString classFilter() const { return m_class; }
    void setClassFilter(const QString &c);
    // host | process | rule | chain | upSpeed | downSpeed | upload | download | start
    QString sortKey() const { return m_key; }
    void setSortKey(const QString &k);
    bool descending() const { return m_desc; }
    void setDescending(bool d);
    int count() const { return rowCount(); }

    // Click on a column header: same key flips the order, a new key starts descending for numbers.
    Q_INVOKABLE void toggleSort(const QString &key);
    Q_INVOKABLE QString idAt(int row) const;

signals:
    void filterTextChanged();
    void sortChanged();
    void countChanged();

protected:
    bool filterAcceptsRow(int sourceRow, const QModelIndex &sourceParent) const override;
    bool lessThan(const QModelIndex &a, const QModelIndex &b) const override;

private:
    void resort();
    void refilter();

    ConnectionModel *m_src;
    QString m_text;
    QString m_class;
    QString m_key = QStringLiteral("start");
    bool m_desc = true;
};

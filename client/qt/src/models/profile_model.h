// Profiles (GET /profiles) for the 配置 page: usage bar, expiry, last refresh, active marker.
#pragma once

#include <QAbstractListModel>

#include "api/types.h"

class ProfileModel : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int count READ rowCount NOTIFY countChanged)
    Q_PROPERTY(QString active READ active NOTIFY activeChanged)
    Q_PROPERTY(QString activeName READ activeName NOTIFY activeChanged)
public:
    enum Role {
        IdRole = Qt::UserRole + 1,
        NameRole,
        TypeRole,
        UrlRole,
        UpdatedTextRole,
        IntervalTextRole,
        HasUsageRole,
        UsageFractionRole,
        UsageTextRole,
        ExpireTextRole,
        LastErrorRole,
        ActiveRole,
    };

    explicit ProfileModel(QObject *parent = nullptr);
    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    void replace(const api::ProfileList &list);
    void setActive(const QString &id);  // from the state event, ahead of the next GET /profiles
    QString active() const { return m_active; }
    QString activeName() const;
    QString nameOf(const QString &id) const;
    const QList<api::Profile> &items() const { return m_items; }

    static QString relative(const QDateTime &t, const QDateTime &now);

signals:
    void countChanged();
    void activeChanged();

private:
    QList<api::Profile> m_items;
    QString m_active;
};

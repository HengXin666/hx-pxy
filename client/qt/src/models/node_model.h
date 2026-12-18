// The members of one proxy group, as the 代理 page's node grid shows them. Updated in place when the member
// list is unchanged (selection and delay updates), reset only when members change.
#pragma once

#include <QAbstractListModel>

#include "api/types.h"

class NodeModel : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int count READ rowCount NOTIFY countChanged)
public:
    enum Role { NameRole = Qt::UserRole + 1, TypeRole, UdpRole, DelayRole, AliveRole, DelayTextRole, SelectedRole };

    explicit NodeModel(QObject *parent = nullptr);

    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    void setNodes(const QList<api::ProxyNode> &nodes, const QString &now);
    void setFilter(const QString &text);
    // Updates delays for any member named in `delays`; returns true when something changed.
    bool applyDelays(const QHash<QString, int> &delays);

    const QList<api::ProxyNode> &all() const { return m_all; }

    static QString delayText(int delay, bool tested);

signals:
    void countChanged();

private:
    void rebuildVisible();
    bool accepts(const api::ProxyNode &n) const;

    QList<api::ProxyNode> m_all;
    QList<int> m_visible;  // indexes into m_all
    QString m_now;
    QString m_filter;
};

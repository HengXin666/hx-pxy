// Proxy groups for the 代理 page; each row owns a NodeModel with its members. A `groups` event replaces the
// content; when the group list is unchanged the rows and their node models update in place (no flicker).
#pragma once

#include <QAbstractListModel>
#include <QSet>

#include "api/types.h"

class NodeModel;

class GroupModel : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int count READ rowCount NOTIFY countChanged)
    Q_PROPERTY(QString filter READ filter WRITE setFilter NOTIFY filterChanged)
    Q_PROPERTY(bool showGlobal READ showGlobal WRITE setShowGlobal NOTIFY showGlobalChanged)
public:
    enum Role {
        NameRole = Qt::UserRole + 1,
        TypeRole,
        NowRole,
        NowDelayTextRole,
        NowDelayRole,
        IconRole,
        NodesRole,
        NodeCountRole,
        SelectableRole,
        TestingRole,
        ExpandedRole,
    };

    explicit GroupModel(QObject *parent = nullptr);

    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    void replace(const QList<api::Group> &groups);
    void applyDelays(const QHash<QString, int> &delays);
    void setTesting(const QString &group, bool on);

    Q_INVOKABLE void setExpanded(const QString &group, bool on);
    Q_INVOKABLE void expandAll(bool on);

    QString filter() const { return m_filter; }
    void setFilter(const QString &f);
    bool showGlobal() const { return m_showGlobal; }
    void setShowGlobal(bool on);

    // Every group from the last event, hidden ones included (the tray builds its menus from this).
    const QList<api::Group> &all() const { return m_all; }

signals:
    void countChanged();
    void filterChanged();
    void showGlobalChanged();

private:
    struct Row {
        api::Group group;
        NodeModel *nodes = nullptr;
    };
    QList<api::Group> visibleOf(const QList<api::Group> &groups) const;
    void rebuild(const QList<api::Group> &visible);
    int rowOf(const QString &name) const;
    static int delayOf(const api::Group &g);

    QList<api::Group> m_all;
    QList<Row> m_rows;
    QSet<QString> m_testing;
    QSet<QString> m_collapsed;  // remembered by name across resets; groups start expanded
    QString m_filter;
    bool m_showGlobal = false;
};

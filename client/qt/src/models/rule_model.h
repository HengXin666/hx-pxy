// The compiled rule table (GET /rules) with a C++ text filter for the 规则 page.
#pragma once

#include <QAbstractListModel>
#include <QSortFilterProxyModel>

#include "api/types.h"

class RuleModel : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int count READ rowCount NOTIFY countChanged)
public:
    enum Role { IndexRole = Qt::UserRole + 1, TypeRole, PayloadRole, ProxyRole, SourceRole, SourceLabelRole };

    explicit RuleModel(QObject *parent = nullptr);
    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    void replace(const QList<api::Rule> &rules);
    const api::Rule &at(int row) const { return m_rows.at(row); }

    // "profile" -> 订阅, "enhancement:rules" -> 增强 · rules, "global:merge" -> 全局 · merge, "client" -> 客户端
    static QString sourceLabel(const QString &source);

signals:
    void countChanged();

private:
    QList<api::Rule> m_rows;
};

class RuleFilter : public QSortFilterProxyModel {
    Q_OBJECT
    Q_PROPERTY(QString text READ text WRITE setText NOTIFY changed)
    Q_PROPERTY(int count READ rowCount NOTIFY changed)
public:
    explicit RuleFilter(RuleModel *src, QObject *parent = nullptr);
    QString text() const { return m_text; }
    void setText(const QString &t);

signals:
    void changed();

protected:
    bool filterAcceptsRow(int row, const QModelIndex &parent) const override;

private:
    RuleModel *m_src;
    QString m_text;
};

// The 规则 page's folded rule table (GET /rules/groups, docs/CLIENT_API.md §3.4) flattened into one list: a
// header row per group, followed by its rules when expanded. Grouping and search run in hx-pxyd; this model only
// remembers which groups are open (by key, across refetches) and builds rows. Rule providers sit beside it.
#pragma once

#include <QAbstractListModel>
#include <QJsonArray>
#include <QJsonObject>
#include <QSet>

struct RuleItem {
    int index = 0;
    QString type, payload, proxy, source, setBehavior;
    int setCount = 0;
};

struct RuleGroup {
    QString key, label, source, proxy;
    int first = 0, last = 0, count = 0, total = 0, ruleSets = 0, coverage = 0;
    QList<RuleItem> rules;
};

class RuleGroupModel : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int groupCount READ groupCount NOTIFY summaryChanged)
    Q_PROPERTY(int total READ total NOTIFY summaryChanged)      // every rule in the table
    Q_PROPERTY(int matched READ matched NOTIFY summaryChanged)  // rules the query hits
    Q_PROPERTY(QString by READ by WRITE setBy NOTIFY queryChanged)     // segment | source | proxy | type
    Q_PROPERTY(QString query READ query WRITE setQuery NOTIFY queryChanged)
    Q_PROPERTY(bool loading READ loading NOTIFY summaryChanged)
public:
    enum Role {
        KindRole = Qt::UserRole + 1,  // "group" | "rule"
        KeyRole,                      // group key (rule rows: their group's)
        LabelRole,
        SourceRole,
        SourceLabelRole,
        ProxyRole,
        CountRole,
        TotalRole,
        RuleSetsRole,
        CoverageRole,
        RangeRole,  // "#2 – #311"
        ExpandedRole,
        IndexRole,
        TypeRole,
        PayloadRole,
        SetTextRole,  // "Domain · 5000 条" for RULE-SET rows
        BrandRole,       // mark the payload names (rules) or the group's policy (headers), or ""
        ProxyBrandRole,  // mark of the policy (proxy group) name, or ""
    };

    explicit RuleGroupModel(QObject *parent = nullptr);

    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    // Applies one /rules/groups answer; groups already open stay open. A query opens every group it hits.
    void replace(const QJsonObject &doc);
    void setLoading(bool on);

    int groupCount() const { return int(m_groups.size()); }
    int total() const { return m_total; }
    int matched() const { return m_matched; }
    bool loading() const { return m_loading; }
    QString by() const { return m_by; }
    void setBy(const QString &by);
    QString query() const { return m_query; }
    void setQuery(const QString &q);

    Q_INVOKABLE void toggle(const QString &key);
    Q_INVOKABLE void expandAll(bool on);

    const QList<RuleGroup> &groups() const { return m_groups; }

signals:
    void summaryChanged();
    void queryChanged();  // the owner refetches (debounced)

private:
    struct Row {
        int group;
        int rule;  // -1 for the header
    };
    void rebuild();

    QList<RuleGroup> m_groups;
    QList<Row> m_rows;
    QSet<QString> m_open;
    QString m_by = QStringLiteral("segment");
    QString m_query;
    int m_total = 0, m_matched = 0;
    bool m_loading = false;
};

// GET /rule-providers with a per-row refreshing flag.
class RuleProviderModel : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int count READ rowCount NOTIFY countChanged)
public:
    enum Role { NameRole = Qt::UserRole + 1, BehaviorRole, FormatRole, VehicleRole, RuleCountRole, UpdatedRole, RefreshingRole,
                BrandRole };

    explicit RuleProviderModel(QObject *parent = nullptr);
    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    void replace(const QJsonArray &arr);
    // one provider's new state (POST …/refresh answer)
    void update(const QJsonObject &p);
    void setRefreshing(const QString &name, bool on);

    // "2026-12-19T06:00:00Z" -> local "12-19 14:00"; empty -> "未下载"; unparsable as given
    static QString updatedText(const QString &iso);

signals:
    void countChanged();

private:
    QList<QJsonObject> m_rows;
    QSet<QString> m_refreshing;
};

// 规则拓扑 rows: one GET /topology page (docs/CLIENT_API.md §3.4.3) per fetch, appended as the list scrolls.
// Rows are keyed by the rule's index (stable across a retarget), so a live refetch of the same rules only
// repaints the rows whose target or hits changed and the view keeps its place.
#pragma once

#include <QAbstractListModel>
#include <QHash>
#include <QJsonObject>
#include <QList>
#include <QSet>

struct TopologyRule {
    int index = 0;
    QString text, type, payload, target, targetKind, source;
    bool fallback = false, edited = false;
    int hits = 0;
    qint64 rate = 0;
    static TopologyRule fromJson(const QJsonObject &o);
    bool operator==(const TopologyRule &) const = default;
};

struct TopologyGroupInfo {
    QString name, type, now;
    int size = 0, rules = 0;
    bool user = false;
    static TopologyGroupInfo fromJson(const QJsonObject &o);
    bool operator==(const TopologyGroupInfo &) const = default;
};

class TopologyRuleRows : public QAbstractListModel {
    Q_OBJECT
    Q_PROPERTY(int count READ rowCount NOTIFY countChanged)
public:
    enum Role {
        RuleIndexRole = Qt::UserRole + 1,
        TextRole,
        RuleTypeRole,
        PayloadRole,
        TargetRole,
        TargetKindRole,  // group | node | direct | reject | sub-rule | other | missing
        SourceRole,
        SourceLabelRole,
        FallbackRole,
        EditedRole,
        HitsRole,
        RateRole,
        BusyRole,         // a retarget of this rule is on its way
        BrandRole,        // product mark the payload names, or ""
        TargetBrandRole,  // product mark of the target, or ""
        GroupTypeRole,    // the target group's type (select, url-test, ...), "" for non-groups
        GroupNowRole,
        GroupSizeRole,
        GroupUserRole,
    };

    explicit TopologyRuleRows(QObject *parent = nullptr);

    int rowCount(const QModelIndex &parent = {}) const override;
    QVariant data(const QModelIndex &index, int role) const override;
    QHash<int, QByteArray> roleNames() const override;

    // A new list (filters changed): reset.
    void replace(const QList<TopologyRule> &rules);
    void append(const QList<TopologyRule> &rules);
    // A live refetch of the first rows: updates in place when the same rules come back in the same order and
    // returns true; false (nothing changed) when the rule list itself moved, so the owner reloads.
    bool refreshPrefix(const QList<TopologyRule> &rules);
    // Merges group facts (current pick, size); rows pointing at a changed group repaint.
    void mergeGroups(const QHash<QString, TopologyGroupInfo> &groups);
    void setBusy(int ruleIndex, bool busy);
    // The answer of a retarget: the rule's new text and target, before the next refetch confirms it.
    void setTarget(int ruleIndex, const QString &text, const QString &target, const QString &kind, bool edited);

    int rowOfIndex(int ruleIndex) const;
    const TopologyRule &at(int row) const { return m_rules.at(row); }
    const QList<TopologyRule> &rules() const { return m_rules; }
    TopologyGroupInfo group(const QString &name) const { return m_groups.value(name); }

signals:
    void countChanged();

private:
    QList<TopologyRule> m_rules;
    QHash<QString, TopologyGroupInfo> m_groups;
    QSet<int> m_busy;
};

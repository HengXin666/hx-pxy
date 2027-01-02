// 失效节点清理 (docs/CLIENT_API.md §3.3.2, docs/SUBSCRIPTIONS.md, #254 / #260): the server's dead-node cleanup on the
// 节点池 page. POST /nodes/cleanup-plan makes a plan (10 minutes, confirmable once) listing each dead node with its
// action, reason and origin; the person ticks entries (every `remove` entry starts ticked) and, only where
// source_deletable, also ticks 源头删除; POST /nodes/cleanup/{planId}/confirm deletes the ticked ones as tombstones and
// answers per entry (local / source). GET /nodes/tombstones lists what was deleted, POST .../restore undoes one.
// Follows the main client's server target like the other server pages. Parsing and selection are static / plain and
// unit-tested (tests/test_smart_pick.cpp).
#pragma once

#include <QDateTime>
#include <QHash>
#include <QJsonObject>
#include <QList>
#include <QObject>
#include <QSet>
#include <QStringList>
#include <QVariantList>

namespace api {
class ApiClient;
}

class NodeCleanup : public QObject {
    Q_OBJECT
    Q_PROPERTY(QString busy READ busy NOTIFY stateChanged)  // "" | plan | confirm | tombstones | restore
    Q_PROPERTY(QString error READ error NOTIFY stateChanged)
    Q_PROPERTY(bool hasPlan READ hasPlan NOTIFY changed)
    Q_PROPERTY(bool confirmed READ confirmed NOTIFY changed)  // the plan was used; its rows show results
    Q_PROPERTY(QString planText READ planText NOTIFY changed)  // "扫描 312 个 · 可清理 5 个 · 有效至 21:40"
    // [{id, name, protocol, reasonText, action, actionText, removable, originText, sourceKindText, sourceDetail,
    //   sourceDeletable, detail, checked, sourceDelete, hasResult, localText, localTone, sourceText, sourceTone, error}]
    Q_PROPERTY(QVariantList entries READ entries NOTIFY changed)
    Q_PROPERTY(int removableCount READ removableCount NOTIFY changed)
    Q_PROPERTY(int checkedCount READ checkedCount NOTIFY changed)
    Q_PROPERTY(int sourceDeleteCount READ sourceDeleteCount NOTIFY changed)
    Q_PROPERTY(QStringList checkedNames READ checkedNames NOTIFY changed)  // for the confirm text
    Q_PROPERTY(QStringList sourceDeleteNames READ sourceDeleteNames NOTIFY changed)
    Q_PROPERTY(QString resultText READ resultText NOTIFY changed)  // after confirm: "删除 3 个 · 跳过 1 个 · 源头删除 1 个"
    // [{id, name, protocol, originText, reasonText, sourceText, deletedText}], newest first
    Q_PROPERTY(QVariantList tombstones READ tombstones NOTIFY tombstonesChanged)
public:
    struct Entry {
        QString id, name, protocol, reason, action, origin, sourceKind, sourceDetail, detail;
        bool sourceDeletable = false;
        bool removable() const { return action == QLatin1String("remove"); }
    };
    struct Result {
        QString local, source, error;
    };

    explicit NodeCleanup(api::ApiClient *main, QObject *parent = nullptr);

    QString busy() const { return m_busy; }
    QString error() const { return m_error; }
    bool hasPlan() const { return !m_planId.isEmpty(); }
    bool confirmed() const { return m_confirmed; }
    QString planText() const { return m_planText; }
    QVariantList entries() const;
    int removableCount() const;
    int checkedCount() const { return int(checkedIds().size()); }
    int sourceDeleteCount() const { return int(sourceDeleteIds().size()); }
    QStringList checkedNames() const;
    QStringList sourceDeleteNames() const;
    QString resultText() const { return m_resultText; }
    QVariantList tombstones() const { return m_tombstones; }

    Q_INVOKABLE void makePlan();
    Q_INVOKABLE void setChecked(const QString &id, bool on);
    Q_INVOKABLE void setSourceDelete(const QString &id, bool on);
    Q_INVOKABLE void checkAll(bool on);
    Q_INVOKABLE void confirm();
    Q_INVOKABLE void loadTombstones();
    Q_INVOKABLE void restore(const QString &nodeId);
    // drops the shown plan (the page's 收起)
    Q_INVOKABLE void clearPlan();

    static QList<Entry> parsePlan(const QJsonObject &plan, const QDateTime &now);
    static QVariantList tombstoneRows(const QJsonObject &body);
    static QString reasonText(const QString &reason);
    static QString actionText(const QString &action);
    static QString originText(const QString &origin);
    static QString sourceKindText(const QString &kind);
    static QString localText(const QString &local);
    static QString sourceResultText(const QString &source);
    // the confirm body: node_ids = ticked, source_delete = ticked ∩ 源头删除 ∩ source_deletable
    QJsonObject confirmBody() const;
    // Shows a plan with the default ticks (every `remove` entry, no source deletes); public for tests.
    void applyPlan(const QJsonObject &plan, const QDateTime &now = QDateTime::currentDateTimeUtc());
    void applyResult(const QJsonObject &result);
    QStringList checkedIds() const;
    QStringList sourceDeleteIds() const;

signals:
    void changed();
    void stateChanged();
    void tombstonesChanged();
    // a write finished: what it did, for a toast
    void done(const QString &message, bool error);

private:
    void sync();
    void setBusy(const QString &b);
    void setError(const QString &e);

    api::ApiClient *m_main;
    api::ApiClient *m_api;
    QString m_planId, m_planText, m_resultText, m_busy, m_error;
    bool m_confirmed = false;
    QList<Entry> m_entries;
    QSet<QString> m_checked, m_sourceDelete;
    QHash<QString, Result> m_results;
    QVariantList m_tombstones;
};

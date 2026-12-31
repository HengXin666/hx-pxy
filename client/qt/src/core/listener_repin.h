// 改钉预览 (docs/CLIENT_API.md §3.10.1): listeners pinned to a node a subscription retired, and where each would move.
// GET /listeners/repin reads the plan; the person ticks rows; POST /listeners/repin moves the ticked rows that have a
// replacement, POST /listeners/withheld/delete deletes the ticked rows that have none. Opened from the checkup's
// repin_listeners 修复 and the 中转 page banner. Parsing and selection are static / plain and unit-tested
// (tests/test_listener_repin.cpp).
#pragma once

#include <QList>
#include <QObject>
#include <QPointer>
#include <QSet>
#include <QVariantList>

namespace api {
class ApiClient;
}

class ListenerRepin : public QObject {
    Q_OBJECT
    Q_PROPERTY(QString busy READ busy NOTIFY changed)  // "" | load | repin | delete
    Q_PROPERTY(bool loaded READ loaded NOTIFY changed)
    // [{id, name, oldNode, oldStateLabel, region, newNode, reasonLabel, repinnable, checked}], repinnable first
    Q_PROPERTY(QVariantList rows READ rows NOTIFY changed)
    Q_PROPERTY(int repinnableCount READ repinnableCount NOTIFY changed)
    Q_PROPERTY(int strandedCount READ strandedCount NOTIFY changed)  // withheld with no replacement
    Q_PROPERTY(int checkedRepinCount READ checkedRepinCount NOTIFY changed)
    Q_PROPERTY(int checkedDeleteCount READ checkedDeleteCount NOTIFY changed)
    Q_PROPERTY(QStringList checkedDeleteNames READ checkedDeleteNames NOTIFY changed)  // for the confirm text
    Q_PROPERTY(QString error READ error NOTIFY changed)
public:
    struct Row {
        QString id, name, oldNodeId, oldNode, oldState, region, newNodeId, newNode, reason;
        bool repinnable() const { return !newNodeId.isEmpty(); }
    };

    explicit ListenerRepin(api::ApiClient *api, QObject *parent = nullptr);

    Q_INVOKABLE void refresh();
    Q_INVOKABLE void setChecked(const QString &id, bool on);
    // ticks every repinnable row (on) or clears them; stranded rows are never ticked in bulk
    Q_INVOKABLE void checkAllRepinnable(bool on);
    Q_INVOKABLE void checkAllStranded(bool on);
    Q_INVOKABLE void repinChecked();
    Q_INVOKABLE void deleteChecked();
    QStringList checkedDeleteNames() const;

    QString busy() const { return m_busy; }
    bool loaded() const { return m_loaded; }
    QVariantList rows() const;
    int repinnableCount() const;
    int strandedCount() const { return int(m_rows.size()) - repinnableCount(); }
    int checkedRepinCount() const { return int(checkedIds(true).size()); }
    int checkedDeleteCount() const { return int(checkedIds(false).size()); }
    QString error() const { return m_error; }

    static QList<Row> parse(const QByteArray &body);
    static QString reasonLabel(const QString &reason);
    static QString stateLabel(const QString &state);
    // Shows a parsed plan with the default ticks (every repinnable row); public for tests.
    void apply(const QList<Row> &rows);
    QStringList checkedIds(bool repinnable) const;

signals:
    void changed();
    // a write finished: what it did, for a toast, and the checkup reruns
    void done(const QString &message);

private:
    void write(const QString &path, const QStringList &ids, const QString &busy, const QString &verb);

    QPointer<api::ApiClient> m_api;
    QList<Row> m_rows;
    QSet<QString> m_checked;
    QString m_busy, m_error;
    bool m_loaded = false;
};

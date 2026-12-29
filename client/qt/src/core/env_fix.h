// 修复环境: the 设置 entry over /api/v1/client/envfix (docs/CLIENT_API.md §3.9). A preview lists what a crash or a
// switched client left behind; only the rows the daemon marks as its own to run (privilege user / net_admin) can be
// ticked, root and report rows stay greyed with their manual command; apply sends exactly the ticked ids, then the
// backups list offers undo. Every call is asynchronous and one runs at a time; parsing is static and unit-tested
// (tests/test_env_fix.cpp).
#pragma once

#include <QDateTime>
#include <QJsonObject>
#include <QList>
#include <QObject>
#include <QSet>
#include <QStringList>
#include <QVariantList>

namespace api {
class ApiClient;
struct Reply;
}  // namespace api

class EnvFix : public QObject {
    Q_OBJECT
    // "" when idle, else the call in flight: preview | apply | backups | undo
    Q_PROPERTY(QString busy READ busy NOTIFY changed)
    Q_PROPERTY(bool previewed READ previewed NOTIFY changed)
    // [{id, kind, kindLabel, privilege, privilegeLabel, target, summary, manual, undoable, runnable, checked}]
    Q_PROPERTY(QVariantList actions READ actions NOTIFY changed)
    Q_PROPERTY(int checkedCount READ checkedCount NOTIFY changed)
    Q_PROPERTY(bool applied READ applied NOTIFY changed)
    // [{id, summary, status, statusLabel, ok, manual, error}] in the order the daemon answered
    Q_PROPERTY(QVariantList results READ results NOTIFY changed)
    Q_PROPERTY(QString backupId READ backupId NOTIFY changed)
    // [{id, createdAt, entries: [summary], undone, undoneAt}], newest first
    Q_PROPERTY(QVariantList backups READ backups NOTIFY changed)
    Q_PROPERTY(QString error READ error NOTIFY changed)
    Q_PROPERTY(QString notice READ notice NOTIFY changed)
public:
    struct Action {
        QString id, kind, privilege, target, summary, manual;
        bool undoable = false;
        // Only what the daemon itself runs; root needs a person, report is someone else's (Clash Verge).
        bool runnable() const { return privilege == QLatin1String("user") || privilege == QLatin1String("net_admin"); }
    };
    struct Outcome {
        QString id, status, manual, error;
    };
    struct Backup {
        QString id;
        QDateTime createdAt, undoneAt;
        QStringList entries;  // each change's summary, in the order it was made
    };

    explicit EnvFix(api::ApiClient *api, QObject *parent = nullptr);

    Q_INVOKABLE void preview();
    Q_INVOKABLE void setChecked(const QString &id, bool on);
    Q_INVOKABLE void apply();
    Q_INVOKABLE void loadBackups();
    Q_INVOKABLE void undo(const QString &backupId);

    QString busy() const { return m_busy; }
    bool previewed() const { return m_previewed; }
    QVariantList actions() const;
    int checkedCount() const { return int(m_checked.size()); }
    bool applied() const { return m_applied; }
    QVariantList results() const;
    QString backupId() const { return m_backupId; }
    QVariantList backups() const;
    QString error() const { return m_error; }
    QString notice() const { return m_notice; }
    // the ids apply() sends: ticked and runnable, in preview order
    QStringList selectedIds() const;

    static QList<Action> parsePlan(const QJsonObject &o);
    static QList<Outcome> parseResults(const QJsonObject &o);
    static QList<Backup> parseBackups(const QJsonObject &o);
    static QString kindLabel(const QString &kind);
    static QString privilegeLabel(const QString &privilege);
    static QString statusLabel(const QString &status);
    // ticked when the preview opens: runnable and undoable (ending a process cannot be undone, so it is opt-in)
    static bool checkedByDefault(const Action &a) { return a.runnable() && a.undoable; }

signals:
    void changed();

private:
    bool begin(const QString &what, bool clearMessages = true);
    void fail(const api::Reply &r);

    api::ApiClient *m_api;
    QString m_busy;
    bool m_previewed = false;
    bool m_applied = false;
    QList<Action> m_actions;
    QSet<QString> m_checked;
    QList<Outcome> m_results;
    QString m_backupId;
    QList<Backup> m_backups;
    QString m_error;
    QString m_notice;
};

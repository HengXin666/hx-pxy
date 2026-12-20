// 服务器 page and the connection target (docs/CLIENT_UNIFY.md §6.3, §7): the remote hx-pxyd servers this daemon
// manages (/api/v1/remotes: status light, version, data plane, today's traffic, add, test, delete) and which one the
// server pages talk to. The target is Target { local | remote(id) }: it lives on the main ApiClient
// (setServerTarget), every server page follows it, and targetChanged tells them to reload. The registry itself is
// always this daemon's. API keys go out in the add request only; nothing here keeps one.
#pragma once

#include <functional>

#include <QHash>
#include <QJsonArray>
#include <QJsonObject>
#include <QObject>
#include <QSet>
#include <QStringList>
#include <QVariantMap>

#include "models/keyed_row_model.h"

namespace api { class ApiClient; }

class ServerRemotes : public QObject {
    Q_OBJECT
    Q_PROPERTY(KeyedRowModel *remotes READ remotes CONSTANT)
    Q_PROPERTY(bool remote READ remote NOTIFY targetChanged)
    Q_PROPERTY(QString targetId READ targetId NOTIFY targetChanged)
    Q_PROPERTY(QString targetName READ targetName NOTIFY targetChanged)
    Q_PROPERTY(QString targetVersion READ targetVersion NOTIFY targetChanged)
    Q_PROPERTY(QStringList features READ features NOTIFY targetChanged)
    Q_PROPERTY(bool loading READ loading NOTIFY loadingChanged)
    Q_PROPERTY(QString error READ error NOTIFY errorChanged)
public:
    explicit ServerRemotes(api::ApiClient *main, QObject *parent = nullptr);

    KeyedRowModel *remotes() const { return m_rows; }
    bool remote() const { return !m_targetId.isEmpty(); }
    QString targetId() const { return m_targetId; }
    QString targetName() const { return m_targetName; }
    QString targetVersion() const { return m_targetVersion; }
    // the target's service families (system/info features); empty while unknown
    QStringList features() const { return remote() ? m_targetFeatures : m_localFeatures; }
    bool loading() const { return m_pending > 0; }
    QString error() const { return m_error; }

    // A page is shown when its feature is served; an unknown feature list shows everything.
    Q_INVOKABLE bool has(const QString &feature) const;
    // GET /remotes, then a test of each remote so every status light is current.
    Q_INVOKABLE void refresh();
    Q_INVOKABLE void test(const QString &id);
    Q_INVOKABLE QString formError(const QVariantMap &form) const;
    // POST /remotes, then a test of the new remote; added(ok, error) answers the dialog.
    Q_INVOKABLE void add(const QVariantMap &form);
    Q_INVOKABLE void remove(const QString &id);
    // Tests the remote and, when it answers, makes it the target of every server page.
    Q_INVOKABLE void switchTo(const QString &id);
    Q_INVOKABLE void switchLocal();
    // 系统更新 of a remote (docs/CLIENT_UNIFY.md §8 U6): POST .../api/system/update, then test the remote every
    // updatePollMs until its version differs from the one before (the installer restarts the daemon), for at most
    // updateTimeoutMs. The row shows updating and updateText ("1.9.0 → 1.9.1").
    Q_INVOKABLE void update(const QString &id);
    void setUpdateTiming(int pollMs, int timeoutMs) { m_updatePollMs = pollMs; m_updateTimeoutMs = timeoutMs; }

    // Reply bodies -> state; public so tests drive them without a daemon.
    void applyRemotes(const QJsonArray &items);
    void applyTest(const QString &id, const QJsonObject &result);
    void applyLocalInfo(const QJsonObject &info);
    // Makes `id` the target with what its last test reported; false when the remote is unknown or not ok.
    bool useRemote(const QString &id);

signals:
    void targetChanged();
    void loadingChanged();
    void errorChanged();
    void added(bool ok, const QString &error);
    void result(const QString &text, bool error);

private:
    void sync();
    void begin();
    void end();
    void setError(const QString &e);
    void rebuild();
    void testThen(const QString &id, std::function<void(bool)> then);
    void pollUpdate(const QString &id);
    void endUpdate(const QString &id, const QString &text, bool error);

    api::ApiClient *m_main;
    api::ApiClient *m_api;  // the registry: always this daemon's /api/v1
    KeyedRowModel *m_rows;
    QJsonArray m_items;
    QHash<QString, QJsonObject> m_tests;
    QSet<QString> m_testing;  // id -> latest test result, newer than the listed last_test
    QStringList m_localFeatures;
    QString m_targetId;
    QString m_targetName;
    QString m_targetVersion;
    QStringList m_targetFeatures;
    int m_pending = 0;
    QString m_error;
    struct Update {
        QString before;
        qint64 deadline = 0;  // ms since epoch
        bool running = true;
        QString text;
    };
    QHash<QString, Update> m_updates;
    int m_updatePollMs = 3000;
    int m_updateTimeoutMs = 5 * 60 * 1000;
};

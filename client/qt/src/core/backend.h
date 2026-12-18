// The one object QML talks to: owns the API client, the event streams and every model.
// State comes only from hx-pxyd: `state` replaces status, `groups` replaces groups, and a revision change
// refetches profiles and rules; nothing is cached beyond what the events refresh.
// Write actions are in backend_actions.cpp. Why it is shaped this way:
// .agents/notes/implemented/feature/2026-12-19-qt-desktop-client.md
#pragma once

#include <QFutureWatcher>
#include <QObject>
#include <QVariantMap>
#include <functional>

#include "api/types.h"
// Full types: moc needs them for the pointer properties QML reads.
#include "core/app_settings.h"
#include "core/client_status.h"
#include "models/connection_filter.h"
#include "models/connection_model.h"
#include "models/group_model.h"
#include "models/log_model.h"
#include "models/profile_model.h"
#include "models/rule_model.h"
#include "models/traffic_history.h"

namespace api {
class ApiClient;
class EventStream;
struct Reply;
}  // namespace api

class Backend : public QObject {
    Q_OBJECT
    Q_PROPERTY(ClientStatus *status READ status CONSTANT)
    Q_PROPERTY(GroupModel *groups READ groups CONSTANT)
    Q_PROPERTY(ConnectionModel *connectionModel READ connectionModel CONSTANT)
    Q_PROPERTY(ConnectionFilter *connections READ connections CONSTANT)
    Q_PROPERTY(LogModel *logModel READ logModel CONSTANT)
    Q_PROPERTY(LogFilter *logs READ logs CONSTANT)
    Q_PROPERTY(RuleFilter *rules READ rules CONSTANT)
    Q_PROPERTY(ProfileModel *profiles READ profiles CONSTANT)
    Q_PROPERTY(TrafficHistory *traffic READ traffic CONSTANT)
    Q_PROPERTY(AppSettings *settings READ settings CONSTANT)
    Q_PROPERTY(bool connected READ connected NOTIFY connectedChanged)
    Q_PROPERTY(QString connectionError READ connectionError NOTIFY connectedChanged)
    Q_PROPERTY(bool wantConnections READ wantConnections WRITE setWantConnections NOTIFY wantConnectionsChanged)
    Q_PROPERTY(QString proxyCommand READ proxyCommand NOTIFY proxyCommandChanged)
public:
    explicit Backend(AppSettings *settings, QObject *parent = nullptr);
    ~Backend() override;

    void start();

    ClientStatus *status() const { return m_status; }
    GroupModel *groups() const { return m_groups; }
    ConnectionModel *connectionModel() const { return m_connModel; }
    ConnectionFilter *connections() const { return m_connFilter; }
    LogModel *logModel() const { return m_logModel; }
    LogFilter *logs() const { return m_logFilter; }
    RuleFilter *rules() const { return m_ruleFilter; }
    ProfileModel *profiles() const { return m_profiles; }
    TrafficHistory *traffic() const { return m_traffic; }
    AppSettings *settings() const { return m_settings; }
    api::ApiClient *apiClient() const { return m_api; }

    bool connected() const { return m_connected; }
    QString connectionError() const { return m_connError; }
    bool wantConnections() const { return m_wantConnections; }
    void setWantConnections(bool on);
    QString proxyCommand() const;

    // --- actions (backend_actions.cpp) ---
    Q_INVOKABLE void setMode(const QString &mode);
    Q_INVOKABLE void setTun(bool on);
    Q_INVOKABLE void setSystemProxy(bool on);
    Q_INVOKABLE void selectNode(const QString &group, const QString &node);
    Q_INVOKABLE void testGroup(const QString &group);
    Q_INVOKABLE void testNode(const QString &node);
    Q_INVOKABLE void closeConnection(const QString &id);
    Q_INVOKABLE void closeAllConnections();
    Q_INVOKABLE void addRemoteProfile(const QString &name, const QString &url, int autoUpdateMinutes);
    Q_INVOKABLE void addLocalProfile(const QString &name, const QString &content);
    Q_INVOKABLE void refreshProfile(const QString &id);
    Q_INVOKABLE void setActiveProfile(const QString &id);
    Q_INVOKABLE void deleteProfile(const QString &id);
    Q_INVOKABLE void loadEnhancement(const QString &scope, const QString &kind);
    Q_INVOKABLE void saveEnhancement(const QString &scope, const QString &kind, const QString &text);
    Q_INVOKABLE void importVerge(const QString &dir);
    Q_INVOKABLE void copyText(const QString &text, const QString &what);
    Q_INVOKABLE void reconnect();
    Q_INVOKABLE QString formatBytes(qint64 n) const;

    // Tray "退出 (还原代理)": turn off system proxy and TUN (each bounded by a short timeout), then call done.
    void restoreNetwork(std::function<void()> done);

signals:
    void connectedChanged();
    void wantConnectionsChanged();
    void proxyCommandChanged();
    void groupsReplaced();
    void toast(const QString &text, bool error);
    void enhancementLoaded(const QString &scope, const QString &kind, const QString &text, const QString &error);
    void enhancementSaved(const QString &scope, const QString &kind, bool ok, const QString &error);
    void profileAdded(bool ok, const QString &error);
    void importFinished(const QVariantMap &summary, const QString &error);

private:
    void applyConnectionSettings();
    void onEvent(const QByteArray &name, const QByteArray &data);
    void onState(const api::Status &s);
    void onStreamFailed(const QString &code, const QString &message);
    void refreshAll();
    void refreshStatus();
    void refreshGroups();
    void refreshProfiles();
    void refreshRules();
    void parseConnectionsAsync(const QByteArray &data);
    void updateConnStream();
    void setConnected(bool c, const QString &error = {});
    // Shared reply handling for writes: on error toast it (409 refetches first) and return false.
    bool check(const api::Reply &r);
    void applyStatusReply(const api::Reply &r);

    AppSettings *m_settings;
    api::ApiClient *m_api;
    api::EventStream *m_main;
    api::EventStream *m_connStream;
    ClientStatus *m_status;
    GroupModel *m_groups;
    ConnectionModel *m_connModel;
    ConnectionFilter *m_connFilter;
    LogModel *m_logModel;
    LogFilter *m_logFilter;
    RuleModel *m_ruleModel;
    RuleFilter *m_ruleFilter;
    ProfileModel *m_profiles;
    TrafficHistory *m_traffic;
    QFutureWatcher<api::ConnectionsSnapshot> m_connWatcher;
    QByteArray m_connPending;
    bool m_connected = false;
    QString m_connError;
    bool m_wantConnections = false;
    quint64 m_seenRevision = ~quint64(0);
    QString m_seenProfile;
};

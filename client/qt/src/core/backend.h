// The one object QML talks to: owns the API client, the event streams and every model.
// State comes only from hx-pxyd: `state` replaces status, `groups` replaces groups, and a revision change
// refetches profiles and rules; nothing is cached beyond what the events refresh.
// Write actions are in backend_actions.cpp. Why it is shaped this way:
// .agents/notes/implemented/feature/2026-12-19-qt-desktop-client.md
#pragma once

#include <QFutureWatcher>
#include <QHash>
#include <QJsonObject>
#include <QTimer>
#include <QUrl>
#include <QObject>
#include <QVariantMap>
#include <functional>

#include "api/types.h"
// Full types: moc needs them for the pointer properties QML reads.
#include "core/switch_op.h"
#include "core/app_settings.h"
#include "core/client_status.h"
#include "core/checkup.h"
#include "core/diagnose.h"
#include "core/ip_audit.h"
#include "core/groups_feed.h"
#include "core/latency_run.h"
#include "core/speed_test.h"
#include "core/view_prefs.h"
#include "models/connection_filter.h"
#include "models/connection_model.h"
#include "models/group_model.h"
#include "models/log_model.h"
#include "models/profile_model.h"
#include "models/rule_group_model.h"
#include "models/rule_model.h"
#include "models/traffic_history.h"

// Whole-group URL tests against a daemon without client.delay-batch run this many requests at once (Qt opens at
// most 6 connections to the daemon and the event streams hold some of them).
inline constexpr int kLatencyConcurrency = 8;
// streamed latency results are applied to the models at most this often
inline constexpr int kDelayBatchMs = 50;
// POST /proxies/delay: how long past one test's timeout the stream may stay silent before it counts as stuck
inline constexpr int kBatchSilenceMs = 15000;
// an older daemon without groups.delta: while the window is off screen its `groups` topic is not streamed
// (megabytes per latency test with ten thousand members); the tray menu reads a fresh copy this often instead
inline constexpr int kHiddenGroupsPollMs = 15000;

namespace api {
class ApiClient;
class EventStream;
struct Reply;
}  // namespace api

class Backend : public QObject {
    Q_OBJECT
    Q_PROPERTY(ClientStatus *status READ status CONSTANT)
    Q_PROPERTY(SwitchOp *tunOp READ tunOp CONSTANT)
    Q_PROPERTY(SwitchOp *systemProxyOp READ systemProxyOp CONSTANT)
    Q_PROPERTY(GroupModel *groups READ groups CONSTANT)
    Q_PROPERTY(ConnectionModel *connectionModel READ connectionModel CONSTANT)
    Q_PROPERTY(ConnectionFilter *connections READ connections CONSTANT)
    Q_PROPERTY(LogModel *logModel READ logModel CONSTANT)
    Q_PROPERTY(LogFilter *logs READ logs CONSTANT)
    Q_PROPERTY(RuleFilter *rules READ rules CONSTANT)
    Q_PROPERTY(ProfileModel *profiles READ profiles CONSTANT)
    Q_PROPERTY(TrafficHistory *traffic READ traffic CONSTANT)
    Q_PROPERTY(AppSettings *settings READ settings CONSTANT)
    Q_PROPERTY(UiPrefs *prefs READ prefs CONSTANT)
    Q_PROPERTY(SpeedTest *speedTest READ speedTest CONSTANT)
    Q_PROPERTY(Diagnose *diagnose READ diagnose CONSTANT)
    Q_PROPERTY(Checkup *checkup READ checkup CONSTANT)
    Q_PROPERTY(IpAudit *ipAudit READ ipAudit CONSTANT)
    Q_PROPERTY(RuleGroupModel *ruleGroups READ ruleGroups CONSTANT)
    Q_PROPERTY(RuleProviderModel *ruleProviders READ ruleProviders CONSTANT)
    // the group a sequential 真延迟 run is measuring, empty when none (one run at a time, like the daemon's lock)
    Q_PROPERTY(QString realTestGroup READ realTestGroup NOTIFY realTestChanged)
    Q_PROPERTY(bool connected READ connected NOTIFY connectedChanged)
    Q_PROPERTY(QString connectionError READ connectionError NOTIFY connectedChanged)
    // An expected daemon restart is under way (#109): the last status, rates and connections stay (greyed by
    // !connected) and the banner says restartText instead of 未连接, until it answers again or kRestartGraceMs pass.
    Q_PROPERTY(bool restarting READ restarting NOTIFY connectedChanged)
    Q_PROPERTY(QString restartText READ restartText NOTIFY connectedChanged)
    // GET /api/v1/system/info on each (re)connect (backend_daemon_info.cpp, #111): the daemon's version for the 设置
    // page, schemaNewer for the read-only banner, daemonNewer when it is a newer release than this client
    Q_PROPERTY(QString daemonVersion READ daemonVersion NOTIFY daemonInfoChanged)
    Q_PROPERTY(bool daemonNewer READ daemonNewer NOTIFY daemonInfoChanged)
    Q_PROPERTY(bool schemaNewer READ schemaNewer NOTIFY daemonInfoChanged)
    Q_PROPERTY(QStringList daemonCapabilities READ daemonCapabilities NOTIFY daemonInfoChanged)
    Q_PROPERTY(bool wantConnections READ wantConnections WRITE setWantConnections NOTIFY wantConnectionsChanged)
    // the main window is on screen (visible, not minimized): off screen, group updates are applied rarely
    Q_PROPERTY(bool windowShown READ windowShown WRITE setWindowShown NOTIFY windowShownChanged)
    Q_PROPERTY(QString proxyCommand READ proxyCommand NOTIFY proxyCommandChanged)
public:
    explicit Backend(AppSettings *settings, QObject *parent = nullptr);
    ~Backend() override;

    void start();

    ClientStatus *status() const { return m_status; }
    SwitchOp *tunOp() const { return m_tunOp; }
    SwitchOp *systemProxyOp() const { return m_systemProxyOp; }
    GroupModel *groups() const { return m_groups; }
    ConnectionModel *connectionModel() const { return m_connModel; }
    ConnectionFilter *connections() const { return m_connFilter; }
    LogModel *logModel() const { return m_logModel; }
    LogFilter *logs() const { return m_logFilter; }
    RuleFilter *rules() const { return m_ruleFilter; }
    ProfileModel *profiles() const { return m_profiles; }
    TrafficHistory *traffic() const { return m_traffic; }
    AppSettings *settings() const { return m_settings; }
    UiPrefs *prefs() const { return m_prefs; }
    SpeedTest *speedTest() const { return m_speedTest; }
    Diagnose *diagnose() const { return m_diagnose; }
    Checkup *checkup() const { return m_checkup; }
    IpAudit *ipAudit() const { return m_ipAudit; }
    RuleGroupModel *ruleGroups() const { return m_ruleGroups; }
    RuleProviderModel *ruleProviders() const { return m_ruleProviders; }
    QString realTestGroup() const { return m_realGroup; }
    api::ApiClient *apiClient() const { return m_api; }

    bool connected() const { return m_connected; }
    QString connectionError() const { return m_connError; }
    bool restarting() const { return m_restarting; }
    QString daemonVersion() const;
    bool daemonNewer() const;
    bool schemaNewer() const { return m_daemonInfo.schemaNewer; }
    QStringList daemonCapabilities() const { return m_daemonInfo.capabilities; }
    const api::DaemonInfo &daemonInfo() const { return m_daemonInfo; }
    QString restartText() const { return m_restartText; }
    // The stream's next drop is a restart, not a failure: keep what is shown and reconnect fast. Also called on
    // the daemon's own `restarting` event. Empty text: 后台正在重启….
    Q_INVOKABLE void expectRestart(const QString &text = {});
    static constexpr int kRestartGraceMs = 8000;
    bool wantConnections() const { return m_wantConnections; }
    bool windowShown() const { return m_windowShown; }
    void setWindowShown(bool on);
    void setWantConnections(bool on);
    QString proxyCommand() const;

    // --- actions (backend_actions.cpp) ---
    Q_INVOKABLE void setMode(const QString &mode);
    Q_INVOKABLE void setTun(bool on);
    // restoreNetwork waits this long at most for the two writes.
    static constexpr int kRestoreNetworkCapMs = 10000;
    Q_INVOKABLE void setSystemProxy(bool on);
    // PUT /close-on-switch {"mode"}: smart | all | off, what switching a group's member closes (#261); a daemon
    // before the modes gets {"enabled"} (smart and all both read as on there)
    Q_INVOKABLE void setSwitchClose(const QString &mode);
    // PUT /block-pcdn: whether the built-in PCDN / P2P list is rejected ahead of the profile's rules
    Q_INVOKABLE void setBlockPCDN(bool on);
    // role: service | desktop (CLIENT.md §18); a switch to the desktop proxy with something to take over asks
    // first: requestRole emits roleConfirmRequested, the dialog's yes calls setRole(..., true)
    Q_INVOKABLE void setRole(const QString &role, bool confirm);
    Q_INVOKABLE void requestRole(const QString &role);
    Q_INVOKABLE void selectNode(const QString &group, const QString &node);
    Q_INVOKABLE void testNode(const QString &node);
    // --- streaming group tests (backend_latency.cpp): every member's result shows as it arrives ---
    // the group's latency button: URL test or 真延迟 by prefs.latencyMode
    Q_INVOKABLE void testGroupLatency(const QString &group);
    // URL test of every testable member, at most kLatencyConcurrency at once
    Q_INVOKABLE void testGroup(const QString &group);
    // 真延迟 of every testable member, one after another (the daemon runs one probe at a time)
    Q_INVOKABLE void testGroupReal(const QString &group);
    // 优选: URL-test the group, then select its fastest live member if nobody changed the selection meanwhile
    Q_INVOKABLE void bestGroup(const QString &group);
    Q_INVOKABLE void cancelGroupTest(const QString &group);
    Q_INVOKABLE void cancelRealTest();
    Q_INVOKABLE bool groupTesting(const QString &group) const { return m_runs.contains(group); }
    // --- hide / delete groups (backend_groups.cpp, CLIENT_API §3.3.1) ---
    Q_INVOKABLE void setGroupHidden(const QString &group, bool hidden);
    // DELETE /groups/{name}; a group still referenced answers groupDeleteRefused with the list
    Q_INVOKABLE void deleteGroup(const QString &group);
    // --- 真延迟 of one node, rule providers (backend_probe.cpp) ---
    Q_INVOKABLE void testNodeReal(const QString &node);
    Q_INVOKABLE void refreshRuleProvider(const QString &name);
    Q_INVOKABLE void refreshRuleView();
    Q_INVOKABLE QString defaultSpeedTarget() const;
    Q_INVOKABLE void closeConnection(const QString &id);
    Q_INVOKABLE void closeAllConnections();
    // autoUpdateMinutes < 0: follow the subscription's Profile-Update-Interval; 0: never; an empty name: hx-pxyd names it
    Q_INVOKABLE void addRemoteProfile(const QString &name, const QString &url, int autoUpdateMinutes = -1);
    Q_INVOKABLE void addLocalProfile(const QString &name, const QString &content);
    // a Clash / Mihomo YAML dropped on the 配置 page: added as a local profile named after the file
    Q_INVOKABLE void addProfileFromFile(const QUrl &file);
    Q_INVOKABLE void refreshProfile(const QString &id);
    Q_INVOKABLE void setActiveProfile(const QString &id);
    Q_INVOKABLE void deleteProfile(const QString &id);
    Q_INVOKABLE void loadEnhancement(const QString &scope, const QString &kind);
    Q_INVOKABLE void saveEnhancement(const QString &scope, const QString &kind, const QString &text);
    Q_INVOKABLE void importVerge(const QString &dir);
    Q_INVOKABLE void copyText(const QString &text, const QString &what);
    Q_INVOKABLE void reconnect();
    Q_INVOKABLE QString formatBytes(qint64 n) const;

    // Tray 退出: turn off system proxy and TUN (each bounded by a short timeout), then call done.
    void restoreNetwork(std::function<void()> done);

signals:
    void realTestChanged();
    void connectedChanged();
    void wantConnectionsChanged();
    void proxyCommandChanged();
    void groupsReplaced();
    void windowShownChanged();
    void daemonInfoChanged();
    void toast(const QString &text, bool error);
    void enhancementLoaded(const QString &scope, const QString &kind, const QString &text, const QString &error);
    void enhancementSaved(const QString &scope, const QString &kind, bool ok, const QString &error);
    void profileAdded(bool ok, const QString &error);
    void importFinished(const QVariantMap &summary, const QString &error);
    // references: [{kind, name}], total may exceed the list
    void groupDeleteRefused(const QString &group, const QVariantList &references, int total);
    void roleConfirmRequested();

private:
    void applyConnectionSettings();
    void onEvent(const QByteArray &name, const QByteArray &data);
    void onState(const api::Status &s);
    void onStreamFailed(const QString &code, const QString &message);
    void refreshAll();
    void refreshDaemonInfo();
    void refreshStatus();
    void refreshGroups();
    void refreshProfiles();
    void refreshRules();
    enum class RunKind { Url, Real, Best };
    void startRun(const QString &group, RunKind kind);
    LatencyRun::BatchRequest batchRequest(QJsonObject body);
    void parseConnectionsAsync(const QByteArray &data);
    void applyGroups(const QList<api::Group> &groups);
    // latency results land in batches: one model pass per batch, not one per member of a group of thousands
    void queueDelay(const QString &node, int delay, bool sticky);
    void flushDelays();
    void updateConnStream();
    // groups.delta streams while connected; an older daemon's `groups` only while the window is on screen
    void updateGroupsStream();
    void onGroupsStreamFailed(const QString &code);
    void updateTrafficWatched();
    void setConnected(bool c, const QString &error = {});
    // status, rates and connections: what may not look live while disconnected
    void clearLive();
    // Shared reply handling for writes: on error toast it (409 refetches first) and return false.
    bool check(const api::Reply &r);
    void applyStatusReply(const api::Reply &r);

    AppSettings *m_settings;
    api::ApiClient *m_api;
    api::EventStream *m_main;
    api::EventStream *m_connStream;
    api::EventStream *m_groupsStream;
    ClientStatus *m_status;
    SwitchOp *m_tunOp = new SwitchOp(this);
    SwitchOp *m_systemProxyOp = new SwitchOp(this);
    GroupModel *m_groups;
    ConnectionModel *m_connModel;
    ConnectionFilter *m_connFilter;
    LogModel *m_logModel;
    LogFilter *m_logFilter;
    RuleModel *m_ruleModel;
    RuleFilter *m_ruleFilter;
    ProfileModel *m_profiles;
    TrafficHistory *m_traffic;
    UiPrefs *m_prefs;
    SpeedTest *m_speedTest;
    Diagnose *m_diagnose;
    Checkup *m_checkup;
    IpAudit *m_ipAudit;
    RuleGroupModel *m_ruleGroups;
    RuleProviderModel *m_ruleProviders;
    QTimer *m_ruleDebounce;
    LatencyBudget *m_latencyBudget = nullptr;  // shared by URL runs: kLatencyConcurrency probes in flight overall
    QHash<QString, LatencyRun *> m_runs;  // by group; at most one 真延迟 run (m_realGroup)
    QString m_realGroup;
    quint64 m_ruleSeq = 0;
    QFutureWatcher<api::ConnectionsSnapshot> m_connWatcher;
    QByteArray m_connPending;
    GroupsFeed *m_groupsFeed = new GroupsFeed(this);
    QHash<QString, int> m_delayBatch[2];  // [sticky]
    QTimer *m_delayFlush = new QTimer(this);
    bool m_windowShown = true;
    // the daemon streams groups.delta (CLIENT_API §4); false once it refused the topic (an older daemon)
    bool m_groupsDelta = true;
    QTimer *m_hiddenGroupsPoll = new QTimer(this);
    bool m_connected = false;
    QString m_connError;
    bool m_restarting = false;
    QString m_restartText;
    QTimer *m_restartGrace;
    api::ApiClient *m_infoApi; // /api/v1 (system/info), same base and token as m_api
    api::DaemonInfo m_daemonInfo;
    bool m_wantConnections = false;
    quint64 m_seenRevision = ~quint64(0);
    QString m_seenProfile;
};

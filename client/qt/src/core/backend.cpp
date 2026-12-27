#include "core/backend.h"

#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QtConcurrent/QtConcurrentRun>
#include <utility>

#include "api/api_client.h"
#include "api/event_stream.h"
#include "api/token_source.h"
#include "core/app_settings.h"
#include "core/client_status.h"
#include "core/error_text.h"
#include "core/format.h"
#include "models/connection_filter.h"
#include "models/connection_model.h"
#include "models/group_model.h"
#include "models/log_model.h"
#include "models/profile_model.h"
#include "models/rule_model.h"
#include "models/traffic_history.h"

/**
 * Qt6 桌面客户端只做 hx-pxyd 的前端, 状态全在守护进程, 列表在 C++ 增量更新
 * .agents/notes/implemented/feature/2026-12-19-qt-desktop-client.md
 * .agents/notes/implemented/feature/2026-12-20-client-diagnose.md
 */
Backend::Backend(AppSettings *settings, QObject *parent)
    : QObject(parent),
      m_settings(settings),
      m_api(new api::ApiClient(this)),
      m_main(new api::EventStream(m_api, {"state", "traffic", "logs"}, this)),
      m_connStream(new api::EventStream(m_api, {"connections"}, this)),
      m_groupsStream(new api::EventStream(m_api, {"groups"}, this)),
      m_status(new ClientStatus(this)),
      m_groups(new GroupModel(this)),
      m_connModel(new ConnectionModel(this)),
      m_connFilter(new ConnectionFilter(m_connModel, this)),
      m_logModel(new LogModel(5000, this)),
      m_logFilter(new LogFilter(m_logModel, this)),
      m_ruleModel(new RuleModel(this)),
      m_ruleFilter(new RuleFilter(m_ruleModel, this)),
      m_profiles(new ProfileModel(this)),
      m_traffic(new TrafficHistory(this)),
      m_prefs(new UiPrefs(this)),
      m_speedTest(new SpeedTest(m_api, m_prefs, this)),
      m_diagnose(new Diagnose(m_api, this)),
      m_ruleGroups(new RuleGroupModel(this)),
      m_ruleProviders(new RuleProviderModel(this)),
      m_ruleDebounce(new QTimer(this)),
      m_restartGrace(new QTimer(this)),
      m_infoApi(new api::ApiClient(this)) {
    connect(m_groupsFeed, &GroupsFeed::parsed, this, &Backend::applyGroups);
    m_delayFlush->setSingleShot(true);
    m_delayFlush->setInterval(kDelayBatchMs);
    connect(m_delayFlush, &QTimer::timeout, this, &Backend::flushDelays);
    m_hiddenGroupsPoll->setInterval(kHiddenGroupsPollMs);
    connect(m_hiddenGroupsPoll, &QTimer::timeout, this, &Backend::refreshGroups);
    m_infoApi->setPrefix(QStringLiteral("/api/v1"));
    m_restartGrace->setSingleShot(true);
    m_restartGrace->setInterval(kRestartGraceMs);
    // the restart took too long: it is a disconnect after all, and nothing stale may look live any more
    connect(m_restartGrace, &QTimer::timeout, this, [this] {
        if (!m_restarting) return;
        m_restarting = false;
        if (!m_connected) clearLive();
        emit connectedChanged();
    });
    // 代理 page node order and the 规则 grouping persist in UiPrefs; the models follow them.
    const auto applyPrefs = [this] {
        m_groups->setSortMode(m_prefs->proxySort());
        m_groups->setHideUnreachable(m_prefs->hideUnreachable());
        m_ruleGroups->setBy(m_prefs->ruleGroupBy());
    };
    applyPrefs();
    connect(m_prefs, &UiPrefs::changed, this, applyPrefs);
    m_ruleDebounce->setSingleShot(true);
    m_ruleDebounce->setInterval(250);
    connect(m_ruleDebounce, &QTimer::timeout, this, &Backend::refreshRuleView);
    connect(m_ruleGroups, &RuleGroupModel::queryChanged, this, [this] {
        if (m_prefs->ruleGroupBy() != m_ruleGroups->by()) m_prefs->setRuleGroupBy(m_ruleGroups->by());
        m_ruleGroups->setLoading(true);
        m_ruleDebounce->start();
    });
    connect(m_main, &api::EventStream::event, this, &Backend::onEvent);
    connect(m_connStream, &api::EventStream::event, this, &Backend::onEvent);
    connect(m_groupsStream, &api::EventStream::event, this, &Backend::onEvent);
    connect(m_main, &api::EventStream::opened, this, [this] {
        setConnected(true);
        refreshDaemonInfo(); // a restart may have brought another version
        refreshAll();
        updateConnStream();
        updateGroupsStream();
    });
    connect(m_main, &api::EventStream::failed, this, &Backend::onStreamFailed);
    connect(&m_connWatcher, &QFutureWatcher<api::ConnectionsSnapshot>::finished, this, [this] {
        if (m_connStream->running()) m_connModel->apply(m_connWatcher.result());
        if (!m_connPending.isEmpty()) parseConnectionsAsync(std::exchange(m_connPending, {}));
    });
    connect(m_settings, &AppSettings::connectionChanged, this, &Backend::reconnect);
    connect(m_status, &ClientStatus::changed, this, &Backend::proxyCommandChanged);
    connect(m_status, &ClientStatus::changed, this, [this] {
        m_groups->setShowGlobal(m_status->mode() == QLatin1String("global"));
    });
    connect(m_api, &api::ApiClient::unauthorized, this,
            [this] { setConnected(false, errtext::forCode("unauthorized", {})); });
}

Backend::~Backend() {
    m_main->stop();
    m_connStream->stop();
    m_groupsStream->stop();
    m_connWatcher.waitForFinished();
}

void Backend::start() {
    applyConnectionSettings();
    m_main->start();
}

void Backend::applyConnectionSettings() {
    m_api->setBaseUrl(m_settings->effectiveBaseUrl());
    const QString tokenFile = m_settings->effectiveTokenFile();
    const QByteArray token = api::readToken(tokenFile);
    m_api->setToken(token);
    if (token.isEmpty()) setConnected(false, QStringLiteral("读不到本机令牌: %1").arg(tokenFile));
}

void Backend::reconnect() {
    m_main->stop();
    m_connStream->stop();
    m_groupsStream->stop();
    m_hiddenGroupsPoll->stop();
    applyConnectionSettings();
    m_main->start();
}

void Backend::clearLive() {
    m_status->invalidate();
    m_traffic->clear();
    m_connModel->clear();
}

/**
 * 预期中的后台重启是软断线: 保留状态并快速重连 (#109)
 * .agents/notes/implemented/feature/2026-12-23-client-handover.md
 */
void Backend::expectRestart(const QString &text) {
    m_restarting = true;
    m_restartText = text.isEmpty() ? QStringLiteral("后台正在重启…") : text;
    m_main->expectRestart();
    m_restartGrace->start();
    emit connectedChanged();
}

void Backend::setConnected(bool c, const QString &error) {
    if (c && m_restarting) {
        m_restarting = false;
        m_restartGrace->stop();
    } else if (c == m_connected && error == m_connError) {
        return;
    }
    m_connected = c;
    m_connError = c ? QString() : error;
    // Nothing stale may look live: status, rates and connections go; groups stay (greyed by the status) so a
    // short daemon restart does not blank the 代理 page. An expected restart keeps them all, greyed (#109).
    if (!c && !m_restarting) clearLive();
    emit connectedChanged();
}

void Backend::onStreamFailed(const QString &code, const QString &message) {
    m_connStream->stop();
    m_groupsStream->stop();
    m_hiddenGroupsPoll->stop();
    if (code == QLatin1String("unauthorized") || code == QLatin1String("http_401")) {
        // The daemon may have regenerated the token file; re-read it before the next attempt.
        m_api->setToken(api::readToken(m_settings->effectiveTokenFile()));
    }
    setConnected(false, errtext::forCode(code, message));
}

void Backend::setWantConnections(bool on) {
    if (on == m_wantConnections) return;
    m_wantConnections = on;
    emit wantConnectionsChanged();
    updateConnStream();
}

void Backend::updateConnStream() {
    // The connections topic is ~1 MB/s at 2000 rows; subscribe only while a page shows it.
    if (m_wantConnections && m_connected) {
        m_connStream->start();
    } else {
        m_connStream->stop();
    }
}

QString Backend::proxyCommand() const {
    const int port = m_status->mixedPort();
    if (port <= 0) return {};
    const QString hp = QStringLiteral("http://127.0.0.1:%1").arg(port);
    return QStringLiteral("export http_proxy=%1 https_proxy=%1 all_proxy=socks5://127.0.0.1:%2 "
                          "no_proxy=localhost,127.0.0.1,::1")
        .arg(hp)
        .arg(port);
}

QString Backend::formatBytes(qint64 n) const { return fmt::bytes(n); }

void Backend::onEvent(const QByteArray &name, const QByteArray &data) {
    if (name == "traffic") {
        const auto t = api::Traffic::fromJson(QJsonDocument::fromJson(data).object());
        m_traffic->push(t);
    } else if (name == "state") {
        onState(api::Status::fromJson(QJsonDocument::fromJson(data).object()));
    } else if (name == "groups") {
        m_groupsFeed->push(data);
    } else if (name == "log") {
        m_logModel->push(api::LogEntry::fromJson(QJsonDocument::fromJson(data).object()));
    } else if (name == "connections") {
        parseConnectionsAsync(data);
    } else if (name == "restarting") {
        expectRestart(); // the stream already reconnects fast (EventStream)
    }
}

void Backend::parseConnectionsAsync(const QByteArray &data) {
    // 2000 rows is ~600 KB of JSON per second: parse off the GUI thread, apply the diff on it.
    // While a parse runs only the newest payload is kept, so a slow tick never queues up.
    if (m_connWatcher.isRunning()) {
        m_connPending = data;
        return;
    }
    m_connWatcher.setFuture(QtConcurrent::run(api::parseConnections, data));
}

void Backend::onState(const api::Status &s) {
    if (!s.valid) return;
    m_api->setRevision(s.revision);
    const bool revisionMoved = s.revision != m_seenRevision;
    const bool profileMoved = s.activeProfile != m_seenProfile;
    m_seenRevision = s.revision;
    m_seenProfile = s.activeProfile;
    m_status->set(s);
    m_profiles->setActive(s.activeProfile);
    if (revisionMoved) {
        refreshProfiles();
        refreshRules();
    }
    // A profile switch changes the whole group graph.
    if (profileMoved) refreshGroups();
}

void Backend::refreshAll() {
    refreshStatus();
    refreshGroups();
    refreshProfiles();
    refreshRules();
}

void Backend::refreshStatus() {
    m_api->get("/status", this, [this](const api::Reply &r) {
        if (r.ok()) onState(api::Status::fromJson(r.json().object()));
    });
}

void Backend::refreshGroups() {
    m_api->get("/groups", this, [this](const api::Reply &r) {
        if (r.ok()) m_groupsFeed->push(r.body, true);
    });
}

void Backend::applyGroups(const QList<api::Group> &groups) {
    flushDelays();  // a batched result is older than this snapshot
    m_groups->replace(groups);
    emit groupsReplaced();
}

void Backend::setWindowShown(bool on) {
    if (on == m_windowShown) return;
    m_windowShown = on;
    m_groupsFeed->setShown(on);
    updateGroupsStream();
    if (on && m_connected) refreshGroups();  // what changed while off screen shows now
    emit windowShownChanged();
}

/**
 * 窗口不在屏幕上时不订阅 groups, 慢速拉取; 回到屏幕再订阅
 * .agents/notes/implemented/bug-fix/2026-12-28-client-big-groups-linear-updates.md
 */
void Backend::updateGroupsStream() {
    if (m_connected && m_windowShown) {
        m_hiddenGroupsPoll->stop();
        m_groupsStream->start();
    } else {
        m_groupsStream->stop();
        if (m_connected) m_hiddenGroupsPoll->start();
        else m_hiddenGroupsPoll->stop();
    }
}

void Backend::queueDelay(const QString &node, int delay, bool sticky) {
    m_delayBatch[sticky ? 1 : 0].insert(node, delay);
    if (!m_delayFlush->isActive()) m_delayFlush->start();
}

void Backend::flushDelays() {
    m_delayFlush->stop();
    for (int sticky = 0; sticky < 2; ++sticky)
        if (!m_delayBatch[sticky].isEmpty()) m_groups->applyDelays(std::exchange(m_delayBatch[sticky], {}), sticky == 1);
}

void Backend::refreshProfiles() {
    m_api->get("/profiles", this, [this](const api::Reply &r) {
        if (r.ok()) m_profiles->replace(api::ProfileList::fromJson(r.json().object()));
    });
}

void Backend::refreshRules() {
    m_api->get("/rules", this, [this](const api::Reply &r) {
        if (r.ok()) m_ruleModel->replace(api::rulesFromJson(r.json().array()));
    });
    refreshRuleView();
    m_api->get("/rule-providers", this, [this](const api::Reply &r) {
        if (r.ok()) m_ruleProviders->replace(r.json().array());
    });
}

bool Backend::check(const api::Reply &r) {
    if (r.ok()) return true;
    if (r.code == QLatin1String("revision_conflict")) refreshAll();
    emit toast(errtext::forCode(r.code, r.message), true);
    return false;
}

void Backend::applyStatusReply(const api::Reply &r) {
    if (!check(r)) return;
    onState(api::Status::fromJson(r.json().object()));
}

// Backend write actions: every write carries If-Match (ApiClient), applies the daemon's answer, and toasts
// failures by error code. The daemon pushes `state` / `groups` afterwards, so other frontends stay in sync.
#include <QClipboard>
#include <QFile>
#include <QFileInfo>
#include <QGuiApplication>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QTimer>

#include "api/api_client.h"
#include "core/app_settings.h"
#include "core/backend.h"
#include "core/error_text.h"
#include "core/format.h"
#include "models/connection_model.h"
#include "models/group_model.h"

using api::ApiClient;
using api::Reply;

void Backend::setMode(const QString &mode) {
    m_api->sendJson("PUT", "/mode", QJsonDocument(QJsonObject{{"mode", mode}}), this,
                    [this](const Reply &r) { applyStatusReply(r); });
}

// A switch shows the asked-for state until the daemon answers and drops clicks meanwhile (core/switch_op.h).
void Backend::setTun(bool on) {
    if (!m_tunOp->begin(on)) return;
    m_api->sendJson("PUT", "/tun", QJsonDocument(QJsonObject{{"enabled", on}}), this, [this](const Reply &r) {
        applyStatusReply(r);
        m_tunOp->finish();
    });
}

void Backend::setSystemProxy(bool on) {
    if (!m_systemProxyOp->begin(on)) return;
    m_api->sendJson("PUT", "/system-proxy", QJsonDocument(QJsonObject{{"enabled", on}}), this, [this](const Reply &r) {
        applyStatusReply(r);
        m_systemProxyOp->finish();
    });
}

void Backend::setSwitchClose(const QString &mode) {
    m_api->sendJson("PUT", "/close-on-switch", QJsonDocument(m_status->value().switchCloseBody(mode)), this,
                    [this](const Reply &r) { applyStatusReply(r); });
}

void Backend::setBlockPCDN(bool on) {
    m_api->sendJson("PUT", "/block-pcdn", QJsonDocument(QJsonObject{{"enabled", on}}), this,
                    [this](const Reply &r) { applyStatusReply(r); });
}

void Backend::setRole(const QString &role, bool confirm) {
    m_api->sendJson("PUT", "/role", QJsonDocument(QJsonObject{{"role", role}, {"confirm", confirm}}), this,
                    [this](const Reply &r) { applyStatusReply(r); });
}

void Backend::requestRole(const QString &role) {
    if (role == QLatin1String("desktop") && !m_status->value().roleTakeover.isEmpty()) {
        emit roleConfirmRequested();
        return;
    }
    setRole(role, false);
}

void Backend::selectNode(const QString &group, const QString &node) {
    m_api->sendJson("PUT", "/groups/" + ApiClient::seg(group), QJsonDocument(QJsonObject{{"now", node}}), this,
                    [this](const Reply &r) {
                        if (!check(r)) return;
                        // The answer is the group; splice it into the last full list so the UI moves now.
                        const auto g = api::Group::fromJson(r.json().object());
                        auto all = m_groups->all();
                        for (auto &x : all)
                            if (x.name == g.name) x = g;
                        m_groups->replace(all);
                        emit groupsReplaced();
                    });
}

void Backend::testNode(const QString &node) {
    if (m_groups->nodeTesting(node)) return;  // a second click while it measures does nothing
    m_groups->setNodeTesting(node, true);
    const QJsonObject body{{"url", m_settings->latencyUrl()}, {"timeoutMs", m_settings->latencyTimeoutMs()}};
    m_api->sendJson(
        "POST", "/proxies/" + ApiClient::seg(node) + "/delay", QJsonDocument(body), this,
        [this, node](const Reply &r) {
            m_groups->setNodeTesting(node, false);
            if (!check(r)) return;
            m_groups->applyDelays({{node, r.json().object().value("delay").toInt()}});
            emit groupsReplaced();
        },
        false);
}

void Backend::closeConnection(const QString &id) {
    m_api->del(
        "/connections/" + ApiClient::seg(id), this,
        [this, id](const Reply &r) {
            if (r.ok() || r.status == 404) m_connModel->removeId(id);  // 404: it closed on its own meanwhile
            else check(r);
        },
        false);
}

void Backend::closeAllConnections() {
    m_api->del(
        "/connections", this,
        [this](const Reply &r) {
            if (!check(r)) return;
            m_connModel->clear();
            emit toast(QStringLiteral("已关闭全部连接"), false);
        },
        false);
}

void Backend::addRemoteProfile(const QString &name, const QString &url, int autoUpdateMinutes) {
    QJsonObject body{{"name", name}, {"type", "remote"}, {"url", url}};
    // negative: leave it to hx-pxyd, which takes the server's Profile-Update-Interval, else a day (CLIENT_API §3.2)
    if (autoUpdateMinutes >= 0) body.insert("autoUpdateMinutes", autoUpdateMinutes);
    m_api->sendJson("POST", "/profiles", QJsonDocument(body), this, [this](const Reply &r) {
        emit profileAdded(r.ok(), r.ok() ? QString() : errtext::forCode(r.code, r.message));
        if (r.ok()) {
            emit toast(QStringLiteral("已添加订阅"), false);
            refreshProfiles();
        }
    });
}

void Backend::addLocalProfile(const QString &name, const QString &content) {
    const QJsonObject body{{"name", name}, {"type", "local"}, {"content", content}};
    m_api->sendJson("POST", "/profiles", QJsonDocument(body), this, [this](const Reply &r) {
        emit profileAdded(r.ok(), r.ok() ? QString() : errtext::forCode(r.code, r.message));
        if (r.ok()) {
            emit toast(QStringLiteral("已添加本地配置"), false);
            refreshProfiles();
        }
    });
}

void Backend::addProfileFromFile(const QUrl &file) {
    constexpr qint64 kMaxBytes = 8 << 20;  // a profile is YAML text; anything larger is not one
    QFile f(file.toLocalFile());
    if (!file.isLocalFile() || f.size() > kMaxBytes || !f.open(QIODevice::ReadOnly)) {
        emit toast(QStringLiteral("无法读取 %1").arg(file.fileName()), true);
        return;
    }
    addLocalProfile(QFileInfo(f).completeBaseName(), QString::fromUtf8(f.readAll()));
}

void Backend::refreshProfile(const QString &id) {
    m_profiles->setUpdating(id, true);
    m_api->sendJson("POST", "/profiles/" + ApiClient::seg(id) + "/refresh", QJsonDocument(QJsonObject{}), this,
                    [this, id](const Reply &r) {
                        m_profiles->setUpdating(id, false);
                        if (!check(r)) return;
                        const auto p = api::Profile::fromJson(r.json().object());
                        if (p.lastError.isEmpty()) emit toast(QStringLiteral("「%1」已更新").arg(p.name), false);
                        else emit toast(p.lastError, true);
                        refreshProfiles();
                    });
}

void Backend::setActiveProfile(const QString &id) {
    m_api->sendJson("PUT", "/profiles/active", QJsonDocument(QJsonObject{{"id", id}}), this,
                    [this](const Reply &r) { applyStatusReply(r); });
}

void Backend::deleteProfile(const QString &id) {
    m_api->del("/profiles/" + ApiClient::seg(id), this, [this](const Reply &r) {
        if (!check(r)) return;
        emit toast(QStringLiteral("已删除配置"), false);
        refreshProfiles();
    });
}

void Backend::loadEnhancement(const QString &scope, const QString &kind) {
    m_api->get("/enhancements/" + ApiClient::seg(scope) + '/' + ApiClient::seg(kind), this,
               [this, scope, kind](const Reply &r) {
                   // 404 means "never written": start from an empty editor.
                   if (r.ok() || r.status == 404) emit enhancementLoaded(scope, kind, r.ok() ? QString::fromUtf8(r.body) : QString(), {});
                   else emit enhancementLoaded(scope, kind, {}, errtext::forCode(r.code, r.message));
               });
}

void Backend::saveEnhancement(const QString &scope, const QString &kind, const QString &text) {
    m_api->sendText("PUT", "/enhancements/" + ApiClient::seg(scope) + '/' + ApiClient::seg(kind), text, this,
                    [this, scope, kind](const Reply &r) {
                        if (r.code == QLatin1String("revision_conflict")) refreshAll();
                        // 422 compile errors are shown inline in the editor, not as a toast.
                        emit enhancementSaved(scope, kind, r.ok(), r.ok() ? QString() : errtext::forCode(r.code, r.message));
                        if (r.ok()) emit toast(QStringLiteral("已保存并校验通过"), false);
                    });
}

void Backend::importVerge(const QString &dir) {
    m_api->sendJson("POST", "/import/verge", QJsonDocument(QJsonObject{{"dir", dir}}), this, [this](const Reply &r) {
        if (!r.ok()) {
            if (r.code == QLatin1String("revision_conflict")) refreshAll();
            emit importFinished({}, errtext::forCode(r.code, r.message));
            return;
        }
        const auto s = api::ImportSummary::fromJson(r.json().object());
        emit importFinished({{"profiles", s.profiles},
                             {"enhancements", s.enhancements},
                             {"active", s.active},
                             {"skipped", s.skipped}},
                            {});
        refreshProfiles();
    });
}

void Backend::copyText(const QString &text, const QString &what) {
    QGuiApplication::clipboard()->setText(text);
    emit toast(what.isEmpty() ? QStringLiteral("已复制") : QStringLiteral("已复制%1").arg(what), false);
}

void Backend::restoreNetwork(std::function<void()> done) {
    // Two writes without If-Match: quitting must not fail on a revision race. `done` runs once both answered:
    // turning TUN off is a full Apply (2 to 3 s), and stopping the daemon before it answers cut that Apply short
    // (issue #174). The cap only keeps a hung daemon from holding the quit.
    auto remaining = std::make_shared<int>(2);
    auto fired = std::make_shared<bool>(false);
    auto finish = [done, fired] {
        if (*fired) return;
        *fired = true;
        done();
    };
    auto one = [remaining, finish](const Reply &) {
        if (--*remaining == 0) finish();
    };
    m_api->sendJson("PUT", "/system-proxy", QJsonDocument(QJsonObject{{"enabled", false}}), this, one, false);
    m_api->sendJson("PUT", "/tun", QJsonDocument(QJsonObject{{"enabled", false}}), this, one, false);
    QTimer::singleShot(kRestoreNetworkCapMs, this, finish);
}

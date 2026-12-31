#include "core/server_relay.h"

#include <QJsonArray>
#include <QJsonDocument>

#include "api/api_client.h"
#include "core/error_text.h"
#include "models/relay_rows.h"

using api::ApiClient;
using api::Reply;

/**
 * 中转页的代理服务与共享入口走服务端路由, 局域网开关先在本地拒绝再确认, 复制的凭据取自分享导出
 * .agents/notes/implemented/feature/2026-12-20-client-relay-page.md
 */
ServerRelay::ServerRelay(ApiClient *main, QObject *parent)
    : QObject(parent),
      m_main(main),
      m_api(new ApiClient(this)),
      m_pub(new ApiClient(this)),
      m_services(new KeyedRowModel({"id", "name", "kind", "kindText", "target", "address", "lan", "lanNote", "auth",
                                    "shared", "dockerFor", "hasShare", "enabled", "username", "lastUsed", "lastUsedTone",
                                    "lastUsedTip", "usageKnown", "lastUsedSort", "neverUsed", "trackedDays"},
                                   this)) {
    m_api->setPrefix(QStringLiteral("/api/v1"));
    m_pub->setPrefix(QString());
}

void ServerRelay::sync() {
    m_api->followServer(*m_main);
    // /sub/<token> carries its credential in the path; the local token never goes to a remote host
    m_pub->setBaseUrl(m_main->serverPublicBase());
    m_pub->setToken(m_main->serverRemote() ? QByteArray() : m_main->token());
}

void ServerRelay::begin() {
    if (m_pending++ == 0) {
        emit loadingChanged();
    }
}

void ServerRelay::end() {
    if (--m_pending == 0) {
        emit loadingChanged();
    }
}

void ServerRelay::setError(const QString &e) {
    if (e == m_error) return;
    m_error = e;
    emit errorChanged();
}

void ServerRelay::refresh() {
    sync();
    setError({});
    loadUsage();
    begin();
    m_api->get(QStringLiteral("/settings"), this, [this](const Reply &s) {
        if (s.ok()) applySettings(s.json().object());
        m_api->get(QStringLiteral("/proxy-groups"), this, [this](const Reply &g) {
            const QJsonArray groups = g.json().object().value("items").toArray();
            m_api->get(QStringLiteral("/listeners"), this, [this, groups](const Reply &r) {
                end();
                if (!r.ok()) return setError(errtext::forCode(r.code, r.message));
                const QJsonArray items = r.json().object().value("items").toArray();
                m_uris.clear();
                applyListeners(items, groups, {});
                bool pinned = false;
                for (const auto &v : items) pinned = pinned || !v.toObject().value("node_id").toString().isEmpty();
                if (pinned) {
                    m_api->get(QStringLiteral("/nodes"), this, [this, items, groups](const Reply &n) {
                        if (n.ok()) applyListeners(items, groups, n.json().object().value("items").toArray());
                    });
                }
                // the shared inbound tells members apart by username; it is only in the share export
                for (const auto &v : items) {
                    const QJsonObject l = v.toObject();
                    if (!relayrows::listed(l) || l.value("shared_inbound").toString().isEmpty()) continue;
                    withUri(l.value("id").toString(), l.value("share_path").toString(), [](const QUrl &) {});
                }
            });
        });
    });
}

void ServerRelay::applySettings(const QJsonObject &settings) {
    m_settings = settings;
    m_shared = relayrows::sharedState(settings);
    emit stateChanged();
    rebuild();
}

void ServerRelay::applyListeners(const QJsonArray &items, const QJsonArray &groups, const QJsonArray &nodes) {
    m_listeners = items;
    m_groupNames.clear();
    for (const auto &v : groups) m_groupNames.insert(v.toObject().value("id").toString(), v.toObject().value("name").toString());
    if (!nodes.isEmpty()) {
        m_nodeNames.clear();
        for (const auto &v : nodes) m_nodeNames.insert(v.toObject().value("id").toString(), v.toObject().value("display_name").toString());
    }
    rebuild();
}

void ServerRelay::rebuild() {
    m_raw.clear();
    QList<QVariantMap> rows;
    m_lanCount = m_totalCount = m_neverCount = m_idle30Count = m_sharedShown = 0;
    const QString sharedBind = m_shared.value("bind").toString();
    const relayusage::Filter filter = m_usageLoaded ? relayusage::filterOf(m_idleFilter) : relayusage::Filter::All;
    for (const auto &v : std::as_const(m_listeners)) {
        const QJsonObject l = v.toObject();
        if (!relayrows::listed(l)) continue;
        const QString id = l.value("id").toString();
        m_raw.insert(id, l);
        ++m_totalCount;
        QVariantMap row = relayrows::serviceRow(l, m_groupNames, m_nodeNames, sharedBind);
        const QUrl uri = m_uris.value(id);
        if (!uri.isEmpty()) row.insert("username", uri.userName());
        if (row.value("lan").toBool() && !row.value("shared").toBool()) ++m_lanCount;
        const auto usage = m_usage.constFind(id);
        const bool known = m_usageLoaded && usage != m_usage.cend();
        row.insert(known ? relayusage::fields(*usage, m_usageAt) : relayusage::unknownFields());
        if (known) {
            m_neverCount += relayusage::matches(*usage, relayusage::Filter::Never, m_usageAt);
            m_idle30Count += relayusage::matches(*usage, relayusage::Filter::Idle30, m_usageAt);
        }
        if (filter != relayusage::Filter::All && !(known && relayusage::matches(*usage, filter, m_usageAt))) continue;
        m_sharedShown += row.value("shared").toBool();
        rows << row;
    }
    // shared members first (one port, told apart by username), then dedicated ports in port order; or by last use
    std::stable_sort(rows.begin(), rows.end(), [this](const QVariantMap &a, const QVariantMap &b) {
        if (a.value("shared").toBool() != b.value("shared").toBool()) return a.value("shared").toBool();
        if (m_useSort.isEmpty()) return false;
        const qint64 x = a.value("lastUsedSort").toLongLong(), y = b.value("lastUsedSort").toLongLong();
        return m_useSort == QLatin1String("idle") ? x > y : x < y;
    });
    m_services->replace(rows);
    emit stateChanged();
}

/*
中转页「最近使用」只读本机守护进程; 筛选与守护进程复核同一条规则, 删除一次请求整批复核
.agents/notes/implemented/feature/2027-01-01-listener-used-by.md
*/
void ServerRelay::loadUsage() {
    if (m_main->serverRemote()) {
        if (m_usageLoaded) applyUsage({}, {});
        m_usageLoaded = false;
        return;
    }
    m_main->get(QStringLiteral("/listeners/usage"), this, [this](const Reply &r) {
        if (!r.ok()) {  // an older daemon without §3.10.2: no column, no filter
            m_usageLoaded = false;
            m_idleFilter.clear();
            rebuild();
            return;
        }
        m_usageLoaded = true;
        applyUsage(relayusage::parse(r.body), QDateTime::currentDateTimeUtc());
    });
}

void ServerRelay::applyUsage(const relayusage::Entries &usage, const QDateTime &now) {
    m_usage = usage;
    m_usageAt = now;
    m_usageLoaded = now.isValid();
    rebuild();
}

void ServerRelay::setIdleFilter(const QString &f) {
    const QString next = relayusage::filterOf(f) == relayusage::Filter::All ? QString() : f;
    if (next == m_idleFilter) return;
    m_idleFilter = next;
    rebuild();
}

void ServerRelay::setUseSort(const QString &s) {
    if (s == m_useSort) return;
    m_useSort = s;
    rebuild();
}

QStringList ServerRelay::filteredIds() const {
    if (relayusage::filterOf(m_idleFilter) == relayusage::Filter::All) return {};
    QStringList ids;
    for (const QVariantMap &row : m_services->rows()) ids << row.value("id").toString();
    return ids;
}

QString ServerRelay::deleteFilteredText() const {
    QStringList names, young;
    for (const QVariantMap &row : m_services->rows()) {
        names << row.value("name").toString();
        if (row.value("trackedDays").toInt() < 7) young << row.value("name").toString();
    }
    return relayusage::confirmText(relayusage::filterOf(m_idleFilter), names, young);
}

void ServerRelay::deleteFiltered() {
    const QStringList ids = filteredIds();
    if (ids.isEmpty() || m_deleting || m_main->serverRemote()) return;
    m_deleting = true;
    emit stateChanged();
    const QJsonObject body{{"ids", QJsonArray::fromStringList(ids)},
                           {"idle_days", relayusage::idleDays(relayusage::filterOf(m_idleFilter))}};
    m_main->sendJson("POST", QStringLiteral("/listeners/unused/delete"), QJsonDocument(body), this,
                     [this](const Reply &r) {
                         m_deleting = false;
                         if (!r.ok()) {
                             emit result(errtext::forCode(r.code, r.message), true);
                         } else {
                             const int n = int(r.json().object().value("items").toArray().size());
                             emit result(QStringLiteral("已删除 %1 个闲置代理服务").arg(n), false);
                             m_idleFilter.clear();
                         }
                         refresh();
                     },
                     false);
}

void ServerRelay::applyShare(const QString &id, const QString &exportText) {
    const QUrl uri = relayrows::shareUri(exportText, m_raw.value(id).value("kind").toString());
    if (uri.isEmpty()) return;
    m_uris.insert(id, uri);
    m_services->patch(id, {{"username", uri.userName()}});
}

void ServerRelay::withUri(const QString &id, const QString &sharePath, std::function<void(const QUrl &)> then) {
    if (m_uris.contains(id) || sharePath.isEmpty()) return then(m_uris.value(id));
    sync();
    m_pub->get(sharePath + QStringLiteral("?format=uri"), this, [this, id, then](const Reply &r) {
        if (r.ok()) applyShare(id, QString::fromUtf8(r.body));
        then(m_uris.value(id));
    });
}

QString ServerRelay::lanRisk(const QString &id) const {
    const QJsonObject l = m_raw.value(id);
    if (!relayrows::lanRefusal(l, true).isEmpty()) return {};
    return relayrows::lanRisk(relayrows::hostPort(QStringLiteral("0.0.0.0"), l.value("port").toInt()),
                              l.value("auth_configured").toBool());
}

QString ServerRelay::sharedLanRisk() const {
    return relayrows::lanRisk(relayrows::hostPort(QStringLiteral("0.0.0.0"), m_shared.value("port").toInt()), true) +
           QStringLiteral(" 每个成员都用自己的用户名和密码。");
}

void ServerRelay::setLan(const QString &id, bool lan) {
    const QJsonObject l = m_raw.value(id);
    if (l.isEmpty()) return;
    const QString refusal = relayrows::lanRefusal(l, lan);
    if (!refusal.isEmpty()) {
        m_services->patch(id, {{"lan", !lan}});  // put the switch back
        emit result(refusal, true);
        return;
    }
    sync();
    m_services->patch(id, {{"lan", lan}});
    m_api->sendJson("PUT", QStringLiteral("/listeners/%1").arg(ApiClient::seg(id)), QJsonDocument(relayrows::bindBody(l, lan)),
                    this,
                    [this, lan](const Reply &r) {
                        if (!r.ok()) {
                            setError(errtext::forCode(r.code, r.message));
                        } else {
                            emit result(lan ? QStringLiteral("已开放到局域网") : QStringLiteral("已改回只监听本机"), false);
                        }
                        refresh();
                    },
                    false);
}

void ServerRelay::setSharedLan(bool lan) {
    if (m_settings.isEmpty()) return;
    sync();
    m_shared.insert("lan", lan);
    emit stateChanged();
    m_api->sendJson("PUT", QStringLiteral("/settings"), QJsonDocument(relayrows::sharedBindBody(m_settings, lan)), this,
                    [this, lan](const Reply &r) {
                        if (!r.ok()) {
                            setError(errtext::forCode(r.code, r.message));
                        } else {
                            emit result(lan ? QStringLiteral("共享入口已开放到局域网") : QStringLiteral("共享入口只监听本机"), false);
                        }
                        refresh();
                    },
                    false);
}

void ServerRelay::copyExport(const QString &id) {
    const QJsonObject l = m_raw.value(id);
    if (l.isEmpty()) return;
    const QString address = relayrows::dialAddress(l, m_shared.value("bind").toString(), m_shared.value("port").toInt());
    withUri(id, l.value("share_path").toString(), [this, l, address](const QUrl &uri) {
        if (l.value("auth_configured").toBool() && uri.isEmpty()) {
            emit result(QStringLiteral("读不到这个服务的认证信息, 没有复制"), true);
            return;
        }
        emit copy(relayrows::exportCommand(l.value("kind").toString(), address, uri), QStringLiteral("终端代理命令"));
    });
}

void ServerRelay::copyUri(const QString &id) {
    const QJsonObject l = m_raw.value(id);
    withUri(id, l.value("share_path").toString(), [this](const QUrl &uri) {
        if (uri.isEmpty()) {
            emit result(QStringLiteral("这个服务没有分享导出"), true);
            return;
        }
        emit copy(uri.toString(QUrl::FullyEncoded), QStringLiteral("连接 URL"));
    });
}

void ServerRelay::copyClash(const QString &id) {
    const QString path = m_raw.value(id).value("share_path").toString();
    if (path.isEmpty()) {
        emit result(QStringLiteral("这个服务没有分享令牌"), true);
        return;
    }
    emit copy(m_main->baseUrl() + path + QStringLiteral("?format=clash"), QStringLiteral("Clash 订阅链接"));
}

void ServerRelay::applyDocker(const QString &id, const QJsonObject &a) {
    const QString state = a.value("state").toString();
    if (state == QLatin1String("needs_entry") && a.contains("plan")) {
        m_plans.insert(id, a.value("plan").toObject());
        emit dockerPlan(id, relayrows::dockerText(a));
        return;
    }
    if (state != QLatin1String("ready")) {
        emit result(relayrows::dockerText(a), true);
        return;
    }
    const QJsonObject entry = a.value("entry").toObject();
    const QString entryId = entry.value("listener_id").toString();
    m_uris.remove(entryId);
    withUri(entryId, entry.value("share_path").toString(), [this, a, entry](const QUrl &uri) {
        if (uri.isEmpty() && !entry.value("share_path").toString().isEmpty()) {
            emit result(QStringLiteral("读不到 Docker 入口的认证信息, 没有复制"), true);
            return;
        }
        emit copy(relayrows::dockerUrl(a, uri), QStringLiteral("Docker 访问地址"));
    });
}

void ServerRelay::copyDocker(const QString &id) {
    sync();
    m_api->get(QStringLiteral("/listeners/%1/docker-access").arg(ApiClient::seg(id)), this, [this, id](const Reply &r) {
        if (!r.ok()) {
            emit result(errtext::forCode(r.code, r.message), true);
            return;
        }
        applyDocker(id, r.json().object());
    });
}

void ServerRelay::createDocker(const QString &id) {
    const QJsonObject plan = m_plans.take(id);
    if (plan.isEmpty()) return;
    sync();
    const QJsonObject body{{"plan_id", plan.value("id")}, {"confirm", true}};
    m_api->sendJson("POST", QStringLiteral("/listeners/%1/docker-access").arg(ApiClient::seg(id)), QJsonDocument(body), this,
                    [this, id](const Reply &r) {
                        if (!r.ok()) {
                            emit result(errtext::forCode(r.code, r.message), true);
                            return;
                        }
                        refresh();
                        applyDocker(id, r.json().object());
                    },
                    false);
}

void ServerRelay::rotateShare(const QString &id) {
    sync();
    m_api->sendJson("POST", QStringLiteral("/listeners/%1/rotate-share").arg(ApiClient::seg(id)), QJsonDocument(QJsonObject{}),
                    this,
                    [this](const Reply &r) {
                        emit result(r.ok() ? QStringLiteral("分享令牌已重置, 旧的订阅链接失效")
                                           : errtext::forCode(r.code, r.message),
                                    !r.ok());
                        refresh();
                    },
                    false);
}

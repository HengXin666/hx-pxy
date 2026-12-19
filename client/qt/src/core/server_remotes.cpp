#include "core/server_remotes.h"

#include <QDateTime>
#include <QJsonDocument>
#include <QTimer>

#include "api/api_client.h"
#include "core/error_text.h"
#include "models/remote_rows.h"

using api::ApiClient;
using api::Reply;

/**
 * 服务器页: 远程登记与目标切换, API Key 只经过请求体, 行里只有掩码
 * .agents/notes/implemented/feature/2026-12-20-remote-servers.md
 */
ServerRemotes::ServerRemotes(ApiClient *main, QObject *parent)
    : QObject(parent),
      m_main(main),
      m_api(new ApiClient(this)),
      m_rows(new KeyedRowModel({"id", "name", "transport", "transportText", "address", "keyMasked", "status",
                                "statusText", "version", "dataplaneText", "todayText", "current", "features",
                                "publicBase", "testing", "updating", "updateText"},
                               this)) {
    m_api->setPrefix(QStringLiteral("/api/v1"));
}

void ServerRemotes::sync() {
    m_api->setBaseUrl(m_main->baseUrl());
    m_api->setToken(m_main->token());
}

void ServerRemotes::begin() {
    if (m_pending++ == 0) {
        emit loadingChanged();
    }
}

void ServerRemotes::end() {
    if (--m_pending == 0) {
        emit loadingChanged();
    }
}

void ServerRemotes::setError(const QString &e) {
    if (e == m_error) return;
    m_error = e;
    emit errorChanged();
}

bool ServerRemotes::has(const QString &feature) const {
    const QStringList list = features();
    return list.isEmpty() || list.contains(feature);
}

void ServerRemotes::refresh() {
    sync();
    setError({});
    begin();
    m_api->get(QStringLiteral("/system/info"), this, [this](const Reply &r) {
        if (r.ok()) applyLocalInfo(r.json().object());
    });
    m_api->get(QStringLiteral("/remotes"), this, [this](const Reply &r) {
        end();
        if (r.status == 404) return setError(QStringLiteral("守护进程版本过旧, 还没有远程服务器管理 (/api/v1/remotes)"));
        if (!r.ok()) return setError(errtext::forCode(r.code, r.message));
        applyRemotes(r.json().object().value("items").toArray());
        for (const auto &v : std::as_const(m_items)) test(v.toObject().value("id").toString());
    });
}

void ServerRemotes::applyLocalInfo(const QJsonObject &info) {
    QStringList list;
    for (const auto &f : info.value("features").toArray()) list << f.toString();
    if (list == m_localFeatures) return;
    m_localFeatures = list;
    if (!remote()) emit targetChanged();
}

void ServerRemotes::applyRemotes(const QJsonArray &items) {
    m_items = items;
    QHash<QString, QJsonObject> kept;
    bool targetListed = false;
    for (const auto &v : items) {
        const QString id = v.toObject().value("id").toString();
        if (m_tests.contains(id)) kept.insert(id, m_tests.value(id));
        targetListed = targetListed || id == m_targetId;
    }
    m_tests = kept;
    rebuild();
    if (remote() && !targetListed) switchLocal();  // deleted elsewhere (Web console)
}

void ServerRemotes::rebuild() {
    QList<QVariantMap> rows;
    for (const auto &v : std::as_const(m_items)) {
        QJsonObject item = v.toObject();
        const QString id = item.value("id").toString();
        if (m_tests.contains(id)) item.insert("last_test", m_tests.value(id));
        QVariantMap row = remoterows::row(item, m_targetId);
        row.insert("testing", m_testing.contains(id));
        const Update update = m_updates.value(id);
        row.insert("updating", m_updates.contains(id) && update.running);
        row.insert("updateText", update.text);
        rows << row;
    }
    m_rows->replace(rows);
}

void ServerRemotes::applyTest(const QString &id, const QJsonObject &result) {
    m_tests.insert(id, result);
    rebuild();
}

void ServerRemotes::testThen(const QString &id, std::function<void(bool)> then) {
    sync();
    m_testing.insert(id);
    m_rows->patch(id, {{"testing", true}});
    m_api->sendJson("POST", QStringLiteral("/remotes/%1/test").arg(ApiClient::seg(id)), QJsonDocument(QJsonObject{}), this,
                    [this, id, then](const Reply &r) {
                        m_testing.remove(id);
                        m_rows->patch(id, {{"testing", false}});
                        if (!r.ok()) {
                            // the request itself failed (daemon gone, transfer timeout): a failed result to show
                            applyTest(id, QJsonObject{{"ok", false}, {"code", r.code == QLatin1String("network") ? "unreachable" : r.code},
                                                      {"message", r.message}});
                            if (then) then(false);
                            return;
                        }
                        const QJsonObject result = r.json().object();
                        applyTest(id, result);
                        if (then) then(result.value("ok").toBool());
                    },
                    false);
}

void ServerRemotes::test(const QString &id) { testThen(id, {}); }

QString ServerRemotes::formError(const QVariantMap &form) const { return remoterows::formError(form); }

void ServerRemotes::add(const QVariantMap &form) {
    if (const QString e = remoterows::formError(form); !e.isEmpty()) {
        emit added(false, e);
        return;
    }
    sync();
    m_api->sendJson("POST", QStringLiteral("/remotes"), QJsonDocument(remoterows::createBody(form)), this,
                    [this](const Reply &r) {
                        if (!r.ok()) {
                            emit added(false, r.code == QLatin1String("conflict") ? QStringLiteral("已有同名的服务器")
                                                                                  : errtext::forCode(r.code, r.message));
                            return;
                        }
                        const QJsonObject created = r.json().object();
                        QJsonArray items = m_items;
                        items.append(created);
                        applyRemotes(items);
                        emit added(true, {});
                        test(created.value("id").toString());
                    },
                    false);
}

void ServerRemotes::remove(const QString &id) {
    if (id == m_targetId) switchLocal();
    sync();
    m_api->del(QStringLiteral("/remotes/%1").arg(ApiClient::seg(id)), this,
               [this, id](const Reply &r) {
                   if (!r.ok() && r.status != 404) {
                       emit result(errtext::forCode(r.code, r.message), true);
                       return;
                   }
                   QJsonArray items;
                   for (const auto &v : std::as_const(m_items)) {
                       if (v.toObject().value("id").toString() != id) items.append(v);
                   }
                   applyRemotes(items);
                   emit result(QStringLiteral("已删除"), false);
               },
               false);
}

void ServerRemotes::switchTo(const QString &id) {
    testThen(id, [this, id](bool ok) {
        if (!ok || !useRemote(id)) {
            const int row = m_rows->rowOf(id);
            emit result(QStringLiteral("无法切换: ") + (row >= 0 ? m_rows->at(row).value("statusText").toString() : QStringLiteral("服务器不存在")), true);
            return;
        }
        emit result(QStringLiteral("正在管理 ") + m_targetName, false);
    });
}

bool ServerRemotes::useRemote(const QString &id) {
    const int row = m_rows->rowOf(id);
    if (row < 0 || m_rows->at(row).value("status").toString() != QLatin1String("ok")) return false;
    const QVariantMap &r = m_rows->at(row);
    m_targetId = id;
    m_targetName = r.value("name").toString();
    m_targetVersion = r.value("version").toString();
    m_targetFeatures = r.value("features").toStringList();
    m_main->setServerTarget(id, r.value("publicBase").toString());
    rebuild();
    emit targetChanged();
    return true;
}

void ServerRemotes::switchLocal() {
    if (!remote()) return;
    m_targetId.clear();
    m_targetName.clear();
    m_targetVersion.clear();
    m_targetFeatures.clear();
    m_main->setServerTarget({}, {});
    rebuild();
    emit targetChanged();
}

void ServerRemotes::update(const QString &id) {
    const int row = m_rows->rowOf(id);
    if (row < 0 || (m_updates.contains(id) && m_updates.value(id).running)) return;
    sync();
    Update update;
    update.before = m_rows->at(row).value("version").toString();
    update.text = QStringLiteral("正在请求更新…");
    m_updates.insert(id, update);
    rebuild();
    m_api->sendJson("POST", QStringLiteral("/remotes/%1/api/system/update").arg(ApiClient::seg(id)), QJsonDocument(QJsonObject{}), this,
                    [this, id](const Reply &r) {
                        if (!r.ok()) {
                            const QString why = r.code == QLatin1String("update_unavailable")
                                                    ? QStringLiteral("远程无法自动更新: ") + r.message
                                                    : errtext::forCode(r.code, r.message);
                            return endUpdate(id, why, true);
                        }
                        Update &u = m_updates[id];
                        u.deadline = QDateTime::currentMSecsSinceEpoch() + m_updateTimeoutMs;
                        u.text = QStringLiteral("已开始更新, 等待 hx-pxyd 重启 (当前 %1)…").arg(u.before.isEmpty() ? QStringLiteral("—") : u.before);
                        rebuild();
                        QTimer::singleShot(m_updatePollMs, this, [this, id] { pollUpdate(id); });
                    },
                    false);
}

void ServerRemotes::pollUpdate(const QString &id) {
    if (!m_updates.contains(id) || !m_updates.value(id).running) return;
    testThen(id, [this, id](bool ok) {
        if (!m_updates.contains(id)) return;
        const Update u = m_updates.value(id);
        const int row = m_rows->rowOf(id);
        const QString now = row >= 0 ? m_rows->at(row).value("version").toString() : QString();
        if (ok && !now.isEmpty() && now != u.before) {
            if (id == m_targetId && m_targetVersion != now) {
                m_targetVersion = now;
                emit targetChanged();
            }
            return endUpdate(id, QStringLiteral("已更新 %1 → %2").arg(u.before.isEmpty() ? QStringLiteral("—") : u.before, now), false);
        }
        if (QDateTime::currentMSecsSinceEpoch() > u.deadline)
            return endUpdate(id, QStringLiteral("更新超时: 版本仍为 %1; 在服务器上查看 journalctl -u hx-pxy-update").arg(u.before), true);
        QTimer::singleShot(m_updatePollMs, this, [this, id] { pollUpdate(id); });
    });
}

void ServerRemotes::endUpdate(const QString &id, const QString &text, bool error) {
    Update &u = m_updates[id];
    u.running = false;
    u.text = text;
    rebuild();
    emit result(text, error);
}

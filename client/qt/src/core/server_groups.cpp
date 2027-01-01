#include "core/server_groups.h"

#include <QJsonArray>
#include <QJsonDocument>

#include "api/api_client.h"
#include "core/error_text.h"
#include "models/group_model.h"

using api::ApiClient;
using api::Reply;

/**
 * 出口页与住宅 tab 走服务端路由, 行由纯函数生成, 与配置重名先在本地提示
 * .agents/notes/implemented/feature/2026-12-20-client-exit-page.md
 */
ServerGroups::ServerGroups(ApiClient *main, const GroupModel *running, QObject *parent)
    : QObject(parent),
      m_main(main),
      m_api(new ApiClient(this)),
      m_running(running),
      m_groups(new KeyedRowModel({"id", "name", "type", "typeText", "strategy", "strategyText", "enabled", "selectable",
                                  "sourceText", "parallelText", "chainText", "checkText", "expanded", "members",
                                  "memberCount", "now", "nowLabel", "usersText", "userCount"},
                                 this)) {
    m_api->setPrefix(QStringLiteral("/api/v1"));
}

void ServerGroups::sync() { m_api->followServer(*m_main); }

void ServerGroups::setError(const QString &e) {
    if (e == m_error) return;
    m_error = e;
    emit errorChanged();
}

void ServerGroups::begin() {
    if (m_pending++ == 0) {
        emit loadingChanged();
    }
}

void ServerGroups::end() {
    if (--m_pending == 0) {
        emit loadingChanged();
    }
}

void ServerGroups::refresh() {
    sync();
    begin();
    begin();
    m_api->get(QStringLiteral("/subscriptions?limit=500"), this, [this](const Reply &r) {
        end();
        if (r.ok()) applySubscriptions(r.json().object().value("items").toArray());
    });
    m_api->get(QStringLiteral("/nodes?view=summary&limit=1000"), this, [this](const Reply &r) {
        if (r.ok()) applyNodes(r.json().object().value("items").toArray());
        m_api->get(QStringLiteral("/proxy-groups"), this, [this](const Reply &g) {
            end();
            if (!g.ok()) return setError(errtext::forCode(g.code, g.message));
            setError({});
            applyGroups(g.json().object().value("items").toArray());
            for (const auto &id : std::as_const(m_expanded)) loadMembers(id);
        });
    });
    loadUsers();
}

/*
出口组谁在用: 监听器列表来自当前服务器, 使用者只有本机守护进程记 (远程服务器只列入口)
.agents/notes/implemented/feature/2027-01-01-egress-consumers.md
*/
void ServerGroups::loadUsers() {
    m_api->get(QStringLiteral("/listeners"), this, [this](const Reply &r) {
        if (!r.ok()) return;
        const QJsonArray listeners = r.json().object().value("items").toArray();
        if (m_main->serverRemote()) return applyUsers(listeners, {}, false);
        m_main->get(QStringLiteral("/listeners/usage"), this, [this, listeners](const Reply &u) {
            applyUsers(listeners, u.ok() ? relayusage::parse(u.body) : relayusage::Entries{}, u.ok());
        });
    });
}

void ServerGroups::applyUsers(const QJsonArray &listeners, const relayusage::Entries &usage, bool known) {
    m_listeners = listeners;
    m_usage = usage;
    m_usageKnown = known;
    QStringList ids;
    for (const auto &row : m_groups->rows()) ids << row.value("id").toString();
    for (const auto &id : std::as_const(ids)) {
        m_groups->patch(id, exitrows::usersPatch(id, m_listeners, m_usage, m_usageKnown));
    }
}

void ServerGroups::applySubscriptions(const QJsonArray &items) {
    m_subNames.clear();
    m_subscriptions.clear();
    for (const auto &v : items) {
        const QJsonObject o = v.toObject();
        m_subNames.insert(o.value("id").toString(), o.value("name").toString());
        if (o.value("enabled").toBool())
            m_subscriptions << QVariantMap{{"id", o.value("id").toString()}, {"name", o.value("name").toString()}};
    }
    emit choicesChanged();
}

void ServerGroups::applyGroups(const QJsonArray &items) {
    m_raw.clear();
    m_groupNames.clear();
    for (const auto &v : items) {
        const QJsonObject g = v.toObject();
        m_raw.insert(g.value("id").toString(), g);
        m_groupNames.insert(g.value("id").toString(), g.value("name").toString());
    }
    QList<QVariantMap> rows;
    for (const auto &v : items) {
        QVariantMap row = exitrows::groupRow(v.toObject(), m_subNames, m_groupNames);
        row.insert("expanded", m_expanded.contains(row.value("id").toString()));
        if (!m_listeners.isEmpty())
            row.insert(exitrows::usersPatch(row.value("id").toString(), m_listeners, m_usage, m_usageKnown));
        rows << row;
    }
    m_groups->replace(rows);
    emit choicesChanged();
}

QVariantList ServerGroups::groupChoices() const {
    QVariantList out;
    for (const auto &row : m_groups->rows())
        if (row.value("enabled").toBool()) out << QVariantMap{{"id", row.value("id")}, {"name", row.value("name")}};
    return out;
}

void ServerGroups::setExpanded(const QString &id, bool on) {
    if (on) m_expanded.insert(id);
    else m_expanded.remove(id);
    m_groups->patch(id, {{"expanded", on}});
    if (on) loadMembers(id);
}

void ServerGroups::loadMembers(const QString &id) {
    sync();
    m_api->get(QStringLiteral("/proxy-groups/%1/members").arg(ApiClient::seg(id)), this, [this, id](const Reply &r) {
        if (!r.ok()) return setError(errtext::forCode(r.code, r.message));
        applyMembers(id, r.json().object());
    });
}

void ServerGroups::applyMembers(const QString &id, const QJsonObject &view) {
    m_groups->patch(id, exitrows::membersPatch(view, m_labels));
}

void ServerGroups::select(const QString &id, const QString &member) {
    sync();
    m_api->sendJson("PUT", QStringLiteral("/proxy-groups/%1/selection").arg(ApiClient::seg(id)),
                    QJsonDocument(QJsonObject{{"proxy", member}}), this,
                    [this, id](const Reply &r) {
                        if (!r.ok()) setError(errtext::forCode(r.code, r.message));
                        loadMembers(id);
                    },
                    false);
}

QString ServerGroups::saveError(const QString &code, const QString &message, const QString &name) {
    if (code == QLatin1String("name_conflict"))
        return QStringLiteral("「%1」与当前配置里的组或节点重名, 数据面保持上一版; 换一个名字").arg(name);
    return errtext::forCode(code, message);
}

void ServerGroups::create(const QVariantMap &form) {
    const QJsonObject body = exitrows::createBody(form);
    const QString name = body.value("name").toString();
    if (name.isEmpty()) {
        emit saved(false, tr("名称必填"), QStringLiteral("invalid_request"));
        return;
    }
    if (profileClash(name)) {
        emit saved(false, saveError(QStringLiteral("name_conflict"), {}, name), QStringLiteral("name_conflict"));
        return;
    }
    sync();
    m_api->sendJson("POST", QStringLiteral("/proxy-groups"), QJsonDocument(body), this,
                    [this, name](const Reply &r) {
                        if (!r.ok()) {
                            emit saved(false, saveError(r.code, r.message, name), r.code);
                            return;
                        }
                        emit saved(true, {}, {});
                        refresh();
                    },
                    false);
}

void ServerGroups::setEnabled(const QString &id, bool on) {
    if (!m_raw.contains(id)) return;
    sync();
    const QString name = m_raw.value(id).value("name").toString();
    m_api->sendJson("PUT", QStringLiteral("/proxy-groups/%1").arg(ApiClient::seg(id)),
                    QJsonDocument(exitrows::enabledBody(m_raw.value(id), on)), this,
                    [this, name](const Reply &r) {
                        if (!r.ok()) setError(saveError(r.code, r.message, name));
                        refresh();
                    },
                    false);
}

void ServerGroups::remove(const QString &id) {
    if (!m_raw.contains(id)) return;
    sync();
    const int version = m_raw.value(id).value("version").toInt();
    m_api->del(QStringLiteral("/proxy-groups/%1?version=%2").arg(ApiClient::seg(id)).arg(version), this,
               [this](const Reply &r) {
                   if (!r.ok()) setError(errtext::forCode(r.code, r.message));
                   refresh();
               },
               false);
}

bool ServerGroups::profileClash(const QString &name) const {
    // the running profile is this machine's; a remote server has no client layer to clash with
    if (!m_running || m_main->serverRemote()) return false;
    QStringList running;
    for (const auto &g : m_running->all()) {
        running << g.name;
        for (const auto &n : g.all) running << n.name;
    }
    QStringList own;
    for (const auto &g : std::as_const(m_raw)) own << g.value("name").toString();
    return exitrows::clashesWithProfile(name, running, own);
}

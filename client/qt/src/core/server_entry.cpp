#include "core/server_entry.h"

#include <QJsonDocument>

#include "api/api_client.h"
#include "core/error_text.h"
#include "models/relay_rows.h"

using api::ApiClient;
using api::Reply;

/**
 * 统一入口的租户与槽位: 换槽位就是释放绑定, 重置密码同时换掉订阅令牌, 新密码只显示一次
 * .agents/notes/implemented/feature/2026-12-20-client-relay-page.md
 */
ServerEntry::ServerEntry(ApiClient *main, QObject *parent)
    : QObject(parent),
      m_main(main),
      m_api(new ApiClient(this)),
      m_tenants(new KeyedRowModel({"id", "name", "note", "poolsText", "usageText", "totalText", "enabled"}, this)),
      m_slots(new KeyedRowModel({"id", "tenant", "tenantName", "slot", "node", "rebinds", "expires"}, this)) {
    m_api->setPrefix(QStringLiteral("/api/v1"));
}

void ServerEntry::sync() { m_api->followServer(*m_main); }

void ServerEntry::begin() {
    if (m_pending++ == 0) {
        emit loadingChanged();
    }
}

void ServerEntry::end() {
    if (--m_pending == 0) {
        emit loadingChanged();
    }
}

void ServerEntry::setError(const QString &e) {
    if (e == m_error) return;
    m_error = e;
    emit errorChanged();
}

QString ServerEntry::statusText() const {
    if (!m_available) return QStringLiteral("这个守护进程没有启用统一入口");
    const QJsonObject c = m_status.value("connections").toObject();
    const QJsonObject pools = m_status.value("pools").toObject();
    return QStringLiteral("%1 · 订阅节点 %2 · 订阅住宅 %3 · 真住宅 %4 · 活跃连接 %5")
        .arg(listen().isEmpty() ? QStringLiteral("未开启") : listen())
        .arg(pools.value("sub").toInt())
        .arg(pools.value("subresi").toInt())
        .arg(pools.value("resi").toInt())
        .arg(c.value("active").toInt());
}

QString ServerEntry::problem() const {
    if (!m_status.value("listen_error").toString().isEmpty())
        return QStringLiteral("入口监听失败: %1; 用 HX_PXY_ENTRY_LISTEN 换地址后重启守护进程").arg(m_status.value("listen_error").toString());
    if (!m_status.value("hub_error").toString().isEmpty())
        return QStringLiteral("数据面 hub 未启用, 订阅与代理组不可达: %1; 用 HX_PXY_ENTRY_HUB_PORT 换端口后重启").arg(m_status.value("hub_error").toString());
    return {};
}

void ServerEntry::refresh() {
    sync();
    setError({});
    begin();
    m_api->get(QStringLiteral("/entry"), this, [this](const Reply &r) {
        end();
        if (!r.ok() && r.status != 404) return setError(errtext::forCode(r.code, r.message));
        applyStatus(r.status, r.json().object());
        if (!m_available) return;
        begin();
        m_api->get(QStringLiteral("/entry/tenants"), this, [this](const Reply &t) {
            end();
            if (!t.ok()) return setError(errtext::forCode(t.code, t.message));
            applyTenants(t.json().object().value("items").toArray());
            begin();
            m_api->get(QStringLiteral("/entry/slots"), this, [this](const Reply &s) {
                end();
                if (!s.ok()) return setError(errtext::forCode(s.code, s.message));
                applySlots(s.json().object());
            });
        });
    });
}

void ServerEntry::applyStatus(int httpStatus, const QJsonObject &status) {
    m_available = httpStatus != 404;
    m_status = m_available ? status : QJsonObject{};
    if (!m_available) {
        m_tenants->replace({});
        m_slots->replace({});
    }
    emit statusChanged();
}

void ServerEntry::applyTenants(const QJsonArray &items) {
    m_raw.clear();
    m_names.clear();
    QList<QVariantMap> rows;
    for (const auto &v : items) {
        const QJsonObject t = v.toObject();
        m_raw.insert(t.value("id").toString(), t);
        m_names.insert(t.value("id").toString(), t.value("name").toString());
        rows << relayrows::tenantRow(t);
    }
    m_tenants->replace(rows);
}

void ServerEntry::applySlots(const QJsonObject &body) {
    QList<QVariantMap> rows;
    for (const char *key : {"nodes", "residential"})
        for (const auto &v : body.value(QLatin1String(key)).toArray()) rows << relayrows::slotRow(v.toObject(), m_names);
    m_slots->replace(rows);
}

void ServerEntry::applyRotated(const QJsonObject &tenant) {
    const QString name = tenant.value("name").toString();
    const QString secret = tenant.value("secret").toString();
    if (secret.isEmpty()) return;
    emit secretRevealed(name, secret, relayrows::tenantExamples(name, secret, listen(), tenant.value("pools").toArray()));
}

void ServerEntry::copyClash(const QString &tenantId) {
    sync();
    m_api->get(QStringLiteral("/entry/tenants/%1/share").arg(ApiClient::seg(tenantId)), this, [this](const Reply &r) {
        if (!r.ok()) {
            emit result(errtext::forCode(r.code, r.message), true);
            return;
        }
        emit copy(m_main->baseUrl() + r.json().object().value("path").toString(), QStringLiteral("Clash 订阅链接"));
    });
}

void ServerEntry::write(const QByteArray &method, const QString &path, const QJsonObject &body, const QString &done) {
    sync();
    m_api->sendJson(method, path, QJsonDocument(body), this,
                    [this, done](const Reply &r) {
                        emit result(r.ok() ? done : errtext::forCode(r.code, r.message), !r.ok());
                        if (r.ok() && r.json().object().contains("secret")) applyRotated(r.json().object());
                        refresh();
                    },
                    false);
}

void ServerEntry::resetSecret(const QString &tenantId) {
    const QJsonObject t = m_raw.value(tenantId);
    if (t.isEmpty()) return;
    write("PUT", QStringLiteral("/entry/tenants/%1").arg(ApiClient::seg(tenantId)),
          {{"rotate_secret", true}, {"version", t.value("version")}},
          QStringLiteral("密码与订阅令牌已重置, 旧的都失效了"));
}

void ServerEntry::setEnabled(const QString &tenantId, bool on) {
    const QJsonObject t = m_raw.value(tenantId);
    if (t.isEmpty()) return;
    m_tenants->patch(tenantId, {{"enabled", on}});
    write("PUT", QStringLiteral("/entry/tenants/%1").arg(ApiClient::seg(tenantId)), {{"enabled", on}, {"version", t.value("version")}},
          on ? QStringLiteral("租户已启用") : QStringLiteral("租户已停用"));
}

void ServerEntry::switchSlot(const QString &slotId) {
    const int row = m_slots->rowOf(slotId);
    if (row < 0) return;
    const QVariantMap s = m_slots->at(row);
    sync();
    m_api->del(QStringLiteral("/entry/slots/%1/%2").arg(ApiClient::seg(s.value("tenant").toString()), ApiClient::seg(s.value("slot").toString())),
               this,
               [this](const Reply &r) {
                   emit result(r.ok() ? QStringLiteral("槽位已释放, 下一次连接换新出口") : errtext::forCode(r.code, r.message), !r.ok());
                   refresh();
               },
               false);
}

QVariantMap ServerEntry::tenantForm(const QString &tenantId) const {
    return relayrows::tenantForm(tenantId.isEmpty() ? QJsonObject{} : m_raw.value(tenantId));
}

QString ServerEntry::tenantProblem(const QVariantMap &form) const { return relayrows::tenantProblem(form); }

void ServerEntry::saveTenant(const QVariantMap &form) {
    const QString problem = tenantProblem(form);
    if (!problem.isEmpty()) return emit tenantSaved(false, problem);
    const QString id = form.value("id").toString();
    sync();
    m_api->sendJson(id.isEmpty() ? "POST" : "PUT",
                    id.isEmpty() ? QStringLiteral("/entry/tenants") : QStringLiteral("/entry/tenants/%1").arg(ApiClient::seg(id)),
                    QJsonDocument(relayrows::tenantBody(form)), this,
                    [this, id](const Reply &r) {
                        emit tenantSaved(r.ok(), r.ok() ? QString() : errtext::forCode(r.code, r.message));
                        if (!r.ok()) return;
                        emit result(id.isEmpty() ? QStringLiteral("租户已创建") : QStringLiteral("租户已保存"), false);
                        // a new tenant's secret comes back once, like a reset
                        if (r.json().object().contains("secret")) applyRotated(r.json().object());
                        refresh();
                    },
                    false);
}

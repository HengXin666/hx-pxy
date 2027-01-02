#include "core/ip_audit_keys.h"

#include <QJsonArray>
#include <QJsonDocument>

#include "api/api_client.h"
#include "core/backend.h"
#include "core/error_text.h"

namespace {
struct Source {
    const char *id, *label, *hint;
};
constexpr Source kSources[] = {
    {"ipqualityscore", "IPQualityScore", "欺诈分, 代理 / VPN / Tor, 连接类型; 每天最多 30 次"},
    {"ipdata", "ipdata", "威胁标记 (Tor, VPN, 代理, 已知攻击), ASN 类型; 每天最多 1400 次"},
    {"abuseipdb", "AbuseIPDB", "90 天滥用举报"},
    {"ip2location", "IP2Location.io", "有密钥时多出使用类型"},
    {"proxycheck", "proxycheck.io", "代理, 类型, 风险"},
    {"ipinfo", "ipinfo", "有令牌时多出隐私标记与 AS 类型"},
    {"scamalyticsUser", "Scamalytics 用户名", "与 Scamalytics 密钥成对使用"},
    {"scamalytics", "Scamalytics 密钥", "欺诈分"},
    {"cloudflare", "Cloudflare Radar", "ASN 人类流量占比 (Radar 读令牌)"},
};
}  // namespace

IpAuditKeys::IpAuditKeys(QObject *parent) : QObject(parent) {}

void IpAuditKeys::setBackend(QObject *backend) {
    if (m_backend == backend) return;
    m_backend = backend;
    auto *b = qobject_cast<Backend *>(backend);
    m_api = b ? b->apiClient() : nullptr;
    emit changed();
    load();
}

QVariantList IpAuditKeys::rows(const QJsonObject &state) {
    QVariantList out;
    for (const Source &s : kSources) {
        const QString id = QLatin1String(s.id);
        if (!state.contains(id)) continue;
        out << QVariantMap{{"id", id}, {"label", QString::fromUtf8(s.label)}, {"hint", QString::fromUtf8(s.hint)},
                           {"set", state.value(id).toBool()}};
    }
    return out;
}

void IpAuditKeys::applyState(const QJsonObject &state) {
    m_state = state;
    m_error.clear();
    emit changed();
}

void IpAuditKeys::load() {
    if (!m_api) return;
    m_api->get(QStringLiteral("/ip-audit/keys"), this, [this](const api::Reply &r) {
        if (r.ok()) applyState(r.json().object());
        // an older hx-pxyd without the route: 设置 hides the section
    });
}

void IpAuditKeys::put(const QJsonObject &body, const QString &doneText) {
    if (!m_api || m_busy) return;
    m_busy = true;
    emit changed();
    m_api->sendJson("PUT", QStringLiteral("/ip-audit/keys"), QJsonDocument(body), this, [this, doneText](const api::Reply &r) {
        m_busy = false;
        if (!r.ok()) {
            m_error = errtext::forCode(r.code, r.message);
            emit changed();
            return;
        }
        const QJsonObject o = r.json().object();
        if (!o.isEmpty()) applyState(o);
        else emit changed();
        emit saved(doneText);
        load();
    }, false);
}

void IpAuditKeys::setKey(const QString &id, const QString &key) {
    const QString k = key.trimmed();
    if (k.isEmpty()) return;
    put(QJsonObject{{id, k}}, QStringLiteral("已保存 %1 的密钥").arg(id));
}

void IpAuditKeys::clearKey(const QString &id) {
    put(QJsonObject{{"clear", QJsonArray{id}}}, QStringLiteral("已删除 %1 的密钥").arg(id));
}

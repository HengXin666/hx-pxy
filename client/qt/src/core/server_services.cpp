#include "core/server_services.h"

#include <QJsonDocument>
#include <memory>

#include "api/api_client.h"
#include "core/error_text.h"
#include "models/service_form.h"

using api::ApiClient;
using api::Reply;

ServerServices::ServerServices(ApiClient *main, QObject *parent)
    : QObject(parent), m_main(main), m_api(new ApiClient(this)) {
    m_api->setPrefix(QStringLiteral("/api/v1"));
}

void ServerServices::begin() {
    if (m_pending++ == 0) emit loadingChanged();
}

void ServerServices::end() {
    if (--m_pending == 0) emit loadingChanged();
}

/**
 * 中转页新建与编辑代理服务: 表单, 形态与请求体照 Web 控制台, 凭据只写不回显
 * .agents/notes/implemented/feature/2026-12-20-client-web-parity.md
 */
void ServerServices::load() {
    m_api->followServer(*m_main);
    struct Got {
        QJsonObject settings;
        QJsonArray subs, nodes, channels, groups, listeners;
        QString error;
        int left = 6;
    };
    auto got = std::make_shared<Got>();
    begin();
    auto done = [this, got]() {
        if (--got->left > 0) return;
        m_error = got->error;
        applyAll(got->settings, got->subs, got->nodes, got->channels, got->groups, got->listeners);
        end();
    };
    auto items = [got, done](QJsonArray *into, bool optional) {
        return [got, done, into, optional](const Reply &r) {
            if (r.ok()) *into = r.json().object().value("items").toArray();
            else if (!(optional && r.status == 404) && got->error.isEmpty()) got->error = errtext::forCode(r.code, r.message);
            done();
        };
    };
    m_api->get(QStringLiteral("/settings"), this, [got, done](const Reply &r) {
        if (r.ok()) got->settings = r.json().object();
        done();
    });
    m_api->get(QStringLiteral("/subscriptions"), this, items(&got->subs, false));
    m_api->get(QStringLiteral("/nodes"), this, items(&got->nodes, false));
    m_api->get(QStringLiteral("/residential/channels"), this, items(&got->channels, true));  // optional service
    m_api->get(QStringLiteral("/proxy-groups"), this, items(&got->groups, false));
    m_api->get(QStringLiteral("/listeners"), this, items(&got->listeners, false));
}

void ServerServices::applyAll(const QJsonObject &settings, const QJsonArray &subscriptions, const QJsonArray &nodes,
                              const QJsonArray &channels, const QJsonArray &groups, const QJsonArray &listeners) {
    m_shared = settings.value("shared_inbound").toObject();
    m_subs = subscriptions;
    m_nodes = nodes;
    m_channels = channels;
    m_classes.clear();
    for (const auto &v : subscriptions) m_classes.insert(v.toObject().value("id").toString(), v.toObject().value("source_class").toString());
    m_groups.clear();
    for (const auto &v : groups) m_groups.insert(v.toObject().value("id").toString(), v.toObject());
    m_listeners.clear();
    for (const auto &v : listeners) m_listeners.insert(v.toObject().value("id").toString(), v.toObject());
    emit loaded();
}

QVariantList ServerServices::subscriptions() const {
    QVariantList out;
    for (const auto &v : m_subs) {
        const QJsonObject s = v.toObject();
        if (!s.value("enabled").toBool(true)) continue;
        const QString c = s.value("source_class").toString();
        out << QVariantMap{{"id", s.value("id").toString()}, {"name", s.value("name").toString()},
                           {"classText", c == QLatin1String("pool") ? QStringLiteral("代理池")
                                         : c == QLatin1String("residential") ? QStringLiteral("住宅出口")
                                         : c.isEmpty() ? QString() : QStringLiteral("订阅")}};
    }
    return out;
}

QVariantList ServerServices::channels() const {
    QVariantList out;
    for (const auto &v : m_channels) {
        const QJsonObject c = v.toObject();
        const QString region = c.value("region_mode").toString() == QLatin1String("fixed") && !c.value("region").toString().isEmpty()
                                   ? c.value("region").toString() : QStringLiteral("不限地区");
        const int sessions = c.value("session_count").toInt();
        const int exits = std::max(c.value("pool_size").toInt(), c.value("active_session_count").toInt());
        out << QVariantMap{{"id", c.value("id").toString()}, {"name", c.value("name").toString()},
                           {"groupId", c.value("proxy_group_id").toString()}, {"enabled", c.value("enabled").toBool()},
                           {"detail", region + QStringLiteral(" · ") +
                                          (sessions > 0 ? QStringLiteral("%1/%2 会话").arg(c.value("active_session_count").toInt()).arg(sessions)
                                                        : QStringLiteral("%1 个出口").arg(exits))}};
    }
    return out;
}

QVariantList ServerServices::regions() const {
    return {QVariantMap{{"value", "jp"}, {"label", QStringLiteral("日本")}}, QVariantMap{{"value", "hk"}, {"label", QStringLiteral("香港")}},
            QVariantMap{{"value", "tw"}, {"label", QStringLiteral("台湾")}}, QVariantMap{{"value", "sg"}, {"label", QStringLiteral("新加坡")}},
            QVariantMap{{"value", "us"}, {"label", QStringLiteral("美国")}}, QVariantMap{{"value", "kr"}, {"label", QStringLiteral("韩国")}}};
}

QString ServerServices::sharedText() const {
    if (!shared()) return {};
    return QStringLiteral("共享入口: HTTP / SOCKS5 / Mixed 服务共用 %1:%2, VLESS / VMess / Trojan 共用内部端口 %3, 按用户名分流, 不再占新端口")
        .arg(m_shared.value("mixed_bind_address").toString(QStringLiteral("0.0.0.0")))
        .arg(m_shared.value("mixed_port").toInt(7890))
        .arg(m_shared.value("ws_port").toInt(7891));
}

QVariantList ServerServices::nodeChoices(const QString &filter, const QStringList &keep, int limit) const {
    QVariantList out;
    int shown = 0;
    const QString f = filter.trimmed().toLower();
    for (const auto &v : m_nodes) {
        const QJsonObject n = v.toObject();
        const QString id = n.value("id").toString(), name = n.value("display_name").toString();
        const bool kept = keep.contains(id);
        if (!kept && (shown >= limit || (!f.isEmpty() && !name.toLower().contains(f)))) continue;
        if (!kept) ++shown;
        const QJsonValue lat = n.value("last_latency_ms");
        out << QVariantMap{{"id", id}, {"label", name + QStringLiteral(" · ") + (lat.isDouble() ? QStringLiteral("%1ms").arg(lat.toInt()) : QStringLiteral("未测试"))}};
    }
    return out;
}

bool ServerServices::canEdit(const QString &listenerId) const {
    return m_groups.contains(m_listeners.value(listenerId).value("proxy_group_id").toString());
}

QVariantMap ServerServices::newForm() const { return serviceform::newForm(m_shared); }

QVariantMap ServerServices::editForm(const QString &listenerId) const {
    const QJsonObject l = m_listeners.value(listenerId);
    return serviceform::editForm(l, m_groups.value(l.value("proxy_group_id").toString()), m_shared);
}

QVariantMap ServerServices::shape(const QVariantMap &form) const {
    QVariantMap info = serviceform::shapeInfo(serviceform::formShape(form, m_classes));
    QStringList labels;
    for (const auto &s : info.value("strategies").toStringList()) labels << serviceform::strategyText(s);
    info.insert("strategyLabels", labels);
    return info;
}

int ServerServices::estimate(const QVariantMap &form) const { return serviceform::estimate(form, m_nodes, m_classes); }

QString ServerServices::problem(const QVariantMap &form) const {
    return serviceform::problem(form, m_classes, estimate(form));
}

int ServerServices::port(const QVariantMap &form) const { return serviceform::port(form); }
int ServerServices::publicPort(const QVariantMap &form) const { return serviceform::publicPort(form); }
QString ServerServices::boundAddress(const QVariantMap &form) const { return serviceform::boundAddress(form); }

QJsonObject ServerServices::request(const QVariantMap &form) const {
    const QString id = form.value("id").toString();
    if (id.isEmpty())
        return {{"method", "POST"}, {"path", "/proxy-services"}, {"body", serviceform::createBody(form, m_classes)}};
    const QString groupId = m_listeners.value(id).value("proxy_group_id").toString();
    return {{"method", "PUT"},
            {"path", QStringLiteral("/proxy-services/") + ApiClient::seg(groupId)},
            {"body", serviceform::updateBody(form, m_groups.value(groupId), m_classes)}};
}

void ServerServices::save(const QVariantMap &form) {
    const QString p = problem(form);
    if (!p.isEmpty()) return emit saved(false, p);
    const QJsonObject req = request(form);
    const bool create = form.value("id").toString().isEmpty();
    m_api->followServer(*m_main);
    m_api->sendJson(req.value("method").toString().toLatin1(), req.value("path").toString(),
                    QJsonDocument(req.value("body").toObject()), this,
                    [this, create](const Reply &r) {
                        emit saved(r.ok(), r.ok() ? QString() : errtext::forCode(r.code, r.message));
                        if (r.ok()) emit result(create ? QStringLiteral("代理服务已创建并应用") : QStringLiteral("代理服务已校验, 保存并重新应用"), false);
                        // a failed composite save bumps versions during its rollback: reload before a retry
                        load();
                    },
                    false);
}

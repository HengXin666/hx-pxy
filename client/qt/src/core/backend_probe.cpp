// 真延迟 of one node, and the 规则 page's folded view and rule providers. docs/CLIENT_API.md §3.3–3.5.
// Whole-group tests (URL, 真延迟, 优选) stream per node: backend_latency.cpp.
#include <QJsonDocument>
#include <QJsonObject>
#include <QUrlQuery>

#include "api/api_client.h"
#include "core/app_settings.h"
#include "core/backend.h"
#include "core/error_text.h"
#include "models/group_model.h"

using api::ApiClient;
using api::Reply;

namespace {
QJsonDocument latencyBody(AppSettings *s) {
    return QJsonDocument(QJsonObject{{"url", s->latencyUrl()}, {"timeoutMs", s->latencyTimeoutMs()}});
}
}  // namespace

void Backend::testNodeReal(const QString &node) {
    if (m_groups->nodeTesting(node)) return;
    m_groups->setNodeTesting(node, true);
    m_api->sendJson(
        "POST", "/proxies/" + ApiClient::seg(node) + "/real-delay", latencyBody(m_settings), this,
        [this, node](const Reply &r) {
            m_groups->setNodeTesting(node, false);
            if (!check(r)) return;
            const auto o = r.json().object();
            const int delay = o.value("delay").toInt();
            m_groups->applyDelays({{node, delay}}, true);
            emit groupsReplaced();
            if (delay > 0)
                emit toast(QStringLiteral("%1: 真延迟 %2 ms (首次 %3 ms)").arg(node).arg(delay).arg(o.value("cold").toInt()), false);
            else
                emit toast(QStringLiteral("%1: %2").arg(node, o.value("error").toString(QStringLiteral("超时"))), true);
        },
        false);
}

void Backend::refreshRuleView() {
    QUrlQuery q;
    q.addQueryItem(QStringLiteral("by"), m_ruleGroups->by());
    if (!m_ruleGroups->query().isEmpty()) q.addQueryItem(QStringLiteral("q"), m_ruleGroups->query());
    const quint64 seq = ++m_ruleSeq;
    m_api->get("/rules/groups?" + q.toString(QUrl::FullyEncoded), this, [this, seq](const Reply &r) {
        if (seq != m_ruleSeq) return;  // a newer query is on its way
        m_ruleGroups->setLoading(false);
        if (r.ok()) m_ruleGroups->replace(r.json().object());
    });
}

void Backend::refreshRuleProvider(const QString &name) {
    m_ruleProviders->setRefreshing(name, true);
    m_api->sendJson(
        "POST", "/rule-providers/" + ApiClient::seg(name) + "/refresh", QJsonDocument(QJsonObject{}), this,
        [this, name](const Reply &r) {
            m_ruleProviders->setRefreshing(name, false);
            if (!check(r)) return;
            m_ruleProviders->update(r.json().object());
            emit toast(QStringLiteral("规则集「%1」已更新").arg(name), false);
            refreshRuleView();
        },
        false);
}

QString Backend::defaultSpeedTarget() const {
    // the first select group the user sees: what most traffic goes through under 规则 mode
    for (const auto &g : m_groups->all())
        if (!g.hidden && g.type == QLatin1String("select") && g.name != QLatin1String("GLOBAL")) return g.name;
    return QStringLiteral("GLOBAL");
}

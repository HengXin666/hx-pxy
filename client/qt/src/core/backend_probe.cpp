// Latency beyond Mihomo's URL test: 真延迟 per node and per group (sequential; the daemon holds one probe lock),
// 优选 (POST /groups/{name}/best), and the 规则 page's folded view and rule providers. docs/CLIENT_API.md §3.3–3.5.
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

void Backend::testGroupLatency(const QString &group) {
    if (m_prefs->latencyMode() == QLatin1String("real")) testGroupReal(group);
    else testGroup(group);
}

void Backend::testGroupReal(const QString &group) {
    if (!m_realGroup.isEmpty()) {
        emit toast(errtext::forCode(QStringLiteral("probe_busy"), {}), true);
        return;
    }
    m_realQueue = m_groups->testableMembers(group);
    if (m_realQueue.isEmpty()) return;
    m_realGroup = group;
    m_realDone = 0;
    m_realTotal = int(m_realQueue.size());
    m_groups->setTesting(group, true);
    emit realTestChanged();
    realTestNext();
}

void Backend::cancelRealTest() {
    m_realQueue.clear();  // the request in flight finishes, then the run ends
}

void Backend::realTestNext() {
    const QString group = m_realGroup;
    if (m_realQueue.isEmpty()) {
        m_groups->setProgress(group, {}, {});
        m_groups->setTesting(group, false);
        m_realGroup.clear();
        emit realTestChanged();
        emit groupsReplaced();
        return;
    }
    const QString node = m_realQueue.takeFirst();
    m_groups->setProgress(group, QStringLiteral("%1/%2").arg(m_realDone + 1).arg(m_realTotal), node);
    m_api->sendJson(
        "POST", "/proxies/" + ApiClient::seg(node) + "/real-delay", latencyBody(m_settings), this,
        [this, node](const Reply &r) {
            ++m_realDone;
            if (r.ok()) {
                m_groups->applyDelays({{node, r.json().object().value("delay").toInt()}}, true);
            } else if (r.code == QLatin1String("probe_busy") || r.status == 0 ||
                       r.code == QLatin1String("dataplane_not_running")) {
                // another client's test, or the daemon went away: stop the run, say why once
                m_realQueue.clear();
                check(r);
            }
            realTestNext();
        },
        false);
}

void Backend::testNodeReal(const QString &node) {
    m_api->sendJson(
        "POST", "/proxies/" + ApiClient::seg(node) + "/real-delay", latencyBody(m_settings), this,
        [this, node](const Reply &r) {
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

void Backend::bestGroup(const QString &group) {
    m_groups->setTesting(group, true);
    m_api->sendJson("POST", "/groups/" + ApiClient::seg(group) + "/best", latencyBody(m_settings), this,
                    [this, group](const Reply &r) {
                        m_groups->setTesting(group, false);
                        if (!check(r)) return;
                        const auto o = r.json().object();
                        m_groups->applyDelays(api::delaysFromJson(o.value("delays").toObject()));
                        const QString now = o.value("now").toString();
                        if (now.isEmpty()) {
                            emit toast(QStringLiteral("「%1」全部超时, 选择未改").arg(group), true);
                        } else {
                            emit toast(QStringLiteral("「%1」已优选 %2 (%3 ms)").arg(group, now).arg(o.value("delay").toInt()), false);
                            refreshGroups();
                        }
                        emit groupsReplaced();
                    });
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

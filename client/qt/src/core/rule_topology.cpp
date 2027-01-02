#include "core/rule_topology.h"

#include <QJsonArray>
#include <QJsonDocument>
#include <QUrlQuery>

#include "api/api_client.h"
#include "core/error_text.h"

using api::ApiClient;
using api::Reply;

/**
 * 规则拓扑页: 服务端分页筛选, 可见时按间隔原地刷新命中, 浮层改规则去向
 * .agents/notes/implemented/feature/2027-01-02-rule-topology-qt.md
 */
RuleTopology::RuleTopology(ApiClient *api, QObject *parent)
    : QObject(parent),
      m_api(api),
      m_rows(new TopologyRuleRows(this)),
      m_picker(new TargetSearch(api, this)),
      m_groups(new NodeGroups(api, this)) {
    m_live.setInterval(kLiveMs);
    connect(&m_live, &QTimer::timeout, this, &RuleTopology::liveTick);
    m_debounce.setSingleShot(true);
    m_debounce.setInterval(250);
    connect(&m_debounce, &QTimer::timeout, this, &RuleTopology::reload);
    // another front end (or this one) changed the config: refetch what is loaded
    m_revisionDebounce.setSingleShot(true);
    m_revisionDebounce.setInterval(400);
    connect(&m_revisionDebounce, &QTimer::timeout, this, &RuleTopology::liveTick);
    connect(m_api, &ApiClient::revisionChanged, this, [this] {
        if (m_active) m_revisionDebounce.start();
    });
    connect(m_groups, &NodeGroups::changed, this, [this] { m_picker->setUserGroups(m_groups->names()); });
}

void RuleTopology::setActive(bool on) {
    if (on == m_active) return;
    m_active = on;
    emit activeChanged();
    if (on) {
        reload();
        m_groups->refresh();
        m_live.start();
    } else {
        m_live.stop();
        m_revisionDebounce.stop();
    }
}

void RuleTopology::filtersMoved() {
    emit filterChanged();
    if (m_active) m_debounce.start();
}

void RuleTopology::setQuery(const QString &q) {
    if (q == m_query) return;
    m_query = q;
    filtersMoved();
}

void RuleTopology::setTarget(const QString &t) {
    if (t == m_target) return;
    m_target = t;
    filtersMoved();
}

void RuleTopology::setKind(const QString &k) {
    if (k == m_kind) return;
    m_kind = k;
    filtersMoved();
}

void RuleTopology::setHitsOnly(bool on) {
    if (on == m_hitsOnly) return;
    m_hitsOnly = on;
    filtersMoved();
}

void RuleTopology::setEditedOnly(bool on) {
    if (on == m_editedOnly) return;
    m_editedOnly = on;
    filtersMoved();
}

void RuleTopology::clearFilters() {
    const bool any = !m_query.isEmpty() || !m_target.isEmpty() || !m_kind.isEmpty() || m_hitsOnly || m_editedOnly;
    m_query.clear();
    m_target.clear();
    m_kind.clear();
    m_hitsOnly = m_editedOnly = false;
    if (any) filtersMoved();
}

QString RuleTopology::pathFor(int offset, int limit) const {
    QUrlQuery q;
    if (!m_query.trimmed().isEmpty()) q.addQueryItem("q", m_query.trimmed());
    if (!m_target.isEmpty()) q.addQueryItem("target", m_target);
    if (!m_kind.isEmpty()) q.addQueryItem("kind", m_kind);
    if (m_hitsOnly) q.addQueryItem("hit", "1");
    if (m_editedOnly) q.addQueryItem("edited", "1");
    q.addQueryItem("offset", QString::number(offset));
    q.addQueryItem("limit", QString::number(limit));
    return "/topology?" + q.toString(QUrl::FullyEncoded);
}

void RuleTopology::reload() {
    m_debounce.stop();
    ++m_generation;  // drops the answers of the old filters
    fetch(0, kPage, Apply::Reset);
}

void RuleTopology::loadMore() {
    if (m_loading || !hasMore()) return;
    fetch(m_rows->rowCount(), kPage, Apply::Append);
}

void RuleTopology::liveTick() {
    if (!m_active || m_loading || m_writes > 0) return;
    const int limit = qBound(kPage, m_rows->rowCount(), kMaxPage);
    fetch(0, limit, Apply::Live);
}

void RuleTopology::fetch(int offset, int limit, Apply how) {
    const int gen = m_generation;
    if (how != Apply::Live) {
        m_loading = true;
        emit summaryChanged();
    }
    m_api->get(pathFor(offset, limit), this, [this, gen, how](const Reply &r) {
        if (gen != m_generation) return;
        if (how != Apply::Live) m_loading = false;
        if (!r.ok()) {
            m_error = errtext::forCode(r.code, r.message);
            if (how == Apply::Reset) m_rows->replace({});
            emit summaryChanged();
            return;
        }
        m_error.clear();
        applyPage(r.json().object(), how);
    });
}

void RuleTopology::applyPage(const QJsonObject &page, Apply how) {
    QList<TopologyRule> rules;
    for (const auto &v : page.value("rules").toArray()) rules << TopologyRule::fromJson(v.toObject());
    QHash<QString, TopologyGroupInfo> groups;
    const QJsonObject g = page.value("groups").toObject();
    for (auto it = g.begin(); it != g.end(); ++it)
        groups.insert(it.key(), TopologyGroupInfo::fromJson(it.value().toObject()));
    m_rows->mergeGroups(groups);
    m_allRules = page.value("allRules").toInt();
    m_total = page.value("total").toInt();
    m_hitsKnown = page.value("hitsKnown").toBool();
    m_connections = page.value("connections").toInt();
    m_kinds = page.value("kinds").toObject().toVariantMap();
    switch (how) {
    case Apply::Reset: m_rows->replace(rules); break;
    case Apply::Append: m_rows->append(rules); break;
    case Apply::Live:
        // the rule list itself moved (a subscription refresh, a rule added): start over
        if (!m_rows->refreshPrefix(rules)) {
            emit summaryChanged();
            return reload();
        }
        break;
    }
    emit summaryChanged();
}

void RuleTopology::retarget(int ruleIndex, const QString &target, const QString &kind) {
    const int row = m_rows->rowOfIndex(ruleIndex);
    if (row < 0) return;
    const TopologyRule rule = m_rows->at(row);
    if (!target.isEmpty() && target == rule.target) return;
    m_rows->setBusy(ruleIndex, true);
    ++m_writes;
    const QJsonObject body{{"rule", rule.text}, {"target", target}};
    m_api->sendJson("PUT", QStringLiteral("/topology/rules/target"), QJsonDocument(body), this,
                    [this, ruleIndex, target, kind](const Reply &r) {
                        --m_writes;
                        m_rows->setBusy(ruleIndex, false);
                        if (!r.ok()) {
                            emit retargeted(false, errtext::forCode(r.code, r.message));
                            liveTick();
                            return;
                        }
                        const QJsonObject o = r.json().object();
                        if (!target.isEmpty()) {
                            m_rows->setTarget(ruleIndex, o.value("rule").toString(), target, kind, true);
                            emit retargeted(true, QStringLiteral("已改为走 ") + target);
                        } else {
                            emit retargeted(true, QStringLiteral("已恢复订阅里的原去向"));
                        }
                        liveTick();  // confirms the new target, the group facts and the kind counts
                    });
}

QVariantMap RuleTopology::groupInfo(const QString &name) const {
    const TopologyGroupInfo g = m_rows->group(name);
    if (g.name.isEmpty()) return {};
    return {{"name", g.name}, {"type", g.type}, {"now", g.now}, {"size", g.size}, {"user", g.user}, {"rules", g.rules}};
}

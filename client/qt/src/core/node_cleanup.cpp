#include "core/node_cleanup.h"

#include <QJsonArray>
#include <QJsonDocument>
#include <QLocale>
#include <algorithm>

#include "api/api_client.h"
#include "core/error_text.h"
#include "core/smart_pick.h"

using api::ApiClient;
using api::Reply;

NodeCleanup::NodeCleanup(ApiClient *main, QObject *parent)
    : QObject(parent), m_main(main), m_api(new ApiClient(this)) {
    m_api->setPrefix(QStringLiteral("/api/v1"));
}

void NodeCleanup::sync() {
    if (m_main) m_api->followServer(*m_main);
}

QString NodeCleanup::reasonText(const QString &reason) {
    if (reason == QLatin1String("probe_failed")) return QStringLiteral("连续探测失败");
    if (reason == QLatin1String("retired")) return QStringLiteral("已退役");
    return reason;
}

QString NodeCleanup::actionText(const QString &action) {
    if (action == QLatin1String("remove")) return QStringLiteral("可清理");
    if (action == QLatin1String("skip_referenced")) return QStringLiteral("被引用, 不清");
    if (action == QLatin1String("skip_recent_traffic")) return QStringLiteral("近 7 天有流量, 不清");
    return action;
}

QString NodeCleanup::originText(const QString &origin) {
    if (origin == QLatin1String("residential")) return QStringLiteral("住宅");
    return QStringLiteral("订阅");
}

QString NodeCleanup::sourceKindText(const QString &kind) {
    if (kind == QLatin1String("subscription")) return QStringLiteral("机场订阅 · 没有删除接口, 只删本地");
    if (kind == QLatin1String("residential")) return QStringLiteral("住宅供应商 · 没有单节点删除");
    if (kind == QLatin1String("wspxy_session")) return QStringLiteral("WsPxy 会话 · 可经控制 API 销毁");
    if (kind == QLatin1String("cf_worker")) return QStringLiteral("CF Worker · 删掉整个 Worker");
    return kind;
}

QString NodeCleanup::localText(const QString &local) {
    if (local == QLatin1String("deleted")) return QStringLiteral("已删除");
    if (local == QLatin1String("skipped_recovered")) return QStringLiteral("已恢复, 跳过");
    if (local == QLatin1String("skipped_referenced")) return QStringLiteral("被引用, 跳过");
    if (local == QLatin1String("skipped_recent_traffic")) return QStringLiteral("近期有流量, 跳过");
    if (local == QLatin1String("gone")) return QStringLiteral("已不存在");
    if (local == QLatin1String("failed")) return QStringLiteral("删除失败");
    return local;
}

QString NodeCleanup::sourceResultText(const QString &source) {
    if (source == QLatin1String("deleted")) return QStringLiteral("源头已删");
    if (source == QLatin1String("not_requested")) return QStringLiteral("源头未动");
    if (source == QLatin1String("unsupported")) return QStringLiteral("源头不支持删除");
    if (source == QLatin1String("failed")) return QStringLiteral("源头删除失败");
    if (source == QLatin1String("skipped")) return QStringLiteral("源头随节点跳过");
    return source;
}

namespace {
QDateTime timeOf(const QJsonValue &v) {
    return v.isString() ? QDateTime::fromString(v.toString(), Qt::ISODateWithMs) : QDateTime();
}
QStringList strings(const QJsonValue &v) {
    QStringList out;
    for (const auto &s : v.toArray()) out << s.toString();
    return out;
}
}  // namespace

QList<NodeCleanup::Entry> NodeCleanup::parsePlan(const QJsonObject &plan, const QDateTime &now) {
    QList<Entry> out;
    for (const auto &v : plan.value("items").toArray()) {
        const QJsonObject o = v.toObject();
        Entry e;
        e.id = o.value("node_id").toString();
        if (e.id.isEmpty()) continue;
        e.name = o.value("display_name").toString();
        if (e.name.isEmpty()) e.name = e.id;
        e.protocol = o.value("protocol").toString();
        e.reason = o.value("reason").toString();
        e.action = o.value("action").toString();
        e.origin = o.value("origin").toString();
        const QJsonObject source = o.value("source").toObject();
        e.sourceKind = source.value("kind").toString();
        e.sourceDetail = source.value("detail").toString();
        e.sourceDeletable = o.value("source_deletable").toBool();
        QStringList detail;
        if (e.reason == QLatin1String("probe_failed"))
            detail << QStringLiteral("连续失败 %1 次").arg(o.value("consecutive_failures").toInt());
        QStringList subs;
        for (const auto &s : o.value("sources").toArray()) {
            const QString n = s.toObject().value("subscription_name").toString();
            if (!n.isEmpty() && !subs.contains(n)) subs << n;
        }
        if (!subs.isEmpty()) detail << QStringLiteral("来自 ") + subs.join(QStringLiteral(", "));
        const QStringList groups = strings(o.value("referenced_by")), listeners = strings(o.value("referenced_by_listeners"));
        if (!groups.isEmpty()) detail << QStringLiteral("被组 %1 引用").arg(groups.join(QStringLiteral(", ")));
        if (!listeners.isEmpty()) detail << QStringLiteral("被监听器 %1 引用").arg(listeners.join(QStringLiteral(", ")));
        const QString used = SmartPick::agoText(timeOf(o.value("last_used_at")), now);
        if (!used.isEmpty()) detail << QStringLiteral("最后有流量 ") + used;
        e.detail = detail.join(QStringLiteral(" · "));
        out << e;
    }
    // what can go first, then what is held back; the daemon's order within each
    std::stable_sort(out.begin(), out.end(), [](const Entry &a, const Entry &b) { return a.removable() > b.removable(); });
    return out;
}

void NodeCleanup::applyPlan(const QJsonObject &plan, const QDateTime &now) {
    m_planId = plan.value("plan_id").toString();
    m_entries = parsePlan(plan, now);
    m_checked.clear();
    m_sourceDelete.clear();
    m_results.clear();
    m_confirmed = false;
    m_resultText.clear();
    for (const Entry &e : m_entries)
        if (e.removable()) m_checked.insert(e.id);
    QStringList text{QStringLiteral("扫描 %1 个节点").arg(plan.value("scanned").toInt()),
                     QStringLiteral("可清理 %1 个").arg(plan.value("removable").toInt(removableCount()))};
    if (int(m_entries.size()) > removableCount())
        text << QStringLiteral("暂不清 %1 个").arg(int(m_entries.size()) - removableCount());
    const QDateTime expires = timeOf(plan.value("expires_at"));
    if (expires.isValid()) text << QStringLiteral("计划有效至 ") + expires.toLocalTime().toString(QStringLiteral("HH:mm"));
    if (plan.value("truncated").toBool()) text << QStringLiteral("只扫了前 20000 个");
    m_planText = text.join(QStringLiteral(" · "));
    emit changed();
}

void NodeCleanup::applyResult(const QJsonObject &result) {
    m_results.clear();
    for (const auto &v : result.value("items").toArray()) {
        const QJsonObject o = v.toObject();
        m_results.insert(o.value("node_id").toString(),
                         Result{o.value("local").toString(), o.value("source").toString(), o.value("error").toString()});
    }
    m_confirmed = true;
    QStringList text{QStringLiteral("删除 %1 个").arg(result.value("deleted").toInt()),
                     QStringLiteral("跳过 %1 个").arg(result.value("skipped").toInt())};
    const int src = result.value("source_deleted").toInt();
    if (src > 0) text << QStringLiteral("源头删除 %1 个").arg(src);
    m_resultText = text.join(QStringLiteral(" · "));
    emit changed();
}

QVariantList NodeCleanup::entries() const {
    QVariantList out;
    for (const Entry &e : m_entries) {
        const bool has = m_results.contains(e.id);
        const Result r = m_results.value(e.id);
        const bool failedSource = r.source == QLatin1String("failed");
        out << QVariantMap{{"id", e.id},
                           {"name", e.name},
                           {"protocol", e.protocol},
                           {"reasonText", reasonText(e.reason)},
                           {"action", e.action},
                           {"actionText", actionText(e.action)},
                           {"removable", e.removable()},
                           {"originText", originText(e.origin)},
                           {"sourceKindText", sourceKindText(e.sourceKind)},
                           {"sourceDetail", e.sourceDetail},
                           {"sourceDeletable", e.sourceDeletable},
                           {"detail", e.detail},
                           {"checked", m_checked.contains(e.id)},
                           {"sourceDelete", m_sourceDelete.contains(e.id)},
                           {"hasResult", has},
                           {"localText", has ? localText(r.local) : QString()},
                           {"localTone", r.local == QLatin1String("deleted") ? QStringLiteral("success")
                                         : r.local == QLatin1String("failed") ? QStringLiteral("danger")
                                                                              : QStringLiteral("neutral")},
                           {"sourceText", has && !r.source.isEmpty() ? sourceResultText(r.source) : QString()},
                           {"sourceTone", r.source == QLatin1String("deleted") ? QStringLiteral("success")
                                          : failedSource ? QStringLiteral("danger")
                                                         : QStringLiteral("neutral")},
                           {"error", r.error}};
    }
    // results and never-ticked rows alike: a confirmed plan shows what happened to every row it sent
    return out;
}

int NodeCleanup::removableCount() const {
    return int(std::count_if(m_entries.cbegin(), m_entries.cend(), [](const Entry &e) { return e.removable(); }));
}

QStringList NodeCleanup::checkedIds() const {
    QStringList out;
    for (const Entry &e : m_entries)
        if (e.removable() && m_checked.contains(e.id)) out << e.id;
    return out;
}

QStringList NodeCleanup::sourceDeleteIds() const {
    QStringList out;
    for (const Entry &e : m_entries)
        if (e.removable() && e.sourceDeletable && m_checked.contains(e.id) && m_sourceDelete.contains(e.id)) out << e.id;
    return out;
}

QStringList NodeCleanup::checkedNames() const {
    QStringList out;
    for (const Entry &e : m_entries)
        if (e.removable() && m_checked.contains(e.id)) out << e.name;
    return out;
}

QStringList NodeCleanup::sourceDeleteNames() const {
    const QStringList ids = sourceDeleteIds();
    QStringList out;
    for (const Entry &e : m_entries)
        if (ids.contains(e.id)) out << e.name;
    return out;
}

void NodeCleanup::setChecked(const QString &id, bool on) {
    if (m_confirmed || (on ? m_checked.contains(id) : !m_checked.contains(id))) return;
    if (on) m_checked.insert(id);
    else m_checked.remove(id);
    emit changed();
}

void NodeCleanup::setSourceDelete(const QString &id, bool on) {
    if (m_confirmed) return;
    const auto it = std::find_if(m_entries.cbegin(), m_entries.cend(), [&](const Entry &e) { return e.id == id; });
    if (it == m_entries.cend() || !it->sourceDeletable) return;  // never for a source that cannot delete
    if (on) {
        m_sourceDelete.insert(id);
        m_checked.insert(id);  // deleting at the source means deleting here too
    } else {
        m_sourceDelete.remove(id);
    }
    emit changed();
}

void NodeCleanup::checkAll(bool on) {
    if (m_confirmed) return;
    m_checked.clear();
    if (on)
        for (const Entry &e : m_entries)
            if (e.removable()) m_checked.insert(e.id);
    emit changed();
}

QJsonObject NodeCleanup::confirmBody() const {
    return {{"confirm", true},
            {"node_ids", QJsonArray::fromStringList(checkedIds())},
            {"source_delete", QJsonArray::fromStringList(sourceDeleteIds())}};
}

QVariantList NodeCleanup::tombstoneRows(const QJsonObject &body) {
    QVariantList out;
    for (const auto &v : body.value("items").toArray()) {
        const QJsonObject o = v.toObject();
        const QString id = o.value("node_id").toString();
        if (id.isEmpty()) continue;
        const QString name = o.value("display_name").toString();
        const QDateTime at = timeOf(o.value("deleted_at"));
        const QString src = o.value("source_result").toString();
        out << QVariantMap{{"id", id},
                           {"name", name.isEmpty() ? id : name},
                           {"protocol", o.value("protocol").toString()},
                           {"originText", originText(o.value("origin").toString())},
                           {"reasonText", reasonText(o.value("reason").toString())},
                           {"sourceText", src.isEmpty() ? QString() : sourceResultText(src)},
                           {"sourceGone", src == QLatin1String("deleted")},
                           {"deletedText", at.isValid() ? at.toLocalTime().toString(QStringLiteral("MM-dd HH:mm")) : QString()}};
    }
    return out;
}

void NodeCleanup::setBusy(const QString &b) {
    if (b == m_busy) return;
    m_busy = b;
    emit stateChanged();
}

void NodeCleanup::setError(const QString &e) {
    if (e == m_error) return;
    m_error = e;
    emit stateChanged();
}

void NodeCleanup::makePlan() {
    if (!m_busy.isEmpty()) return;
    sync();
    setBusy(QStringLiteral("plan"));
    m_api->sendJson("POST", QStringLiteral("/nodes/cleanup-plan"), QJsonDocument(QJsonObject{}), this,
                    [this](const Reply &r) {
                        setBusy({});
                        if (!r.ok()) return setError(errtext::forCode(r.code, r.message));
                        setError({});
                        applyPlan(r.json().object());
                    },
                    false);
}

void NodeCleanup::clearPlan() {
    m_planId.clear();
    m_entries.clear();
    m_checked.clear();
    m_sourceDelete.clear();
    m_results.clear();
    m_confirmed = false;
    m_planText.clear();
    m_resultText.clear();
    emit changed();
}

void NodeCleanup::confirm() {
    if (!m_busy.isEmpty() || m_planId.isEmpty() || m_confirmed || checkedIds().isEmpty()) return;
    sync();
    setBusy(QStringLiteral("confirm"));
    m_api->sendJson("POST", QStringLiteral("/nodes/cleanup/%1/confirm").arg(ApiClient::seg(m_planId)),
                    QJsonDocument(confirmBody()), this,
                    [this](const Reply &r) {
                        setBusy({});
                        if (!r.ok()) {
                            QString e = errtext::forCode(r.code, r.message);
                            if (r.code == QLatin1String("cleanup_plan_expired") || r.code == QLatin1String("cleanup_plan_not_found"))
                                e = QStringLiteral("计划已过期或已用过, 请重新生成清理计划");
                            setError(e);
                            return emit done(e, true);
                        }
                        setError({});
                        applyResult(r.json().object());
                        emit done(QStringLiteral("清理完成: ") + m_resultText, false);
                        loadTombstones();
                    },
                    false);
}

void NodeCleanup::loadTombstones() {
    sync();
    m_api->get(QStringLiteral("/nodes/tombstones?limit=200"), this, [this](const Reply &r) {
        if (!r.ok()) return;  // an older server has no tombstones: the list stays empty
        m_tombstones = tombstoneRows(r.json().object());
        emit tombstonesChanged();
    });
}

void NodeCleanup::restore(const QString &nodeId) {
    if (!m_busy.isEmpty()) return;
    sync();
    setBusy(QStringLiteral("restore"));
    m_api->sendJson("POST", QStringLiteral("/nodes/tombstones/%1/restore").arg(ApiClient::seg(nodeId)),
                    QJsonDocument(QJsonObject{}), this,
                    [this](const Reply &r) {
                        setBusy({});
                        if (!r.ok()) {
                            const QString e = errtext::forCode(r.code, r.message);
                            emit done(e, true);
                        } else {
                            emit done(r.json().object().value("restored").toBool(true)
                                          ? QStringLiteral("已恢复, 节点回到待检测")
                                          : QStringLiteral("来源已重建同一节点, 只删掉了这条记录"),
                                      false);
                        }
                        loadTombstones();
                    },
                    false);
}

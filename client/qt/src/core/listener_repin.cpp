#include "core/listener_repin.h"

#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <algorithm>

#include "api/api_client.h"
#include "core/error_text.h"

/*
改钉先预览再勾选应用, 没有替代的扣下监听器可批量删除
.agents/notes/implemented/feature/2026-12-31-repin-preview.md
*/
ListenerRepin::ListenerRepin(api::ApiClient *api, QObject *parent) : QObject(parent), m_api(api) {}

QString ListenerRepin::reasonLabel(const QString &reason) {
    if (reason == QLatin1String("no_live_node_in_region")) return QStringLiteral("同地区没有能用的节点");
    if (reason == QLatin1String("region_unknown")) return QStringLiteral("认不出旧节点的地区");
    return reason;
}

QString ListenerRepin::stateLabel(const QString &state) {
    if (state == QLatin1String("retired")) return QStringLiteral("已下线");
    if (state == QLatin1String("disabled")) return QStringLiteral("已停用");
    if (state == QLatin1String("missing")) return QStringLiteral("已删除");
    return state;
}

QList<ListenerRepin::Row> ListenerRepin::parse(const QByteArray &body) {
    QList<Row> rows;
    for (const auto &v : QJsonDocument::fromJson(body).object().value("items").toArray()) {
        const QJsonObject o = v.toObject();
        Row r{o.value("listener_id").toString(),  o.value("listener_name").toString(), o.value("old_node_id").toString(),
              o.value("old_node_name").toString(), o.value("old_state").toString(),    o.value("region").toString(),
              o.value("new_node_id").toString(),   o.value("new_node_name").toString(), o.value("reason").toString()};
        if (r.oldNode.isEmpty()) r.oldNode = r.oldNodeId;
        if (!r.id.isEmpty()) rows << r;
    }
    // what can be fixed first, then what needs a decision; the daemon already sorts by name within each
    std::stable_sort(rows.begin(), rows.end(), [](const Row &a, const Row &b) { return a.repinnable() > b.repinnable(); });
    return rows;
}

void ListenerRepin::apply(const QList<Row> &rows) {
    m_rows = rows;
    m_checked.clear();
    for (const Row &r : m_rows)
        if (r.repinnable()) m_checked.insert(r.id);
    m_loaded = true;
    emit changed();
}

int ListenerRepin::repinnableCount() const {
    return int(std::count_if(m_rows.cbegin(), m_rows.cend(), [](const Row &r) { return r.repinnable(); }));
}

QVariantList ListenerRepin::rows() const {
    QVariantList out;
    for (const Row &r : m_rows)
        out << QVariantMap{{"id", r.id},
                           {"name", r.name},
                           {"oldNode", r.oldNode},
                           {"oldStateLabel", stateLabel(r.oldState)},
                           {"region", r.region},
                           {"newNode", r.newNode},
                           {"reasonLabel", reasonLabel(r.reason)},
                           {"repinnable", r.repinnable()},
                           {"checked", m_checked.contains(r.id)}};
    return out;
}

QStringList ListenerRepin::checkedIds(bool repinnable) const {
    QStringList ids;
    for (const Row &r : m_rows)
        if (r.repinnable() == repinnable && m_checked.contains(r.id)) ids << r.id;
    return ids;
}

QStringList ListenerRepin::checkedDeleteNames() const {
    QStringList names;
    for (const Row &r : m_rows)
        if (!r.repinnable() && m_checked.contains(r.id)) names << r.name;
    return names;
}

void ListenerRepin::setChecked(const QString &id, bool on) {
    if (on == m_checked.contains(id)) return;
    if (on) m_checked.insert(id);
    else m_checked.remove(id);
    emit changed();
}

void ListenerRepin::checkAllRepinnable(bool on) {
    for (const Row &r : m_rows)
        if (r.repinnable()) on ? void(m_checked.insert(r.id)) : void(m_checked.remove(r.id));
    emit changed();
}

void ListenerRepin::checkAllStranded(bool on) {
    for (const Row &r : m_rows)
        if (!r.repinnable()) on ? void(m_checked.insert(r.id)) : void(m_checked.remove(r.id));
    emit changed();
}

void ListenerRepin::refresh() {
    if (!m_api || !m_busy.isEmpty()) return;
    m_busy = QStringLiteral("load");
    m_error.clear();
    emit changed();
    m_api->get(QStringLiteral("/listeners/repin"), this, [this](const api::Reply &reply) {
        m_busy.clear();
        if (reply.ok()) {
            apply(parse(reply.body));
            return;
        }
        // an older daemon without §3.10.1: nothing to preview, and no banner
        m_error = reply.status == 404 ? QString() : errtext::forCode(reply.code, reply.message);
        m_loaded = reply.status == 404;
        emit changed();
    });
}

void ListenerRepin::repinChecked() {
    write(QStringLiteral("/listeners/repin"), checkedIds(true), QStringLiteral("repin"), QStringLiteral("已改钉"));
}

void ListenerRepin::deleteChecked() {
    write(QStringLiteral("/listeners/withheld/delete"), checkedIds(false), QStringLiteral("delete"), QStringLiteral("已删除"));
}

void ListenerRepin::write(const QString &path, const QStringList &ids, const QString &busy, const QString &verb) {
    if (!m_api || !m_busy.isEmpty() || ids.isEmpty()) return;
    m_busy = busy;
    m_error.clear();
    emit changed();
    const QJsonObject body{{"ids", QJsonArray::fromStringList(ids)}};
    m_api->sendJson("POST", path, QJsonDocument(body), this, [this, verb](const api::Reply &reply) {
        m_busy.clear();
        if (!reply.ok()) {
            m_error = errtext::forCode(reply.code, reply.message);
            emit changed();
            refresh();
            return;
        }
        const int n = int(QJsonDocument::fromJson(reply.body).object().value("items").toArray().size());
        emit changed();
        emit done(QStringLiteral("%1 %2 个监听器").arg(verb).arg(n));
        refresh();
    }, false);
}

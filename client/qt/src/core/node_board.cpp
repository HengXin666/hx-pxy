#include "core/node_board.h"

#include <QDateTime>
#include <QJsonDocument>
#include <QUrlQuery>
#include <utility>

#include "api/api_client.h"
#include "core/backend.h"
#include "core/error_text.h"

namespace {
constexpr int kPollMs = 5000;
constexpr int kFlowConsumers = 10;  // the busiest live users in 关系; TopologyGraph folds the rest of a column
const QStringList kFilterKeys = {"q", "region", "exitCountry", "band", "grade", "type",
                                 "state", "tag", "group", "consumer", "inUse", "sort"};

}  // namespace

/*
节点看板: 只在页面打开时每 5 秒拉一页, 筛选分页在守护进程, 批量按名字或整个筛选
.agents/notes/implemented/feature/2026-12-30-node-board.md
*/
NodeBoard::NodeBoard(QObject *parent) : QObject(parent) {
    m_poll.setInterval(kPollMs);
    connect(&m_poll, &QTimer::timeout, this, [this] { load(true); });
}

NodeBoard::~NodeBoard() = default;

void NodeBoard::setBackend(QObject *backend) {
    if (m_backend == backend) return;
    m_backend = backend;
    auto *b = qobject_cast<Backend *>(backend);
    m_api = b ? b->apiClient() : nullptr;
    emit changed();
    if (m_active) refresh();
}

void NodeBoard::setActive(bool active) {
    if (m_active == active) return;
    m_active = active;
    if (active) {
        m_poll.start();
        refresh();
    } else {
        m_poll.stop();
    }
    emit changed();
}

void NodeBoard::setTab(const QString &tab) {
    if (m_tab == tab) return;
    m_tab = tab;
    emit changed();
    if (m_active) refresh();
}

QString NodeBoard::nodesPath(const QVariantMap &filter, int offset, int limit) {
    QUrlQuery q;
    for (const QString &key : kFilterKeys) {
        const QVariant v = filter.value(key);
        if (key == QLatin1String("inUse")) {
            if (v.toBool()) q.addQueryItem(key, QStringLiteral("1"));
        } else if (!v.toString().isEmpty()) {
            q.addQueryItem(key, v.toString());
        }
    }
    q.addQueryItem(QStringLiteral("offset"), QString::number(offset));
    q.addQueryItem(QStringLiteral("limit"), QString::number(limit));
    return QStringLiteral("/board/nodes?") + q.toString(QUrl::FullyEncoded);
}

QVariantList NodeBoard::nodes() const {
    QVariantList out;
    out.reserve(m_rows.size());
    for (QVariantMap row : m_rows) {
        row.insert("selected", m_allMatched || m_selected.contains(row.value("name").toString()));
        out << row;
    }
    return out;
}

void NodeBoard::applyNodes(const QJsonObject &page) {
    const QJsonObject consumers = page.value("consumers").toObject();
    const QJsonObject facets = page.value("facets").toObject();
    const QJsonArray regions = facets.value("regions").toArray();
    m_rows.clear();
    for (const auto &n : page.value("items").toArray()) m_rows << nodeRow(n.toObject(), consumers, regions);
    m_total = page.value("total").toInt();
    m_matched = page.value("matched").toInt();
    m_offset = page.value("offset").toInt();
    m_facets = facetsView(facets);
    m_loading = false;
    m_error.clear();
    emit changed();
}

void NodeBoard::applyGroups(const QJsonObject &view) {
    const QJsonObject consumers = view.value("consumers").toObject();
    m_groups.clear();
    for (const auto &g : view.value("groups").toArray()) {
        if (g.toObject().value("name").toString() == QLatin1String("GLOBAL")) continue;
        m_groups << groupRow(g.toObject(), consumers);
    }
    m_subscription = subscriptionView(view.value("subscription").toObject(), QDateTime::currentSecsSinceEpoch());
    m_loading = false;
    m_error.clear();
    emit changed();
}

void NodeBoard::applyUsage(const QJsonObject &view) {
    m_consumers.clear();
    for (const auto &c : view.value("consumers").toArray()) {
        if (c.toObject().value("key").toString() == QLatin1String("~other")) continue;
        m_consumers << consumerRow(c.toObject());
    }
    m_flow = flowGraph(view.value("consumers").toArray(), kFlowConsumers);
    m_loading = false;
    m_error.clear();
    emit changed();
}

void NodeBoard::fail(const QString &code, const QString &message) {
    m_loading = false;
    m_error = errtext::forCode(code, message);
    emit changed();
}

void NodeBoard::load(bool quiet) {
    if (!m_api || (quiet && m_inFlight)) return;
    if (!quiet && m_rows.isEmpty() && m_groups.isEmpty() && m_consumers.isEmpty()) {
        m_loading = true;
        emit changed();
    }
    m_inFlight = true;
    const int seq = ++m_seq;
    const QString tab = m_tab;
    QString path = tab == QLatin1String("groups")      ? QStringLiteral("/board/groups")
                   : tab == QLatin1String("consumers") || tab == QLatin1String("flow") ? QStringLiteral("/usage")
                                                       : nodesPath(m_filter, m_offset, kPageSize);
    m_api->get(path, this, [this, tab, seq](const api::Reply &r) {
        if (seq != m_seq) return;  // a newer read (filter, page or tab change) replaced this one
        m_inFlight = false;
        if (!r.ok()) {
            fail(r.code, r.message);
            return;
        }
        const QJsonObject o = r.json().object();
        if (tab == QLatin1String("groups")) applyGroups(o);
        else if (tab == QLatin1String("consumers") || tab == QLatin1String("flow")) applyUsage(o);
        else applyNodes(o);
    });
}

void NodeBoard::refresh() {
    load(false);
}

void NodeBoard::setFilter(const QString &key, const QVariant &value) {
    if (!kFilterKeys.contains(key)) return;
    const bool empty = key == QLatin1String("inUse") ? !value.toBool() : value.toString().isEmpty();
    if (empty) m_filter.remove(key);
    else m_filter.insert(key, value);
    if (key != QLatin1String("sort")) m_allMatched = false;
    m_offset = 0;
    emit changed();
    refresh();
}

void NodeBoard::clearFilter() {
    m_filter.clear();
    m_offset = 0;
    m_allMatched = false;
    emit changed();
    refresh();
}

void NodeBoard::nextPage() {
    if (m_offset + kPageSize >= m_matched) return;
    m_offset += kPageSize;
    refresh();
}

void NodeBoard::prevPage() {
    if (m_offset == 0) return;
    m_offset = qMax(0, m_offset - kPageSize);
    refresh();
}

void NodeBoard::toggle(const QString &name) {
    if (m_allMatched) {  // leaving select-all keeps the page as an explicit selection minus this one
        m_allMatched = false;
        for (const auto &row : m_rows) m_selected.insert(row.value("name").toString());
    }
    if (m_selected.contains(name)) m_selected.remove(name);
    else m_selected.insert(name);
    emit changed();
}

void NodeBoard::selectPage() {
    for (const auto &row : m_rows) m_selected.insert(row.value("name").toString());
    emit changed();
}

void NodeBoard::selectAllMatched() {
    m_allMatched = true;
    m_selected.clear();
    emit changed();
}

void NodeBoard::clearSelection() {
    m_allMatched = false;
    m_selected.clear();
    emit changed();
}

void NodeBoard::showConsumer(const QString &key) {
    m_filter = {{"consumer", key}};
    m_offset = 0;
    m_allMatched = false;
    m_tab = QStringLiteral("nodes");
    emit changed();
    refresh();
}

void NodeBoard::batch(const QString &action, const QString &arg) {
    if (!m_api || m_busy || selectedCount() == 0) return;
    QJsonObject body{{"action", action}};
    if (action == QLatin1String("tag") || action == QLatin1String("untag")) body.insert("tag", arg);
    if (action == QLatin1String("group")) body.insert("group", arg);
    if (m_allMatched) {
        QJsonObject filter;
        for (auto it = m_filter.cbegin(); it != m_filter.cend(); ++it)
            if (it.key() != QLatin1String("sort")) filter.insert(it.key(), QJsonValue::fromVariant(it.value()));
        body.insert("filter", filter);
    } else {
        QJsonArray names;
        for (const QString &n : std::as_const(m_selected)) names << n;
        body.insert("names", names);
    }
    m_busy = true;
    m_error.clear();
    emit changed();
    m_api->sendJson("POST", QStringLiteral("/board/batch"), QJsonDocument(body), this, [this, action, arg](const api::Reply &r) {
        m_busy = false;
        if (!r.ok()) {
            fail(r.code, r.message);
            return;
        }
        m_selected.clear();
        m_allMatched = false;
        emit changed();
        emit batchDone(actionText(action, r.json().object().value("changed").toInt(), arg));
        refresh();
    });
}

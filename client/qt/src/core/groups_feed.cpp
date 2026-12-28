#include "core/groups_feed.h"

#include <QHash>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QtConcurrent/QtConcurrentRun>
#include <utility>

namespace {
// a JSON array is a whole list; {"version","groups"} is a groups.snapshot
GroupsFeed::Parsed parseGroups(const QByteArray &body) {
    const QJsonDocument doc = QJsonDocument::fromJson(body);
    if (doc.isArray()) return {api::groupsFromJson(doc.array()), 0};
    const QJsonObject o = doc.object();
    return {api::groupsFromJson(o.value("groups").toArray()), quint64(qMax<qint64>(0, o.value("version").toInteger()))};
}
}  // namespace

GroupsFeed::GroupsFeed(QObject *parent) : QObject(parent) {
    m_gate.setSingleShot(true);
    connect(&m_gate, &QTimer::timeout, this, &GroupsFeed::pump);
    connect(&m_watcher, &QFutureWatcher<Parsed>::finished, this, &GroupsFeed::parseDone);
}

GroupsFeed::~GroupsFeed() { m_watcher.waitForFinished(); }

/**
 * 收下一份 groups, 解析中只留最新一份, 间隔到了才交给模型; 增量流只改本地这份
 * .agents/notes/implemented/bug-fix/2026-12-28-client-big-groups-linear-updates.md
 */
void GroupsFeed::push(const QByteArray &body, bool urgent) {
    m_pending = body;
    m_hasPending = true;
    m_pendingSnapshot = false;
    m_urgent = m_urgent || urgent;
    pump();
}

void GroupsFeed::snapshot(const QByteArray &body) {
    m_pending = body;
    m_hasPending = true;
    m_pendingSnapshot = true;
    m_urgent = true;
    m_version = 0;
    m_queued.clear();
    pump();
}

void GroupsFeed::delta(const QByteArray &body) {
    if (m_watcher.isRunning() || (m_hasPending && m_pendingSnapshot)) {
        // the snapshot this delta follows is still parsing
        if (m_queued.size() < kMaxQueuedDeltas) {
            m_queued << body;
            return;
        }
        m_queued.clear();
    } else if (applyDelta(body)) {
        m_dirty = true;
        pump();
        return;
    }
    m_version = 0;
    emit outOfSync();
}

void GroupsFeed::setShown(bool shown) {
    if (shown == m_shown) return;
    m_shown = shown;
    // back on screen: what arrived while hidden shows now, not after the long interval
    if (shown && m_gate.isActive()) {
        m_gate.stop();
        pump();
    }
}

void GroupsFeed::pump() {
    if (m_watcher.isRunning()) return;
    if (m_hasPending && (!m_gate.isActive() || m_urgent)) {
        m_hasPending = false;
        m_urgent = false;
        m_watcher.setFuture(QtConcurrent::run(parseGroups, std::exchange(m_pending, {})));
        return;
    }
    if (m_dirty && !m_gate.isActive()) publish();
}

void GroupsFeed::parseDone() {
    Parsed result = m_watcher.result();
    m_list = std::move(result.groups);
    m_version = result.version;
    m_dirty = true;
    if (m_hasPending && m_pendingSnapshot) {
        m_version = 0;  // a newer snapshot is waiting; the queued deltas follow that one
    } else if (m_version > 0) {
        for (const QByteArray &body : std::exchange(m_queued, {})) {
            if (applyDelta(body)) continue;
            m_version = 0;
            emit outOfSync();
            break;
        }
    }
    publish();
    if (m_urgent) pump();
}

void GroupsFeed::publish() {
    m_dirty = false;
    emit parsed(m_list);
    m_gate.start(intervalMs());
}

// One groups.delta onto m_list (CLIENT_API §4); false when it does not follow m_version or does not parse.
bool GroupsFeed::applyDelta(const QByteArray &body) {
    QJsonParseError error;
    const QJsonObject o = QJsonDocument::fromJson(body, &error).object();
    if (error.error != QJsonParseError::NoError || m_version == 0 || quint64(o.value("from").toInteger()) != m_version)
        return false;
    QHash<QString, qsizetype> at;
    for (qsizetype i = 0; i < m_list.size(); ++i) at.insert(m_list[i].name, i);
    for (const auto &v : o.value("groups").toArray()) {
        const QJsonObject change = v.toObject();
        const QString name = change.value("name").toString();
        qsizetype row = at.value(name, -1);
        if (row < 0) {
            api::Group fresh;
            fresh.name = name;
            m_list << fresh;
            row = m_list.size() - 1;
            at.insert(name, row);
        }
        api::Group &g = m_list[row];
        if (change.contains("head")) {
            const QJsonObject head = change.value("head").toObject();
            g.type = head.value("type").toString();
            g.now = head.value("now").toString();
            g.hidden = head.value("hidden").toBool();
            g.userHidden = head.value("userHidden").toBool();
            g.icon = head.value("icon").toString();
        }
        if (change.contains("all")) {
            const QJsonArray all = change.value("all").toArray();
            g.all.clear();
            g.all.reserve(all.size());
            for (const auto &m : all) g.all << api::ProxyNode::fromJson(m.toObject());
        } else if (const QJsonArray members = change.value("members").toArray(); !members.isEmpty()) {
            QHash<QString, qsizetype> slot;
            slot.reserve(g.all.size());
            for (qsizetype i = 0; i < g.all.size(); ++i) slot.insert(g.all[i].name, i);
            for (const auto &m : members) {
                const api::ProxyNode node = api::ProxyNode::fromJson(m.toObject());
                if (const qsizetype i = slot.value(node.name, -1); i >= 0) g.all[i] = node;
            }
        }
    }
    if (o.contains("order")) {
        QList<api::Group> ordered;
        for (const auto &v : o.value("order").toArray())
            if (const qsizetype row = at.value(v.toString(), -1); row >= 0) ordered << std::move(m_list[row]);
        m_list = std::move(ordered);
    }
    m_version = quint64(o.value("version").toInteger());
    return true;
}

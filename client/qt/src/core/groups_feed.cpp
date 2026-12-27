#include "core/groups_feed.h"

#include <QJsonArray>
#include <QJsonDocument>
#include <QtConcurrent/QtConcurrentRun>
#include <utility>

namespace {
QList<api::Group> parseGroups(const QByteArray &body) { return api::groupsFromJson(QJsonDocument::fromJson(body).array()); }
}  // namespace

GroupsFeed::GroupsFeed(QObject *parent) : QObject(parent) {
    m_gate.setSingleShot(true);
    connect(&m_gate, &QTimer::timeout, this, &GroupsFeed::pump);
    connect(&m_watcher, &QFutureWatcher<QList<api::Group>>::finished, this, [this] {
        emit parsed(m_watcher.result());
        m_gate.start(intervalMs());
        if (m_urgent) pump();
    });
}

GroupsFeed::~GroupsFeed() { m_watcher.waitForFinished(); }

/**
 * 收下一份 groups, 解析中只留最新一份, 间隔到了才解析
 * .agents/notes/implemented/bug-fix/2026-12-28-client-big-groups-linear-updates.md
 */
void GroupsFeed::push(const QByteArray &body, bool urgent) {
    m_pending = body;
    m_hasPending = true;
    m_urgent = m_urgent || urgent;
    pump();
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
    if (!m_hasPending || m_watcher.isRunning()) return;
    if (m_gate.isActive() && !m_urgent) return;
    m_hasPending = false;
    m_urgent = false;
    m_watcher.setFuture(QtConcurrent::run(parseGroups, std::exchange(m_pending, {})));
}

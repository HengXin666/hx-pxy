#include "core/latency_run.h"

#include <QPointer>

LatencyRun::LatencyRun(QString group, QStringList nodes, int cap, Request request, QObject *parent)
    : QObject(parent),
      m_group(std::move(group)),
      m_queue(std::move(nodes)),
      m_cap(qMax(1, cap)),
      m_request(std::move(request)),
      m_total(int(m_queue.size())) {}

QString LatencyRun::progressText() const { return QStringLiteral("%1/%2").arg(m_done).arg(m_total); }

void LatencyRun::start() {
    if (m_running) return;
    m_running = true;
    pump();
}

void LatencyRun::pump() {
    while (m_running && m_pending.size() < m_cap && !m_queue.isEmpty()) {
        const QString node = m_queue.takeFirst();
        m_pending.insert(node);
        QPointer<LatencyRun> self(this);
        m_request(node, this, [self, node](Outcome o) {
            if (!self || !self->m_running || !self->m_pending.remove(node)) return;  // canceled meanwhile
            ++self->m_done;
            self->m_results.insert(node, o.delay);
            if (o.fatal) {
                self->m_fatal = true;
                self->m_queue.clear();
            } else {
                emit self->result(node, o.delay);
            }
            self->pump();
        });
    }
    if (!m_running) return;
    emit progressed();
    if (m_pending.isEmpty() && m_queue.isEmpty()) finish(false);
}

void LatencyRun::cancel() {
    if (!m_running) return;
    m_queue.clear();
    m_pending.clear();
    finish(true);
}

void LatencyRun::finish(bool canceled) {
    m_running = false;
    emit finished(canceled, m_fatal);
}

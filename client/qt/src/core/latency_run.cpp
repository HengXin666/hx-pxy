#include "core/latency_run.h"

#include <QPointer>
#include <utility>

LatencyRun::LatencyRun(QString group, QStringList nodes, int cap, Request request, QObject *parent)
    : QObject(parent),
      m_group(std::move(group)),
      m_queue(std::move(nodes)),
      m_cap(qMax(1, cap)),
      m_request(std::move(request)),
      m_total(int(m_queue.size())) {}

LatencyRun::LatencyRun(QString group, QStringList nodes, BatchRequest batch, QObject *parent)
    : QObject(parent),
      m_group(std::move(group)),
      m_queue(std::move(nodes)),
      m_cap(1),
      m_batch(std::move(batch)),
      m_total(int(m_queue.size())) {}

QString LatencyRun::progressText() const { return QStringLiteral("%1/%2").arg(m_done).arg(m_total); }

void LatencyRun::setBudget(LatencyBudget *budget) {
    m_budget = budget;
    if (budget) connect(budget, &LatencyBudget::freed, this, [this] { if (m_running) pump(); });
}

void LatencyRun::start() {
    if (m_running) return;
    m_running = true;
    if (m_batch) startBatch();
    else pump();
}

void LatencyRun::startBatch() {
    const QStringList nodes = std::exchange(m_queue, {});
    m_pending = QSet<QString>(nodes.cbegin(), nodes.cend());
    m_total = int(m_pending.size());
    QPointer<LatencyRun> self(this);
    m_batch(
        nodes, this,
        [self](const QString &node, int delay) {
            if (self) self->answer(node, {delay, false});
        },
        [self](bool fatal) {
            if (!self || !self->m_running) return;
            self->m_fatal = fatal;
            self->m_pending.clear();
            self->finish(false);
        });
    if (m_running) emit progressed();
}

void LatencyRun::answer(const QString &node, Outcome o) {
    if (!m_running || !m_pending.remove(node)) return;  // canceled meanwhile, or not asked
    ++m_done;
    m_results.insert(node, o.delay);
    emit result(node, o.delay);
    emit progressed();
}

void LatencyRun::pump() {
    while (m_running && m_pending.size() < m_cap && !m_queue.isEmpty() && (!m_budget || m_budget->take())) {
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
            if (self && self->m_budget) self->m_budget->give();  // other runs may start their next request
            if (self) self->pump();
        });
    }
    if (!m_running) return;
    emit progressed();
    if (m_pending.isEmpty() && m_queue.isEmpty()) finish(false);
}

void LatencyRun::cancel() {
    if (!m_running) return;
    m_queue.clear();
    const int held = int(m_pending.size());
    m_pending.clear();
    finish(true);
    if (m_budget) m_budget->give(held);
}

void LatencyRun::finish(bool canceled) {
    m_running = false;
    emit finished(canceled, m_fatal);
}

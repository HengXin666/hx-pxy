// One streaming latency run over a group's members: at most `cap` requests in flight, each result reported
// the moment it arrives (the tile updates, the header counts "n/m"), cancel drops the queue at once.
// Used by 整组测速 (URL test, cap 8), 优选 (the same, then select), and 真延迟 (cap 1: the daemon holds one
// probe lock). Why client-side: .agents/notes/implemented/feature/2026-12-19-client-latency-streaming.md
#pragma once

#include <QHash>
#include <QObject>
#include <QSet>
#include <QStringList>
#include <functional>

class LatencyRun : public QObject {
    Q_OBJECT
public:
    // Outcome of one request: delay in ms (0 = timeout / failed), fatal stops the whole run (daemon gone, busy).
    struct Outcome {
        int delay = 0;
        bool fatal = false;
    };
    using Done = std::function<void(Outcome)>;
    // Starts one request for `node`; calls done exactly once (or never, when the run was destroyed first).
    using Request = std::function<void(const QString &node, LatencyRun *run, Done done)>;

    LatencyRun(QString group, QStringList nodes, int cap, Request request, QObject *parent = nullptr);

    void start();
    // Stops now: no new requests, pending spinners clear, finished(true); late answers are ignored.
    void cancel();

    QString group() const { return m_group; }
    int done() const { return m_done; }
    int total() const { return m_total; }
    QString progressText() const;
    const QSet<QString> &pending() const { return m_pending; }
    const QHash<QString, int> &results() const { return m_results; }
    bool running() const { return m_running; }

signals:
    void result(const QString &node, int delay);
    void progressed();
    void finished(bool canceled, bool fatal);

private:
    void pump();
    void finish(bool canceled);

    QString m_group;
    QStringList m_queue;
    int m_cap;
    Request m_request;
    QSet<QString> m_pending;
    QHash<QString, int> m_results;
    int m_done = 0, m_total = 0;
    bool m_running = false, m_fatal = false;
};

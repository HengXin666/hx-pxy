// The groups as hx-pxyd describes them, handed to the model at most once per interval: short while the window is
// on screen, long while it is hidden (only the tray menu reads groups then). Two inputs:
// - groups.delta (CLIENT_API §4): a snapshot opens the stream, then only what changed; the feed keeps the list
//   they describe. A version that does not follow on asks for a fresh stream (outOfSync).
// - a whole list (GET /groups, or the `groups` topic of an older daemon): a group of ten thousand members is
//   megabytes of JSON, so whole lists and snapshots parse off the GUI thread and only the newest one waits.
#pragma once

#include <QByteArray>
#include <QFutureWatcher>
#include <QObject>
#include <QTimer>

#include "api/types.h"

class GroupsFeed : public QObject {
    Q_OBJECT
public:
    static constexpr int kShownIntervalMs = 250;
    static constexpr int kHiddenIntervalMs = 3000;
    // deltas that arrive while their snapshot still parses wait in order; more than this asks for a new stream
    static constexpr int kMaxQueuedDeltas = 512;

    struct Parsed {
        QList<api::Group> groups;
        quint64 version = 0;  // 0: a whole list, not a snapshot
    };

    explicit GroupsFeed(QObject *parent = nullptr);
    ~GroupsFeed() override;

    // body is a JSON array of groups; urgent payloads (a profile switch, a first load) skip the interval
    void push(const QByteArray &body, bool urgent = false);
    // the groups.snapshot and groups.delta events
    void snapshot(const QByteArray &body);
    void delta(const QByteArray &body);
    void setShown(bool shown);
    int intervalMs() const { return m_shown ? kShownIntervalMs : kHiddenIntervalMs; }

signals:
    void parsed(const QList<api::Group> &groups);
    // the delta stream skipped a version or sent what does not parse: reopen it for a new snapshot
    void outOfSync();

private:
    void pump();
    void parseDone();
    bool applyDelta(const QByteArray &body);
    void publish();

    QFutureWatcher<Parsed> m_watcher;
    QByteArray m_pending;
    bool m_hasPending = false;
    bool m_pendingSnapshot = false;
    bool m_urgent = false;
    bool m_shown = true;
    QTimer m_gate;  // single shot: the next parse or hand-over may happen when it fires
    QList<api::Group> m_list;
    quint64 m_version = 0;      // of m_list on the delta stream; 0 while there is none
    bool m_dirty = false;       // m_list changed since it was last handed over
    QList<QByteArray> m_queued;  // deltas behind a snapshot that still parses
};

// The `groups` payloads of the event stream and of GET /groups, parsed off the GUI thread: a group of ten
// thousand members is megabytes of JSON and hx-pxyd sends a whole copy after every latency test. Only the
// newest payload waits while a parse runs, and copies are applied at most once per interval, short while the
// window is on screen and long while it is hidden (only the tray menu reads groups then)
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

    explicit GroupsFeed(QObject *parent = nullptr);
    ~GroupsFeed() override;

    // body is a JSON array of groups; urgent payloads (a profile switch, a first load) skip the interval
    void push(const QByteArray &body, bool urgent = false);
    void setShown(bool shown);
    int intervalMs() const { return m_shown ? kShownIntervalMs : kHiddenIntervalMs; }

signals:
    void parsed(const QList<api::Group> &groups);

private:
    void pump();

    QFutureWatcher<QList<api::Group>> m_watcher;
    QByteArray m_pending;
    bool m_hasPending = false;
    bool m_urgent = false;
    bool m_shown = true;
    QTimer m_gate;  // single shot: the next parse may start when it fires
};

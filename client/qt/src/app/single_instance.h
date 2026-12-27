// Single instance over QLocalServer, protocol v2 (app/instance_protocol.h): the first process listens; a later
// launch says hello and either exits (the running one raised its window) or takes over the UI (the running one
// saved its window state and quit its UI only). A v1 peer (no reply) is replaced by SIGTERM after checking that
// it is an hx-pxy-client: it has no handler, so it never runs 退出 and the daemon is not touched.
#pragma once

#include <QObject>

#include "app/instance_protocol.h"

class QLocalServer;

class SingleInstance : public QObject {
    Q_OBJECT
public:
    explicit SingleInstance(const QString &name, QObject *parent = nullptr);

    struct Contact {
        enum Kind {
            NoneRunning, // nobody listens: this process is the instance
            Show,        // the running one raised itself: exit
            Handover,    // the running one handed over its UI and is quitting: wait for peerPid, then listen
            NoReply,     // connected, no reply in time: a v1 instance (or one too busy to answer)
        } kind = NoneRunning;
        qint64 peerPid = 0; // SO_PEERCRED of the listening process, 0 when unknown
    };
    // Blocking, bounded by replyTimeoutMs after connecting. Safe off the GUI thread.
    Contact contact(const instance::Hello &self, int replyTimeoutMs = 500);
    // Starts listening as `self` (what it answers newcomers by); false when the socket could not be claimed,
    // including when a live instance holds it (one that started at the same time): contact it again then.
    bool listen(const instance::Hello &self);
    // Releases the socket now, so a process started right after (self-update restart, handover) can claim it.
    void close();

    static QString defaultName();
    // Waits up to timeoutMs for /proc/<pid> to go away; true when it is gone.
    static bool waitGone(qint64 pid, int timeoutMs);
    // The v1 path: SIGTERM pid when /proc/<pid>/exe is an hx-pxy-client other than us, then waitGone.
    static bool replaceV1(qint64 pid, int timeoutMs);

signals:
    // A newcomer of the same build (or an older one, or a v1 "show"): raise the window.
    void showRequested();
    // A newer build takes over: save the window state, then quit the UI without 退出 (already replied).
    void handoverRequested();

private:
    QString m_name;
    instance::Hello m_self;
    QLocalServer *m_server = nullptr;
};

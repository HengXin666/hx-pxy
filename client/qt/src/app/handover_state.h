// The window's state handed from one client process to the next: the self-update restart and a newer build
// taking over the UI (single_instance.h) write it, the new process reads it once at start. It lives in
// $XDG_RUNTIME_DIR/hx-pxy-handover.json (tmpfs, this user's, gone at logout) and only for a short while.
#pragma once

#include <QRect>
#include <QString>
#include <QStringList>
#include <optional>

struct HandoverState {
    int page = 0;
    bool hidden = false;    // the window was not on screen (in the tray)
    QRect geometry;         // empty: let the window manager place it
    QString remoteTarget;   // the remote hx-pxyd being managed (服务器 page), empty: this machine
    QString fromVersion;    // the version that wrote it, for the "已更新到 vX" toast
    qint64 writtenAtMs = 0; // epoch ms; an old file is ignored

    QByteArray toJson() const;
    static std::optional<HandoverState> fromJson(const QByteArray &json);

    // $XDG_RUNTIME_DIR/hx-pxy-handover.json, else the Qt runtime location
    static QString defaultPath();
    // Written atomically, mode 0600; false when it could not be written.
    bool save(const QString &path) const;
    // Reads and deletes the file; nullopt when absent, malformed or older than maxAgeMs (relative to nowMs).
    static std::optional<HandoverState> take(const QString &path, qint64 nowMs, qint64 maxAgeMs = 120000);
};

// The arguments a restarted client gets: the original ones minus what the handover file now carries (--page),
// so --hidden and --theme survive the self-update restart.
QStringList restartArguments(const QStringList &originalArgsWithoutProgram);

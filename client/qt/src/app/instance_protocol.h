// Single-instance protocol v2 (#109): a client started while another runs says hello with its version and build;
// the running one either raises its window (same build, or the newcomer is older) or hands the UI over to the
// newcomer and quits its own UI, never touching the daemon, the system proxy or TUN. Pure functions here, so the
// decision is unit-tested; single_instance.h carries it out over the local socket.
// v1 (0.3.x before this): the newcomer wrote "show\n" and exited; the running one raised on any line, no reply.
#pragma once

#include <QByteArray>
#include <QString>
#include <optional>

namespace instance {

inline constexpr int kProtocol = 2;

struct Hello {
    int proto = kProtocol;
    QString version; // HXPXY_VERSION
    QString build;   // buildId() of the executable
    qint64 pid = 0;
    bool replace = false; // --replace: take over even from the same build
};

// One line, no trailing newline.
QByteArray encodeHello(const Hello &h);
// nullopt for anything that is not a v2 hello (v1's "show", garbage).
std::optional<Hello> parseHello(const QByteArray &line);

enum class Reply { Show, Handover };
inline QByteArray replyLine(Reply r) { return r == Reply::Handover ? QByteArrayLiteral("handover") : QByteArrayLiteral("show"); }

// What a running instance (selfVersion, selfBuild) answers a newcomer: Handover for --replace, or for a different
// build that is not older (a release update, or a source build of the same version); Show otherwise.
Reply decide(const QString &selfVersion, const QString &selfBuild, const Hello &newcomer);
// Dotted numeric compare ("0.3.15" > "0.3.9"); a leading v and a -suffix are ignored; <0, 0, >0.
int compareVersions(const QString &a, const QString &b);
// Identifies the executable's build without reading it whole: size and modification time ("<size>-<mtime ms>").
// Every AppImage or source build differs; the same file always gives the same id.
QString buildId(const QString &executablePath);
// Whether a /proc/<pid>/exe link target is an hx-pxy-client (a v1 peer may only be signalled when it is).
bool isClientExecutable(const QString &exeLinkTarget);

} // namespace instance

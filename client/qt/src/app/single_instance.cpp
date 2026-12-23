#include "app/single_instance.h"

#include <QDeadlineTimer>
#include <QFile>
#include <QFileInfo>
#include <QLocalServer>
#include <QLocalSocket>
#include <QThread>
#include <csignal>
#include <sys/socket.h>
#include <unistd.h>

namespace {

qint64 peerPid(const QLocalSocket &s) {
    struct ucred cred {};
    socklen_t len = sizeof cred;
    if (::getsockopt(int(s.socketDescriptor()), SOL_SOCKET, SO_PEERCRED, &cred, &len) != 0) return 0;
    return cred.pid;
}

} // namespace

SingleInstance::SingleInstance(const QString &name, QObject *parent) : QObject(parent), m_name(name) {}

QString SingleInstance::defaultName() { return QStringLiteral("hx-pxy-client-%1").arg(::getuid()); }

SingleInstance::Contact SingleInstance::contact(const instance::Hello &self, int replyTimeoutMs) {
    Contact c;
    QLocalSocket s;
    s.connectToServer(m_name);
    if (!s.waitForConnected(300)) return c;
    c.peerPid = peerPid(s);
    // a v1 instance raises on this line too (any line) and never answers
    s.write(instance::encodeHello(self) + '\n');
    s.waitForBytesWritten(300);
    c.kind = Contact::NoReply;
    QDeadlineTimer deadline(replyTimeoutMs);
    while (!s.canReadLine() && !deadline.hasExpired() && s.state() == QLocalSocket::ConnectedState)
        s.waitForReadyRead(int(qMax<qint64>(1, deadline.remainingTime())));
    if (s.canReadLine()) {
        const QByteArray reply = s.readLine().trimmed();
        if (reply == instance::replyLine(instance::Reply::Handover)) c.kind = Contact::Handover;
        else if (reply == instance::replyLine(instance::Reply::Show)) c.kind = Contact::Show;
    }
    s.disconnectFromServer();
    return c;
}

bool SingleInstance::listen(const instance::Hello &self) {
    m_self = self;
    m_server = new QLocalServer(this);
    m_server->setSocketOptions(QLocalServer::UserAccessOption);
    if (!m_server->listen(m_name)) {
        // A stale socket (a crashed or replaced instance): nobody answered contact, so take it over.
        QLocalServer::removeServer(m_name);
        if (!m_server->listen(m_name)) return false;
    }
    connect(m_server, &QLocalServer::newConnection, this, [this] {
        while (QLocalSocket *c = m_server->nextPendingConnection()) {
            connect(c, &QLocalSocket::readyRead, this, [this, c] {
                while (c->canReadLine()) {
                    const std::optional<instance::Hello> hello = instance::parseHello(c->readLine());
                    if (!hello) {
                        emit showRequested(); // v1 newcomer: "show"
                        continue;
                    }
                    const instance::Reply r = instance::decide(m_self.version, m_self.build, *hello);
                    if (r == instance::Reply::Handover) emit handoverRequested(); // saves the state before the reply
                    c->write(instance::replyLine(r) + '\n');
                    c->flush();
                    if (r == instance::Reply::Show) emit showRequested();
                }
            });
            connect(c, &QLocalSocket::disconnected, c, &QObject::deleteLater);
        }
    });
    return true;
}

void SingleInstance::close() {
    if (!m_server) return;
    m_server->close();
    delete m_server;
    m_server = nullptr;
}

bool SingleInstance::waitGone(qint64 pid, int timeoutMs) {
    if (pid <= 1) return true;
    QDeadlineTimer deadline(timeoutMs);
    while (QFileInfo::exists(QStringLiteral("/proc/%1").arg(pid))) {
        if (deadline.hasExpired()) return false;
        QThread::msleep(50);
    }
    return true;
}

bool SingleInstance::replaceV1(qint64 pid, int timeoutMs) {
    if (pid <= 1 || pid == ::getpid()) return false;
    const QString exe = QFile::symLinkTarget(QStringLiteral("/proc/%1/exe").arg(pid));
    if (!instance::isClientExecutable(exe)) return false;
    // no SIGTERM handler in a v1 client: it ends without 退出, so the daemon, proxy and TUN stay as they are
    if (::kill(pid_t(pid), SIGTERM) != 0) return false;
    return waitGone(pid, timeoutMs);
}

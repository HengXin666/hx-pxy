#include "app/single_instance.h"

#include <QLocalServer>
#include <QLocalSocket>
#include <unistd.h>

SingleInstance::SingleInstance(const QString &name, QObject *parent) : QObject(parent), m_name(name) {}

QString SingleInstance::defaultName() { return QStringLiteral("hx-pxy-client-%1").arg(::getuid()); }

bool SingleInstance::notifyRunning(const QByteArray &message) {
    QLocalSocket s;
    s.connectToServer(m_name);
    if (!s.waitForConnected(300)) return false;
    s.write(message + '\n');
    s.waitForBytesWritten(300);
    s.disconnectFromServer();
    return true;
}

bool SingleInstance::listen() {
    m_server = new QLocalServer(this);
    m_server->setSocketOptions(QLocalServer::UserAccessOption);
    if (!m_server->listen(m_name)) {
        // A stale socket from a crashed instance: nobody answered notifyRunning, so take it over.
        QLocalServer::removeServer(m_name);
        if (!m_server->listen(m_name)) return false;
    }
    connect(m_server, &QLocalServer::newConnection, this, [this] {
        while (QLocalSocket *c = m_server->nextPendingConnection()) {
            connect(c, &QLocalSocket::readyRead, this, [this, c] {
                while (c->canReadLine()) emit messageReceived(c->readLine().trimmed());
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

// Single instance over QLocalServer: the first process listens; a later launch tells it to raise its window and exits.
#pragma once

#include <QObject>

class QLocalServer;

class SingleInstance : public QObject {
    Q_OBJECT
public:
    explicit SingleInstance(const QString &name, QObject *parent = nullptr);

    // True when another instance answered (it was asked to show itself); the caller should exit.
    bool notifyRunning(const QByteArray &message = "show");
    // Starts listening; returns false when the socket could not be claimed.
    bool listen();
    // Releases the socket now, so a process started right after (self-update restart) can claim it.
    void close();

    static QString defaultName();

signals:
    void messageReceived(const QByteArray &message);

private:
    QString m_name;
    QLocalServer *m_server = nullptr;
};

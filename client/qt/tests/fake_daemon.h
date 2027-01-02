// A local HTTP server for client tests: answers each request with what `answer` returns for the raw request
// ("METHOD /path HTTP/1.1\r\n...\r\n\r\nbody") and keeps every request it got.
#pragma once

#include <QJsonDocument>
#include <QJsonObject>
#include <QTcpServer>
#include <QTcpSocket>
#include <functional>

struct FakeDaemon {
    struct Answer {
        int status = 200;
        QByteArray body;
        QByteArray revision;
    };
    QTcpServer server;
    QList<QByteArray> requests;
    std::function<Answer(const QByteArray &request)> answer;

    explicit FakeDaemon(QObject *ctx) {
        server.listen(QHostAddress::LocalHost);
        QObject::connect(&server, &QTcpServer::newConnection, ctx, [this] {
            QTcpSocket *s = server.nextPendingConnection();
            auto *buf = new QByteArray;
            QObject::connect(s, &QTcpSocket::readyRead, s, [this, s, buf] {
                *buf += s->readAll();
                const int end = buf->indexOf("\r\n\r\n");
                if (end < 0) return;
                int length = 0;
                for (const QByteArray &line : buf->left(end).split('\n'))
                    if (line.toLower().startsWith("content-length:")) length = line.mid(15).trimmed().toInt();
                if (buf->size() < end + 4 + length) return;
                requests << *buf;
                const Answer a = answer(*buf);
                QByteArray head =
                    "HTTP/1.1 " + QByteArray::number(a.status) + " X\r\nContent-Type: application/json\r\n";
                if (!a.revision.isEmpty()) head += "X-HX-Revision: " + a.revision + "\r\n";
                s->write(head + "Content-Length: " + QByteArray::number(a.body.size()) +
                         "\r\nConnection: close\r\n\r\n" + a.body);
                s->disconnectFromHost();
                buf->clear();
            });
            QObject::connect(s, &QTcpSocket::disconnected, s, [s, buf] {
                delete buf;
                s->deleteLater();
            });
        });
    }
    QString url() const { return QStringLiteral("http://127.0.0.1:%1").arg(server.serverPort()); }
    QList<QByteArray> all(const QByteArray &startsWith) const {
        QList<QByteArray> out;
        for (const auto &r : requests)
            if (r.startsWith(startsWith)) out << r;
        return out;
    }
    QByteArray last(const QByteArray &startsWith) const {
        const auto l = all(startsWith);
        return l.isEmpty() ? QByteArray() : l.last();
    }
    static QJsonObject body(const QByteArray &request) {
        return QJsonDocument::fromJson(request.mid(request.indexOf("\r\n\r\n") + 4)).object();
    }
    static QByteArray header(const QByteArray &request, const QByteArray &name) {
        for (const QByteArray &line : request.left(request.indexOf("\r\n\r\n")).split('\n'))
            if (line.toLower().startsWith(name.toLower() + ":")) return line.mid(name.size() + 1).trimmed();
        return {};
    }
};

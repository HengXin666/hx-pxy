// 终端 page (docs/CLIENT_UNIFY.md §6.3, §8 U6): the shell of a remote hx-pxyd, reached through this machine's
// daemon. The remote's terminal takes a session that passed the remote's own 2FA, which the daemon holds
// (POST /api/v1/remotes/{id}/terminal/session); this client never sees it and sends only its local token.
//
// State: idle -> checking (GET .../api/terminal/status) -> code (the remote wants a TOTP code) -> verifying ->
// connecting -> connected. A dropped socket goes to reconnecting: retry with backoff (1 s doubling to 15 s), each
// retry re-checks the status first, so a lapsed 2FA session lands on code instead of looping. Unrecoverable
// answers (2FA off on the remote, terminal disabled, remote too old) land on failed. A connection with no frame
// for pongTimeout is treated as dead (the path dropped without a FIN) and reconnected.
#pragma once

#include <QElapsedTimer>
#include <QObject>
#include <QTimer>
#include <QUrl>

#include "models/terminal_buffer.h"

class QWebSocket;
namespace api {
class ApiClient;
struct Reply;
}  // namespace api

class RemoteTerminal : public QObject {
    Q_OBJECT
    Q_PROPERTY(QString state READ state NOTIFY stateChanged)
    Q_PROPERTY(QString message READ message NOTIFY stateChanged)
    Q_PROPERTY(QString remoteId READ remoteId NOTIFY stateChanged)
    Q_PROPERTY(QString cwd READ cwd NOTIFY cwdChanged)
    Q_PROPERTY(bool echo READ echo NOTIFY echoChanged)
    Q_PROPERTY(int reconnects READ reconnects NOTIFY stateChanged)
    Q_PROPERTY(TerminalBuffer *screen READ screen CONSTANT)
public:
    struct Timing {
        int keepaliveMs = 10000;
        int pongTimeoutMs = 25000;
        int firstRetryMs = 1000;
        int maxRetryMs = 15000;
    };

    explicit RemoteTerminal(api::ApiClient *main, QObject *parent = nullptr);
    ~RemoteTerminal() override;

    QString state() const { return m_state; }
    QString message() const { return m_message; }
    QString remoteId() const { return m_id; }
    QString cwd() const { return m_cwd; }
    bool echo() const { return m_echo; }
    int reconnects() const { return m_reconnects; }
    TerminalBuffer *screen() const { return m_screen; }
    void setTiming(Timing timing) { m_timing = timing; }

    // Opens the terminal of remote `id` (closing any other).
    Q_INVOKABLE void open(const QString &id);
    Q_INVOKABLE void verify(const QString &code);
    // Raw input to the shell ("\x03" is Ctrl-C); sendLine adds the Enter.
    Q_INVOKABLE void send(const QString &text);
    Q_INVOKABLE void sendLine(const QString &line) { send(line + QLatin1Char('\r')); }
    Q_INVOKABLE void resize(int cols, int rows);
    // Closes the socket; forget also has the daemon drop the remote session, so the next open asks for a code.
    Q_INVOKABLE void close();
    Q_INVOKABLE void forget();

    // ws://<daemon>/api/v1/remotes/{id}/api/terminal/ws from the daemon's http base URL.
    static QUrl socketUrl(const QString &base, const QString &id);
    // Status reply -> next state; public so tests drive it without a daemon.
    void applyStatus(const api::Reply &reply);
    void applyVerify(const api::Reply &reply);

signals:
    void stateChanged();
    void cwdChanged();
    void echoChanged();

private:
    void setState(const QString &state, const QString &message = {});
    void check();
    void connectSocket();
    void scheduleRetry(const QString &why);
    void onText(const QString &text);
    void onDisconnected();
    void sendJson(const QJsonObject &object);
    void sync();

    api::ApiClient *m_main;
    api::ApiClient *m_api;
    QWebSocket *m_socket;
    TerminalBuffer *m_screen;
    QTimer m_keepalive;
    QTimer m_retry;
    QElapsedTimer m_lastFrame;
    Timing m_timing;
    QString m_state = QStringLiteral("idle");
    QString m_message;
    QString m_id;
    QString m_cwd;
    bool m_echo = true;
    bool m_wasConnected = false;  // a later drop is a reconnect, shown as such
    int m_attempt = 0;
    int m_reconnects = 0;
    int m_cols = 100;
    int m_rows = 30;
    quint64 m_generation = 0;  // replies of an earlier open() are ignored
    QString m_forgetting;  // a remote whose session DELETE is in flight: its status check waits for it
};

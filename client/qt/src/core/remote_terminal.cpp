#include "core/remote_terminal.h"

#include <QJsonDocument>
#include <QJsonObject>
#include <QNetworkRequest>
#include <QWebSocket>

#include "api/api_client.h"
#include "core/error_text.h"

using api::ApiClient;
using api::Reply;

namespace {
bool needsCode(const QString &code) { return code.endsWith(QLatin1String("requires_two_factor_verification")); }

// Answers that a retry cannot change: say what to do and stop.
QString fatalText(const QString &code, const QString &message) {
    if (code == QLatin1String("terminal_requires_two_factor") || code == QLatin1String("two_factor_not_enabled") ||
        code == QLatin1String("two_factor_not_configured"))
        return QStringLiteral("远程服务器没有开启 2FA; 先在它的 Web 控制台 设置 → 安全 开启, 终端才会打开");
    if (code == QLatin1String("terminal_disabled")) return QStringLiteral("远程服务器关闭了终端 (HX_PXY_TERMINAL=0)");
    if (code == QLatin1String("remote_terminal_unsupported") || code == QLatin1String("not_found"))
        return QStringLiteral("远程 hx-pxyd 版本过旧, 还没有远程终端; 先在服务器页更新它");
    if (code == QLatin1String("remote_unauthorized")) return QStringLiteral("远程拒绝了 API Key; 在服务器页重新填写");
    Q_UNUSED(message);
    return {};
}
}  // namespace

/**
 * 远程终端: 2FA 在远程完成, 断线按退避重连, 每次重连先查状态
 * .agents/notes/implemented/feature/2026-12-20-remote-terminal.md
 */
RemoteTerminal::RemoteTerminal(ApiClient *main, QObject *parent)
    : QObject(parent), m_main(main), m_api(new ApiClient(this)), m_socket(new QWebSocket(QString(), QWebSocketProtocol::VersionLatest, this)),
      m_screen(new TerminalBuffer(3000, this)) {
    m_api->setPrefix(QStringLiteral("/api/v1"));
    m_retry.setSingleShot(true);
    connect(&m_retry, &QTimer::timeout, this, &RemoteTerminal::check);
    connect(&m_keepalive, &QTimer::timeout, this, [this] {
        if (m_lastFrame.elapsed() > m_timing.pongTimeoutMs) {
            m_socket->abort();  // the path is gone without a FIN; disconnected() takes over
            return;
        }
        sendJson({{"type", "ping"}});
    });
    connect(m_socket, &QWebSocket::connected, this, [this] {
        m_attempt = 0;
        if (m_wasConnected) {
            ++m_reconnects;
            m_screen->notice(QStringLiteral("── 已重新连接 ──"));
        }
        m_wasConnected = true;
        m_lastFrame.start();
        m_keepalive.start(m_timing.keepaliveMs);
        resize(m_cols, m_rows);
        setState(QStringLiteral("connected"));
    });
    connect(m_socket, &QWebSocket::disconnected, this, &RemoteTerminal::onDisconnected);
    // a refused handshake (403, 502) may end without disconnected(); either signal starts one retry
    connect(m_socket, &QWebSocket::errorOccurred, this, [this] {
        if (m_socket->state() == QAbstractSocket::UnconnectedState) onDisconnected();
    });
    connect(m_socket, &QWebSocket::binaryMessageReceived, this, [this](const QByteArray &data) {
        m_lastFrame.start();
        m_screen->feed(data);
    });
    connect(m_socket, &QWebSocket::textMessageReceived, this, &RemoteTerminal::onText);
    connect(m_socket, &QWebSocket::pong, this, [this] { m_lastFrame.start(); });
}

RemoteTerminal::~RemoteTerminal() {
    m_socket->disconnect(this);
    m_socket->abort();
}

QUrl RemoteTerminal::socketUrl(const QString &base, const QString &id) {
    QUrl url(base);
    url.setScheme(url.scheme() == QLatin1String("https") ? QStringLiteral("wss") : QStringLiteral("ws"));
    QString path = url.path();
    while (path.endsWith(QLatin1Char('/'))) path.chop(1);
    url.setPath(path + QStringLiteral("/api/v1/remotes/") + id + QStringLiteral("/api/terminal/ws"));
    return url;
}

void RemoteTerminal::sync() {
    m_api->setBaseUrl(m_main->baseUrl());
    m_api->setToken(m_main->token());
}

void RemoteTerminal::setState(const QString &state, const QString &message) {
    if (state == m_state && message == m_message) return;
    m_state = state;
    m_message = message;
    emit stateChanged();
}

void RemoteTerminal::open(const QString &id) {
    if (id == m_id && (m_state == QLatin1String("connected") || m_state == QLatin1String("connecting"))) return;
    close();
    m_id = id;
    m_wasConnected = false;
    m_reconnects = 0;
    m_attempt = 0;
    m_screen->clear();
    if (m_id.isEmpty()) return;
    setState(QStringLiteral("checking"));
    check();
}

void RemoteTerminal::check() {
    // forget() then open(): the DELETE and this GET may run on parallel connections; ask only after the daemon
    // dropped the session, else the reopen finds it still held and connects without a code
    if (m_id.isEmpty() || m_id == m_forgetting) return;
    sync();
    const quint64 generation = m_generation;
    m_api->get(QStringLiteral("/remotes/%1/api/terminal/status").arg(ApiClient::seg(m_id)), this,
               [this, generation](const Reply &r) {
                   if (generation == m_generation) applyStatus(r);
               });
}

void RemoteTerminal::applyStatus(const Reply &r) {
    const bool retrying = m_state == QLatin1String("reconnecting");
    if (r.ok()) {
        const QJsonObject status = r.json().object();
        if (!status.value("enabled").toBool(true)) return setState(QStringLiteral("failed"), fatalText("terminal_disabled", {}));
        if (!status.value("two_factor_enabled").toBool(true)) return setState(QStringLiteral("failed"), fatalText("terminal_requires_two_factor", {}));
        if (!status.value("two_factor_verified").toBool()) return setState(QStringLiteral("code"));
        return connectSocket();
    }
    if (needsCode(r.code)) return setState(QStringLiteral("code"), retrying ? QStringLiteral("远程的 2FA 会话已过期, 重新输入验证码") : QString());
    if (const QString fatal = fatalText(r.code, r.message); !fatal.isEmpty()) return setState(QStringLiteral("failed"), fatal);
    if (retrying || m_wasConnected) return scheduleRetry(errtext::forCode(r.code, r.message));
    setState(QStringLiteral("failed"), errtext::forCode(r.code, r.message));
}

void RemoteTerminal::verify(const QString &code) {
    if (m_id.isEmpty()) return;
    sync();
    setState(QStringLiteral("verifying"));
    const quint64 generation = m_generation;
    m_api->sendJson("POST", QStringLiteral("/remotes/%1/terminal/session").arg(ApiClient::seg(m_id)),
                    QJsonDocument(QJsonObject{{"code", code.trimmed()}}), this,
                    [this, generation](const Reply &r) {
                        if (generation == m_generation) applyVerify(r);
                    },
                    false);
}

void RemoteTerminal::applyVerify(const Reply &r) {
    if (r.ok()) return connectSocket();
    if (r.code == QLatin1String("invalid_two_factor_code")) return setState(QStringLiteral("code"), QStringLiteral("验证码不对, 用远程服务器的验证器再试"));
    if (r.code == QLatin1String("two_factor_locked_out")) return setState(QStringLiteral("code"), QStringLiteral("错误次数太多, 稍后再试"));
    if (const QString fatal = fatalText(r.code, r.message); !fatal.isEmpty()) return setState(QStringLiteral("failed"), fatal);
    setState(QStringLiteral("code"), errtext::forCode(r.code, r.message));
}

void RemoteTerminal::connectSocket() {
    if (m_state != QLatin1String("reconnecting")) setState(QStringLiteral("connecting"));
    QNetworkRequest request(socketUrl(m_main->baseUrl(), m_id));
    if (!m_main->token().isEmpty()) request.setRawHeader("Authorization", "Bearer " + m_main->token());
    m_socket->open(request);
}

void RemoteTerminal::onDisconnected() {
    m_keepalive.stop();
    if (m_id.isEmpty() || m_retry.isActive()) return;  // close(), or the other signal of the same drop
    if (m_state == QLatin1String("connected")) m_screen->notice(QStringLiteral("── 连接断开, 正在重连… ──"));
    scheduleRetry(m_socket->errorString());
}

void RemoteTerminal::scheduleRetry(const QString &why) {
    const int delay = qMin(m_timing.maxRetryMs, m_timing.firstRetryMs << qMin(m_attempt, 8));
    ++m_attempt;
    setState(QStringLiteral("reconnecting"), why);
    m_retry.start(delay);
}

void RemoteTerminal::onText(const QString &text) {
    m_lastFrame.start();
    const QJsonObject message = QJsonDocument::fromJson(text.toUtf8()).object();
    const QString type = message.value("type").toString();
    if (type == QLatin1String("cwd")) {
        const QString cwd = message.value("cwd").toString();
        // report it back like the Web console, so a reconnect resumes in this directory
        sendJson({{"type", "cwd"}, {"cwd", cwd}});
        if (cwd != m_cwd) {
            m_cwd = cwd;
            emit cwdChanged();
        }
    } else if (type == QLatin1String("mode")) {
        const bool echo = message.value("echo").toBool(true);
        if (echo != m_echo) {
            m_echo = echo;
            emit echoChanged();
        }
    }
}

void RemoteTerminal::sendJson(const QJsonObject &object) {
    if (m_socket->state() != QAbstractSocket::ConnectedState) return;
    m_socket->sendTextMessage(QString::fromUtf8(QJsonDocument(object).toJson(QJsonDocument::Compact)));
}

void RemoteTerminal::send(const QString &text) { sendJson({{"type", "input"}, {"data", text}}); }

void RemoteTerminal::resize(int cols, int rows) {
    m_cols = qBound(20, cols, 500);
    m_rows = qBound(5, rows, 200);
    sendJson({{"type", "resize"}, {"cols", m_cols}, {"rows", m_rows}});
}

void RemoteTerminal::close() {
    ++m_generation;
    m_retry.stop();
    m_keepalive.stop();
    m_id.clear();
    m_socket->close();
    m_socket->abort();
    setState(QStringLiteral("idle"));
}

void RemoteTerminal::forget() {
    const QString id = m_id;
    close();
    if (id.isEmpty()) return;
    sync();
    m_forgetting = id;
    m_api->del(QStringLiteral("/remotes/%1/terminal/session").arg(ApiClient::seg(id)), this,
               [this, id](const Reply &) {
                   if (m_forgetting != id) return;
                   m_forgetting.clear();
                   if (m_id == id && m_state == QLatin1String("checking")) check();
               },
               false);
}

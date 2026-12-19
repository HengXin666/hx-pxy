// 终端 page without a daemon: the line renderer (carriage return, backspace, the erase and cursor sequences a shell's
// line editor sends, colours and OSC dropped, input split mid-character and mid-sequence, clear, the line cap), the
// socket URL, what each status / verify answer leads to (code, failed, connect), and the remote update's request.
// With HXPXY_MOCK_URL / HXPXY_MOCK_TOKEN_FILE set it runs against the mock: 2FA (wrong code, then 123456), a command,
// the directory report, a dropped connection that reconnects by itself into the same directory, and an update that
// moves the remote's version.
#include <QFile>
#include <QJsonDocument>
#include <QJsonObject>
#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <QSignalSpy>
#include <QTest>

#include "api/api_client.h"
#include "core/remote_terminal.h"
#include "core/server_remotes.h"
#include "models/terminal_buffer.h"

namespace {
api::Reply reply(int status, const QByteArray &body) {
    api::Reply r;
    r.status = status;
    r.body = body;
    if (!r.ok()) api::Reply::parseError(body, &r.code, &r.message);
    return r;
}

QByteArray readToken(const QByteArray &envName) {
    QFile f(QString::fromLocal8Bit(qgetenv(envName.constData())));
    return f.open(QIODevice::ReadOnly) ? f.readAll().trimmed() : QByteArray();
}

bool screenHas(const TerminalBuffer *screen, const QString &text) {
    for (const QString &line : screen->lines())
        if (line.contains(text)) return true;
    return false;
}
}  // namespace

class TestRemoteTerminal : public QObject {
    Q_OBJECT
private slots:
    void bufferLines() {
        TerminalBuffer b;
        b.feed("hello\r\nworld");
        QCOMPARE(b.lines(), QStringList({"hello", "world"}));
        b.feed("\r\n");
        QCOMPARE(b.count(), 3);
        QCOMPARE(b.lines().last(), QString());
    }

    void bufferLineEditing() {
        TerminalBuffer b;
        b.feed("$ lss\b \b");  // bash erasing a typo
        QCOMPARE(b.lines().last(), QString("$ ls "));
        b.feed("\x1b[K -la");  // the cursor sits after "ls": erase to end of line, then type
        QCOMPARE(b.lines().last(), QString("$ ls -la"));
        b.feed("\r$ pwd\x1b[K");  // redraw from column 0
        QCOMPARE(b.lines().last(), QString("$ pwd"));
        b.feed("\x1b[2D\x1b[1P");  // cursor left 2, delete 1
        QCOMPARE(b.lines().last(), QString("$ pd"));
        b.feed("\x1b[1@w");
        QCOMPARE(b.lines().last(), QString("$ pwd"));
        b.feed("\ta");
        QCOMPARE(b.lines().last(), QString("$ pwd   a"));
    }

    void bufferDropsColoursAndOsc() {
        TerminalBuffer b;
        b.feed("\x1b]0;root@tokyo: ~\x07\x1b[?2004h\x1b[01;32mroot@tokyo\x1b[00m:\x1b[01;34m~\x1b[00m# ");
        QCOMPARE(b.lines().last(), QString("root@tokyo:~# "));
        b.feed("\x1b]7;file://tokyo/srv\x1b\\x\x1b(Bz");
        QCOMPARE(b.lines().last(), QString("root@tokyo:~# xz"));
    }

    void bufferSplitInput() {
        TerminalBuffer b;
        const QByteArray text = QStringLiteral("目录 ok").toUtf8();
        b.feed(text.left(2));
        b.feed(text.mid(2, 3));
        b.feed(text.mid(5));
        QCOMPARE(b.lines().last(), QString("目录 ok"));
        b.feed("\x1b[3");
        b.feed("1mred\x1b");
        b.feed("[0m!");
        QCOMPARE(b.lines().last(), QString("目录 okred!"));
    }

    void bufferClearNoticeAndCap() {
        TerminalBuffer b(5);
        b.feed("a\nb\nc");
        b.feed("\x1b[H\x1b[2J$ ");
        QCOMPARE(b.lines(), QStringList({"$ "}));
        b.notice("── 已重新连接 ──");
        QCOMPARE(b.lines(), QStringList({"$ ", "── 已重新连接 ──", ""}));
        QCOMPARE(b.data(b.index(1), TerminalBuffer::NoticeRole).toBool(), true);
        b.feed("1\n2\n3\n4\n5\n6");
        QCOMPARE(b.count(), 5);
        QCOMPARE(b.lines().last(), QString("6"));
    }

    void socketUrl() {
        QCOMPARE(RemoteTerminal::socketUrl("http://127.0.0.1:19090", "remote-a1").toString(),
                 QString("ws://127.0.0.1:19090/api/v1/remotes/remote-a1/api/terminal/ws"));
        QCOMPARE(RemoteTerminal::socketUrl("https://pxy.example.com/base/", "r").toString(),
                 QString("wss://pxy.example.com/base/api/v1/remotes/r/api/terminal/ws"));
    }

    void statusAnswers() {
        api::ApiClient main;
        RemoteTerminal t(&main);
        t.applyStatus(reply(403, R"({"error":{"code":"remote_terminal_requires_two_factor_verification"}})"));
        QCOMPARE(t.state(), QString("code"));
        t.applyStatus(reply(200, R"({"enabled":true,"two_factor_enabled":true,"two_factor_verified":false})"));
        QCOMPARE(t.state(), QString("code"));
        t.applyStatus(reply(403, R"({"error":{"code":"terminal_requires_two_factor"}})"));
        QCOMPARE(t.state(), QString("failed"));
        QVERIFY(t.message().contains("2FA"));
        t.applyStatus(reply(200, R"({"enabled":false})"));
        QCOMPARE(t.state(), QString("failed"));
        t.applyStatus(reply(502, R"({"error":{"code":"remote_terminal_unsupported"}})"));
        QVERIFY(t.message().contains("版本过旧"));
        t.applyStatus(reply(502, R"({"error":{"code":"remote_unreachable","message":"dial tcp: refused"}})"));
        QCOMPARE(t.state(), QString("failed"));  // never connected: say why instead of retrying forever
        QVERIFY(t.message().contains("refused"));
    }

    void verifyAnswers() {
        api::ApiClient main;
        RemoteTerminal t(&main);
        t.applyVerify(reply(422, R"({"error":{"code":"invalid_two_factor_code"}})"));
        QCOMPARE(t.state(), QString("code"));
        QVERIFY(t.message().contains("验证码不对"));
        t.applyVerify(reply(429, R"({"error":{"code":"two_factor_locked_out"}})"));
        QCOMPARE(t.state(), QString("code"));
        t.applyVerify(reply(409, R"({"error":{"code":"two_factor_not_enabled"}})"));
        QCOMPARE(t.state(), QString("failed"));
    }

    void againstMock() {
        const QByteArray url = qgetenv("HXPXY_MOCK_URL");
        if (url.isEmpty() || qgetenv("HXPXY_MOCK_TOKEN_FILE").isEmpty()) QSKIP("HXPXY_MOCK_URL / HXPXY_MOCK_TOKEN_FILE not set");
        api::ApiClient main;
        main.setBaseUrl(QString::fromUtf8(url));
        main.setToken(readToken("HXPXY_MOCK_TOKEN_FILE"));
        QNetworkAccessManager nam;
        auto post = [&](const QString &path) {
            QNetworkRequest request(QUrl(QString::fromUtf8(url) + path));
            request.setRawHeader("Authorization", "Bearer " + main.token());
            QNetworkReply *r = nam.post(request, QByteArray());
            QTRY_VERIFY_WITH_TIMEOUT(r->isFinished(), 3000);
            r->deleteLater();
        };
        post("/mock/terminal/reset");

        RemoteTerminal t(&main);
        t.setTiming({1000, 3000, 200, 1000});
        t.open("remote-tokyo");
        QTRY_COMPARE_WITH_TIMEOUT(t.state(), QString("code"), 3000);
        t.verify("000000");
        QTRY_VERIFY_WITH_TIMEOUT(t.state() == "code" && t.message().contains("验证码不对"), 3000);
        t.verify("123456");
        QTRY_COMPARE_WITH_TIMEOUT(t.state(), QString("connected"), 3000);
        QTRY_VERIFY_WITH_TIMEOUT(screenHas(t.screen(), "root@tokyo:~# "), 3000);
        t.sendLine("cd /srv/hx-pxy");
        QTRY_COMPARE_WITH_TIMEOUT(t.cwd(), QString("/srv/hx-pxy"), 3000);
        t.sendLine("echo hello");
        QTRY_VERIFY_WITH_TIMEOUT(t.screen()->lines().contains("hello"), 3000);

        post("/mock/terminal/drop");  // the mock cuts every terminal connection
        QTRY_COMPARE_WITH_TIMEOUT(t.state(), QString("reconnecting"), 3000);
        QTRY_COMPARE_WITH_TIMEOUT(t.state(), QString("connected"), 5000);
        QCOMPARE(t.reconnects(), 1);
        QVERIFY(screenHas(t.screen(), "已重新连接"));
        t.sendLine("pwd");
        QTRY_VERIFY_WITH_TIMEOUT(t.screen()->lines().contains("/srv/hx-pxy"), 3000);

        t.forget();
        QCOMPARE(t.state(), QString("idle"));
        t.open("remote-tokyo");
        QTRY_COMPARE_WITH_TIMEOUT(t.state(), QString("code"), 3000);  // the daemon dropped the session
        t.close();

        ServerRemotes remotes(&main);
        remotes.setUpdateTiming(200, 5000);
        remotes.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(remotes.remotes()->rowOf("remote-tokyo") >= 0 && !remotes.loading(), 5000);
        const int row = remotes.remotes()->rowOf("remote-tokyo");
        QTRY_COMPARE_WITH_TIMEOUT(remotes.remotes()->at(row).value("version").toString(), QString("1.9.0"), 3000);
        QSignalSpy result(&remotes, &ServerRemotes::result);
        remotes.update("remote-tokyo");
        QTRY_COMPARE_WITH_TIMEOUT(result.count(), 1, 6000);
        QCOMPARE(result.at(0).at(0).toString(), QString("已更新 1.9.0 → 1.9.1"));
        QCOMPARE(result.at(0).at(1).toBool(), false);
        QCOMPARE(remotes.remotes()->at(remotes.remotes()->rowOf("remote-tokyo")).value("updating").toBool(), false);
        post("/mock/terminal/reset");
    }
};

QTEST_GUILESS_MAIN(TestRemoteTerminal)
#include "test_remote_terminal.moc"

// 服务器 page and the connection target without a daemon: remote rows (status light, address, data plane, today's
// traffic, masked key), test result text per failure code, the add form's checks and POST body, and the target
// switch moving every server page to /api/v1/remotes/{id}/api while the registry stays local and the local token
// never goes to a remote host. With HXPXY_MOCK_URL / HXPXY_MOCK_TOKEN_FILE set the mock case runs the page against
// the mock daemon; with HXPXY_REMOTES_URL / HXPXY_REMOTES_TOKEN_FILE (a real hx-pxyd and its API key, with at least
// one reachable remote registered) the last case switches to a real remote and lists its nodes through the daemon.
// JSON fixtures escape "/" as "\/": moc reads "//" inside a raw string as a comment and skips the class
#include <QFile>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTest>

#include "api/api_client.h"
#include "core/server_nodes.h"
#include "core/server_relay.h"
#include "core/server_remotes.h"
#include "models/remote_rows.h"
#include "models/server_node_model.h"

namespace {
QJsonArray arr(const char *json) { return QJsonDocument::fromJson(json).array(); }
QJsonObject obj(const char *json) { return QJsonDocument::fromJson(json).object(); }

const char *kRemotes = R"json([
 {"id":"r1","name":"东京","transport":"https","url":"https:\/\/pxy.example.com","api_key_masked":"hxk_****9f2c",
  "last_test":{"ok":true,"latency_ms":48,"version":"1.9.0","profile":"server","features":["nodes","listeners"],
   "dataplane":{"state":"running","running":true,"version":"Mihomo Meta v1.19.29 linux amd64 with go1.24"},
   "today":{"upload_bytes":1048576,"download_bytes":5368709120}}},
 {"id":"r2","name":"NAS","transport":"ssh","api_key_masked":"",
  "ssh":{"host":"nas","user":"hx","port":2222,"remote_port":19090}},
 {"id":"r3","name":"旧机","transport":"https","url":"https:\/\/old.example.com","api_key_masked":"hxk_****0001",
  "last_test":{"ok":false,"code":"unauthorized","message":"remote rejected the API key (401)","latency_ms":30}}])json";

QVariant role(const KeyedRowModel *m, int row, const char *name) { return row < 0 ? QVariant() : m->at(row).value(name); }

QByteArray readToken(const QByteArray &envName) {
    QFile f(QString::fromLocal8Bit(qgetenv(envName.constData())));
    return f.open(QIODevice::ReadOnly) ? f.readAll().trimmed() : QByteArray();
}
}  // namespace

class TestRemotesPage : public QObject {
    Q_OBJECT
private slots:
    void rows() {
        const QJsonArray items = arr(kRemotes);
        const QVariantMap ok = remoterows::row(items.at(0).toObject(), "r1");
        QCOMPARE(ok.value("status").toString(), QString("ok"));
        QCOMPARE(ok.value("statusText").toString(), QString("在线 · 48 ms"));
        QCOMPARE(ok.value("dataplaneText").toString(), QString("运行中 · v1.19.29"));
        QCOMPARE(ok.value("todayText").toString(), QString("↑ 1.00 MB  ↓ 5.00 GB"));
        QCOMPARE(ok.value("keyMasked").toString(), QString("hxk_****9f2c"));
        QCOMPARE(ok.value("publicBase").toString(), QString("https://pxy.example.com"));
        QVERIFY(ok.value("current").toBool());
        QCOMPARE(ok.value("features").toStringList(), QStringList({"nodes", "listeners"}));

        const QVariantMap ssh = remoterows::row(items.at(1).toObject(), "r1");
        QCOMPARE(ssh.value("status").toString(), QString("unknown"));
        QCOMPARE(ssh.value("statusText").toString(), QString("未测试"));
        QCOMPARE(ssh.value("address").toString(), QString("hx@nas:2222 → 127.0.0.1:19090"));
        QCOMPARE(ssh.value("transportText").toString(), QString("SSH 隧道"));
        QVERIFY(ssh.value("publicBase").toString().isEmpty());
        QVERIFY(!ssh.value("current").toBool());

        const QVariantMap refused = remoterows::row(items.at(2).toObject(), {});
        QCOMPARE(refused.value("status").toString(), QString("error"));
        QVERIFY(refused.value("statusText").toString().startsWith("API Key 被拒绝"));
        QVERIFY(remoterows::codeText("version_skew", {}).contains("升级"));
        QVERIFY(remoterows::codeText("tls_error", "x509: unknown authority").contains("x509"));
        QVERIFY(remoterows::codeText("unreachable", "ssh exited").startsWith("连不上"));
    }

    void formAndBody() {
        QVariantMap https{{"name", "东京"}, {"transport", "https"}, {"url", "https://pxy.example.com"}, {"apiKey", " hxk_abc "}};
        QVERIFY(remoterows::formError(https).isEmpty());
        const QJsonObject body = remoterows::createBody(https);
        QCOMPARE(body.value("transport").toString(), QString("https"));
        QCOMPARE(body.value("api_key").toString(), QString("hxk_abc"));
        QVERIFY(!body.contains("ssh"));
        https["url"] = "http://pxy.example.com";
        QVERIFY(remoterows::formError(https).contains("https"));
        https["url"] = "http://127.0.0.1:19092";
        QVERIFY(remoterows::formError(https).isEmpty());
        https["apiKey"] = "a b";
        QVERIFY(!remoterows::formError(https).isEmpty());

        QVariantMap ssh{{"name", "NAS"}, {"transport", "ssh"}, {"host", "nas"}, {"port", ""}, {"user", "hx"},
                        {"identityFile", "~/.ssh/id_ed25519"}, {"remotePort", ""}, {"apiKey", ""}};
        QVERIFY(remoterows::formError(ssh).isEmpty());
        const QJsonObject sshBody = remoterows::createBody(ssh);
        QCOMPARE(sshBody.value("transport").toString(), QString("ssh"));
        QVERIFY(!sshBody.contains("api_key"));
        const QJsonObject target = sshBody.value("ssh").toObject();
        QCOMPARE(target.value("host").toString(), QString("nas"));
        QVERIFY(!target.contains("port"));         // ~/.ssh/config decides
        QVERIFY(!target.contains("remote_port"));  // the daemon defaults to 19090
        QCOMPARE(target.value("identity_file").toString(), QString("~/.ssh/id_ed25519"));
        for (const auto &[key, value] : {std::pair{"host", "-oProxyCommand=x"}, {"user", "-l"}, {"identityFile", "id_rsa"},
                                          {"port", "70000"}, {"host", "a b"}}) {
            QVariantMap bad = ssh;
            bad[key] = value;
            QVERIFY2(!remoterows::formError(bad).isEmpty(), key);
        }
        QVERIFY(!remoterows::formError({{"transport", "https"}, {"url", "https://x"}}).isEmpty());  // no name
    }

    void targetMovesServerPagesOnly() {
        api::ApiClient main;
        main.setBaseUrl("http://127.0.0.1:19090");
        main.setToken("local-token");
        ServerRemotes remotes(&main);
        QSignalSpy changed(&remotes, &ServerRemotes::targetChanged);
        remotes.applyLocalInfo(obj(R"({"features":["nodes","remotes"]})"));
        QVERIFY(remotes.has("nodes"));
        QVERIFY(!remotes.has("residential"));
        remotes.applyRemotes(arr(kRemotes));
        QCOMPARE(remotes.remotes()->rowCount(), 3);
        QVERIFY(!remotes.useRemote("r3"));  // its last test failed
        QVERIFY(!remotes.useRemote("r2"));  // never tested
        QVERIFY(!remotes.remote());

        QVERIFY(remotes.useRemote("r1"));
        QVERIFY(remotes.remote());
        QCOMPARE(remotes.targetName(), QString("东京"));
        QCOMPARE(remotes.features(), QStringList({"nodes", "listeners"}));
        QVERIFY(remotes.has("listeners"));
        QVERIFY(role(remotes.remotes(), remotes.remotes()->rowOf("r1"), "current").toBool());
        QCOMPARE(main.serverPrefix(), QString("/api/v1/remotes/r1/api"));
        QCOMPARE(main.serverPublicBase(), QString("https://pxy.example.com"));

        api::ApiClient page;
        page.followServer(main);
        QCOMPARE(page.request("/nodes").url().toString(), QString("http://127.0.0.1:19090/api/v1/remotes/r1/api/nodes"));
        QCOMPARE(page.request("/nodes").rawHeader("Authorization"), QByteArray("Bearer local-token"));

        // a remote deleted elsewhere drops the target back to this machine
        remotes.applyRemotes(arr(R"([{"id":"r2","name":"NAS","transport":"ssh","ssh":{"host":"nas","remote_port":19090}}])"));
        QVERIFY(!remotes.remote());
        QCOMPARE(main.serverPrefix(), QString("/api/v1"));
        QCOMPARE(main.serverPublicBase(), QString("http://127.0.0.1:19090"));
        QCOMPARE(changed.count(), 3);  // local features, switch, switch back
    }

    void noRowCarriesTheKey() {
        api::ApiClient main;
        ServerRemotes remotes(&main);
        remotes.applyRemotes(arr(kRemotes));
        QSignalSpy added(&remotes, &ServerRemotes::added);
        remotes.add({{"name", ""}, {"transport", "https"}, {"url", "https://x"}, {"apiKey", "hxk_secret"}});
        QCOMPARE(added.count(), 1);  // refused locally, nothing sent
        QVERIFY(!added.at(0).at(0).toBool());
        for (const QVariantMap &row : remotes.remotes()->rows()) {
            for (const QVariant &v : row) QVERIFY(!v.toString().contains("hxk_secret"));
        }
    }

    void againstTheMockDaemon() {
        const QByteArray url = qgetenv("HXPXY_MOCK_URL");
        if (url.isEmpty() || qgetenv("HXPXY_MOCK_TOKEN_FILE").isEmpty()) QSKIP("HXPXY_MOCK_URL / HXPXY_MOCK_TOKEN_FILE not set");
        api::ApiClient main;
        main.setBaseUrl(QString::fromLatin1(url));
        main.setToken(readToken("HXPXY_MOCK_TOKEN_FILE"));
        ServerRemotes remotes(&main);
        remotes.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(remotes.remotes()->rowOf("remote-tokyo") >= 0 && !remotes.loading(), 5000);
        QTRY_COMPARE_WITH_TIMEOUT(role(remotes.remotes(), remotes.remotes()->rowOf("remote-old"), "status").toString(), QString("error"), 3000);
        QSignalSpy result(&remotes, &ServerRemotes::result);
        remotes.switchTo("remote-old");
        QTRY_COMPARE_WITH_TIMEOUT(result.count(), 1, 3000);
        QVERIFY(!remotes.remote());
        remotes.switchTo("remote-tokyo");
        QTRY_VERIFY_WITH_TIMEOUT(remotes.remote(), 3000);
        ServerRelay relay(&main);  // follows the target: the mock answers the passthrough with its own routes
        relay.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(relay.services()->rowOf("l_1") >= 0 && !relay.loading(), 5000);
        QSignalSpy added(&remotes, &ServerRemotes::added);
        remotes.add({{"name", "法兰克福"}, {"transport", "ssh"}, {"host", "fra"}, {"apiKey", "hxk_secretsecret"}});
        QTRY_COMPARE_WITH_TIMEOUT(added.count(), 1, 3000);
        QVERIFY(added.at(0).at(0).toBool());
        const int row = remotes.remotes()->rowOf(remotes.remotes()->idAt(remotes.remotes()->rowCount() - 1));
        QCOMPARE(role(remotes.remotes(), row, "keyMasked").toString(), QString("hxk_****cret"));
        remotes.remove(remotes.remotes()->idAt(row));
        QTRY_COMPARE_WITH_TIMEOUT(remotes.remotes()->rowCount(), 3, 3000);
        remotes.switchLocal();
        QCOMPARE(main.serverPrefix(), QString("/api/v1"));
    }

    void againstARealDaemon() {
        const QByteArray url = qgetenv("HXPXY_REMOTES_URL");
        if (url.isEmpty() || qgetenv("HXPXY_REMOTES_TOKEN_FILE").isEmpty())
            QSKIP("HXPXY_REMOTES_URL / HXPXY_REMOTES_TOKEN_FILE not set");
        api::ApiClient main;
        main.setBaseUrl(QString::fromLatin1(url));
        main.setToken(readToken("HXPXY_REMOTES_TOKEN_FILE"));
        ServerRemotes remotes(&main);
        remotes.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(remotes.remotes()->rowCount() > 0 && !remotes.loading(), 5000);
        const QString id = remotes.remotes()->idAt(0);
        remotes.switchTo(id);
        QTRY_VERIFY_WITH_TIMEOUT(remotes.remote(), 30000);
        QVERIFY(remotes.has("nodes"));
        ServerNodes nodes(&main);
        nodes.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(nodes.nodes()->rowCount() > 0, 30000);
        remotes.switchLocal();
    }
};

QTEST_GUILESS_MAIN(TestRemotesPage)
#include "test_remotes_page.moc"

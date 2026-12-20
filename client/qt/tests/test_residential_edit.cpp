// 节点 · 住宅 tab dialogs without a daemon: provider forms from a preset and from an existing provider (secrets
// start empty), the local checks the Web console makes, POST / PUT bodies that leave untyped secrets out, channel
// forms and bodies for create and edit, and a refused form that sends nothing. With HXPXY_MOCK_URL /
// HXPXY_MOCK_TOKEN_FILE set (see test_backend_live) the last case creates and edits both against the mock daemon.
// JSON fixtures escape "/" as "\/": moc reads "//" inside a raw string as a comment and skips the class
#include <QFile>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTest>

#include "api/api_client.h"
#include "core/server_residential.h"
#include "models/residential_form.h"

namespace {
QJsonObject obj(const char *json) { return QJsonDocument::fromJson(json).object(); }

const char *kPreset = R"({"vendor":"bestproxy","label":"BestProxy","protocol":"http","gateway_host":"proxy.bestproxy.com",
 "gateway_port":2312,"username_template":"{user}_area-{region}_life-{ttl}_session-{session}","rotation_mode":"session-template",
 "session_ttl_seconds":60,"verified":true})";
const char *kProvider = R"({"id":"rp_1","name":"BestProxy 美国","vendor":"bestproxy","protocol":"socks5",
 "gateway_host":"gw.example","gateway_port":1080,"upstream_proxy_group_id":"g1","api_url_configured":false,
 "worker_url_configured":false,"api_proxy_configured":true,"username_template":"{user}-session-{session}",
 "rotation_mode":"session-template","session_ttl_seconds":600,"max_concurrent_sessions":10,"session_expiry_policy":"expire",
 "default_region":"us","default_region_mode":"fixed","credentials_configured":true,"enabled":true,"version":3})";
const char *kChannel = R"({"id":"rc_1","name":"美国住宅","provider_id":"rp_1","provider_name":"BestProxy 美国",
 "providers":[{"id":"rp_1","name":"BestProxy 美国"},{"id":"rp_2","name":"CF"}],"mode":"sticky","region_mode":"application-random",
 "random_regions":["jp","sg"],"endpoint":{"kind":"vless","bind_address":"127.0.0.1","port":30101},
 "public_endpoint":{"host":"res.example.com","port":443,"tls":true},"session_count":4,"idle_release_seconds":30,
 "preallocate":true,"enabled":true,"version":2})";
}  // namespace

class TestResidentialEdit : public QObject {
    Q_OBJECT
private slots:
    void regionListSplitsAndDedups() {
        QCOMPARE(resform::regionList(" US, jp gb,US ,, "), (QStringList{"US", "jp", "gb"}));
        QVERIFY(resform::regionList("  ").isEmpty());
    }

    void presetFillsTheGatewayAndCreateNeedsALogin() {
        QVariantMap f = resform::applyPreset(resform::providerForm(), obj(kPreset), "bestproxy");
        QCOMPARE(f.value("gatewayHost").toString(), QString("proxy.bestproxy.com"));
        QCOMPARE(f.value("gatewayPort").toString(), QString("2312"));
        QCOMPARE(f.value("region").toString(), QString("US"));
        QCOMPARE(f.value("sessionTtl").toString(), QString("60"));
        f.insert("name", "主账号");
        QCOMPARE(resform::providerProblem(f), QString("账密网关模式需要填写用户名和密码"));
        f.insert("username", "u1");
        f.insert("password", "s3cret");
        QVERIFY(resform::providerProblem(f).isEmpty());
        const QJsonObject b = resform::providerBody(f);
        QCOMPARE(b.value("gateway_host").toString(), QString("proxy.bestproxy.com"));
        QCOMPARE(b.value("gateway_port").toInt(), 2312);
        QCOMPARE(b.value("credentials").toObject().value("password").toString(), QString("s3cret"));
        QCOMPARE(b.value("default_region").toString(), QString("US"));
        QVERIFY(!b.contains("version"));
        QVERIFY(!b.contains("api_url"));
        QVERIFY(!b.contains("upstream_proxy_group_id"));
        // "custom" keeps what was typed and only changes the vendor
        QCOMPARE(resform::applyPreset(f, {}, "custom").value("name").toString(), QString("主账号"));
    }

    void editFormNeverCarriesSecretsAndKeepsThem() {
        const QVariantMap f = resform::providerForm(obj(kProvider));
        for (const char *k : {"username", "password", "apiUrl", "workerUrl", "apiProxyUrl"}) QVERIFY(f.value(k).toString().isEmpty());
        QVERIFY(f.value("credentialsConfigured").toBool());
        QVERIFY(resform::providerProblem(f).isEmpty());  // an edit may leave the login blank
        const QJsonObject b = resform::providerBody(f);
        QCOMPARE(b.value("version").toInt(), 3);
        for (const char *k : {"credentials", "api_url", "worker_url", "api_proxy_url"}) QVERIFY2(!b.contains(k), k);
        QCOMPARE(b.value("upstream_proxy_group_id").toString(), QString("g1"));
        QCOMPARE(b.value("session_expiry_policy").toString(), QString("expire"));
        QCOMPARE(b.value("protocol").toString(), QString("socks5"));
        QVariantMap half = f;
        half.insert("username", "only-user");
        QVERIFY(!resform::providerProblem(half).isEmpty());  // a lone username would be dropped silently
    }

    void fetchModesNeedTheirUrlOnceAndSendPlaceholders() {
        QVariantMap f = resform::providerForm();
        f.insert("name", "API");
        f.insert("rotationMode", "api-list");
        QCOMPARE(resform::providerProblem(f), QString("填写 API 提取链接"));
        f.insert("apiUrl", "https://x.example/api?app_key=k");
        QVERIFY(resform::providerProblem(f).isEmpty());
        QJsonObject b = resform::providerBody(f);
        QCOMPARE(b.value("gateway_host").toString(), QString("api-list.invalid"));
        QCOMPARE(b.value("gateway_port").toInt(), 1);
        QCOMPARE(b.value("username_template").toString(), QString());
        QVERIFY(!b.contains("credentials"));
        f.insert("apiUrl", "");
        f.insert("apiUrlConfigured", true);
        f.insert("id", "rp_9");
        QVERIFY(resform::providerProblem(f).isEmpty());
        QVERIFY(!resform::providerBody(f).contains("api_url"));
        f.insert("rotationMode", "hx-cf-wspxy");
        f.insert("protocol", "socks5");
        QVERIFY(resform::providerProblem(f).contains("SOCKS5"));
        QCOMPARE(resform::protocolChoices("cf-worker", {"vless"}), QStringList{"vless"});
        f.insert("rotationMode", "session-template");
        f.insert("protocol", "http");
        f.insert("gatewayHost", "gw");
        f.insert("gatewayPort", "70000");
        QCOMPARE(resform::providerProblem(f), QString("网关端口是 1 到 65535 的整数"));
        f.insert("gatewayPort", "8080");
        f.insert("regionMode", "application-random");
        QVERIFY(!resform::providerProblem(f).isEmpty());
        f.insert("randomRegions", "US JP");
        QVERIFY(resform::providerProblem(f).isEmpty());
        b = resform::providerBody(f);
        QCOMPARE(b.value("default_random_regions").toArray().size(), 2);
        QVERIFY(!b.contains("default_region"));
    }

    void channelCreateAndEditBodies() {
        QVariantMap f = resform::channelForm({}, obj(kProvider));
        QCOMPARE(f.value("providerId").toString(), QString("rp_1"));
        QCOMPARE(f.value("region").toString(), QString("us"));
        f.insert("name", "新渠道");
        QCOMPARE(resform::channelProblem(f), QString("填写 Cloudflare / 雷池域名"));
        f.insert("publicHost", "pxy.example.com");
        f.insert("sessionCount", "0");
        QCOMPARE(resform::channelProblem(f), QString("粘滞渠道至少需要 1 个客户端节点"));
        f.insert("sessionCount", "5");
        f.insert("providerIds", QStringList{"rp_2"});
        QVERIFY(resform::channelProblem(f).isEmpty());
        QJsonObject b = resform::channelBody(f);
        QCOMPARE(b.value("provider_id").toString(), QString("rp_1"));
        QCOMPARE(b.value("provider_ids").toArray().first().toString(), QString("rp_2"));
        QCOMPARE(b.value("mode").toString(), QString("sticky"));
        QCOMPARE(b.value("protocol").toString(), QString("vless"));
        QCOMPARE(b.value("session_count").toInt(), 5);
        QCOMPARE(b.value("public_endpoint").toObject().value("host").toString(), QString("pxy.example.com"));
        QCOMPARE(b.value("public_endpoint").toObject().value("port").toInt(), 443);
        QVERIFY(!b.contains("version"));
        f.insert("mode", "passthrough");
        QCOMPARE(resform::channelBody(f).value("session_count").toInt(), 0);

        QVariantMap e = resform::channelForm(obj(kChannel));
        QCOMPARE(e.value("providerIds").toStringList(), (QStringList{"rp_1", "rp_2"}));
        QCOMPARE(e.value("randomRegions").toString(), QString("jp, sg"));
        QVERIFY(e.value("wsKind").toBool());
        b = resform::channelBody(e);
        QCOMPARE(b.value("version").toInt(), 2);
        QCOMPARE(b.value("session_count").toInt(), 4);
        QCOMPARE(b.value("idle_release_seconds").toInt(), 30);
        QVERIFY(b.value("preallocate").toBool());
        for (const char *k : {"provider_id", "provider_ids", "mode", "protocol", "region"}) QVERIFY2(!b.contains(k), k);
        e.insert("publicHost", "");
        QVERIFY(!resform::channelProblem(e).isEmpty());  // a WebSocket channel needs its public host
        e.insert("wsKind", false);                          // a legacy direct channel may keep the endpoint it has
        QVERIFY(resform::channelProblem(e).isEmpty());
        QVERIFY(!resform::channelBody(e).contains("public_endpoint"));
        e.insert("mode", "passthrough");
        QVERIFY(!resform::channelBody(e).contains("session_count"));
    }

    void refusedFormSendsNothing() {
        api::ApiClient main;  // no base URL: any request would fail with a transport error, not the local text
        ServerResidential r(&main);
        QSignalSpy saved(&r, &ServerResidential::saved);
        r.saveProvider(resform::providerForm());
        QCOMPARE(saved.count(), 1);
        QCOMPARE(saved.at(0).at(0).toString(), QString("provider"));
        QVERIFY(!saved.at(0).at(1).toBool());
        QCOMPARE(saved.at(0).at(2).toString(), QString("填写名称"));
    }

    void againstTheMockDaemon() {
        const QByteArray url = qgetenv("HXPXY_MOCK_URL");
        const QByteArray tok = qgetenv("HXPXY_MOCK_TOKEN_FILE");
        if (url.isEmpty() || tok.isEmpty()) QSKIP("HXPXY_MOCK_URL / HXPXY_MOCK_TOKEN_FILE not set");
        QFile f(QString::fromLocal8Bit(tok));
        QVERIFY(f.open(QIODevice::ReadOnly));
        api::ApiClient main;
        main.setBaseUrl(QString::fromLatin1(url));
        main.setToken(f.readAll().trimmed());
        ServerResidential r(&main);
        r.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(r.providers()->rowCount() > 0 && !r.presets().isEmpty() && !r.loading(), 5000);
        QSignalSpy saved(&r, &ServerResidential::saved);

        // create from the preset, with a login
        QVariantMap p = r.providerForm({});
        QCOMPARE(p.value("vendor").toString(), QString("bestproxy"));
        p.insert("name", "测试供应商");
        p.insert("username", "sub1");
        p.insert("password", "pw-1");
        const int before = r.providers()->rowCount();
        r.saveProvider(p);
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 1, 3000);
        QVERIFY2(saved.at(0).at(1).toBool(), qPrintable(saved.at(0).at(2).toString()));
        QTRY_COMPARE_WITH_TIMEOUT(r.providers()->rowCount(), before + 1, 3000);
        QString id;
        for (int i = 0; i < r.providers()->rowCount(); ++i)
            if (r.providers()->at(i).value("name").toString() == "测试供应商") id = r.providers()->idAt(i);
        QVERIFY(!id.isEmpty());
        QVERIFY(r.providers()->at(r.providers()->rowOf(id)).value("credentials").toBool());

        // edit: the login is not read back, and saving without retyping it keeps it
        QVariantMap e = r.providerForm(id);
        QVERIFY(e.value("password").toString().isEmpty());
        e.insert("name", "测试供应商 改");
        e.insert("maxSessions", "32");
        r.saveProvider(e);
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 2, 3000);
        QVERIFY2(saved.at(1).at(1).toBool(), qPrintable(saved.at(1).at(2).toString()));
        QTRY_COMPARE_WITH_TIMEOUT(r.providers()->at(r.providers()->rowOf(id)).value("name").toString(), QString("测试供应商 改"), 3000);
        QVERIFY(r.providers()->at(r.providers()->rowOf(id)).value("credentials").toBool());
        // a stale version is refused by the daemon and shown in the dialog
        r.saveProvider(e);
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 3, 3000);
        QVERIFY(!saved.at(2).at(1).toBool());
        QVERIFY(!saved.at(2).at(2).toString().isEmpty());

        // channel on it, then edit
        QVariantMap c = r.withProvider(r.channelForm({}), id);
        c.insert("name", "测试渠道");
        c.insert("publicHost", "res.test.example");
        c.insert("sessionCount", "2");
        const int channels = r.channels()->rowCount();
        r.saveChannel(c);
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 4, 3000);
        QVERIFY2(saved.at(3).at(1).toBool(), qPrintable(saved.at(3).at(2).toString()));
        QTRY_COMPARE_WITH_TIMEOUT(r.channels()->rowCount(), channels + 1, 3000);
        QString cid;
        for (int i = 0; i < r.channels()->rowCount(); ++i)
            if (r.channels()->at(i).value("name").toString() == "测试渠道") cid = r.channels()->idAt(i);
        QVariantMap ce = r.channelForm(cid);
        QCOMPARE(ce.value("publicHost").toString(), QString("res.test.example"));
        ce.insert("sessionCount", "3");
        r.saveChannel(ce);
        QTRY_COMPARE_WITH_TIMEOUT(saved.count(), 5, 3000);
        QVERIFY2(saved.at(4).at(1).toBool(), qPrintable(saved.at(4).at(2).toString()));
        QTRY_VERIFY_WITH_TIMEOUT(r.channels()->at(r.channels()->rowOf(cid)).value("sessionText").toString().endsWith("0/3 已分配"), 3000);
        r.removeChannel(cid);
        QTRY_VERIFY_WITH_TIMEOUT(r.channels()->rowOf(cid) < 0, 3000);
        r.removeProvider(id);
        QTRY_VERIFY_WITH_TIMEOUT(r.providers()->rowOf(id) < 0, 3000);
    }
};

QTEST_GUILESS_MAIN(TestResidentialEdit)
#include "test_residential_edit.moc"

// 中转 / 入口 page without a daemon: service rows (group or pinned node, address, LAN state and why it is locked),
// the bind-only PUT body, LAN refused locally before any request, copied `export http_proxy=…` / Docker / Clash
// strings with the share export's credentials, the shared inbound's username -> group and its settings body, and
// the unified entry's tenants, slots, secret reveal and missing route. With HXPXY_MOCK_URL / HXPXY_MOCK_TOKEN_FILE
// set (see test_backend_live) the last case drives the same calls against the mock daemon.
// JSON fixtures escape "/" as "\/": moc reads "//" inside a raw string as a comment and skips the class
#include <QFile>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTest>

#include "api/api_client.h"
#include "core/server_entry.h"
#include "core/server_relay.h"
#include "models/relay_rows.h"

namespace {
QJsonArray arr(const char *json) { return QJsonDocument::fromJson(json).array(); }
QJsonObject obj(const char *json) { return QJsonDocument::fromJson(json).object(); }

const char *kListeners = R"([
 {"id":"a","name":"落地","kind":"mixed","bind_address":"127.0.0.1","port":20101,"proxy_group_id":"g1","auth_configured":true,
  "transport":{"type":""},"public_endpoint":{"host":"","port":0,"tls":false},"share_path":"\/sub\/ta","enabled":true,"version":4},
 {"id":"b","name":"开放","kind":"socks","bind_address":"0.0.0.0","port":20102,"proxy_group_id":"g1","node_id":"n7",
  "auth_configured":true,"transport":{"type":""},"public_endpoint":{"host":"","port":0,"tls":false},"share_path":"\/sub\/tb","enabled":true,"version":1},
 {"id":"c","name":"无认证","kind":"http","bind_address":"127.0.0.1","port":20103,"proxy_group_id":"g2","auth_configured":false,
  "transport":{"type":""},"public_endpoint":{"host":"","port":0,"tls":false},"enabled":true,"version":1},
 {"id":"d","name":"家宽","kind":"vless","bind_address":"127.0.0.1","port":20104,"proxy_group_id":"g1","auth_configured":true,
  "transport":{"type":"ws","ws_path":"\/__hx-proxy__\/home"},"public_endpoint":{"host":"pxy.example","port":443,"tls":true},"enabled":true,"version":1},
 {"id":"m","name":"成员","kind":"mixed","bind_address":"0.0.0.0","port":7890,"proxy_group_id":"g2","auth_configured":true,
  "shared_inbound":"standard","share_path":"\/sub\/tm","enabled":true,"version":1},
 {"id":"e","name":"落地 · Docker","kind":"mixed","bind_address":"172.17.0.1","port":17890,"proxy_group_id":"g1",
  "auth_configured":true,"docker_access_for":"a","share_path":"\/sub\/te","enabled":true,"version":1},
 {"id":"agg","name":"hx-shared-inbound-standard","kind":"mixed","bind_address":"0.0.0.0","port":7890,"proxy_group_id":"g1",
  "auth_configured":false,"shared_inbound":"standard","shared_inbound_aggregate":true,"enabled":true,"version":1}])";
const char *kGroups = R"([{"id":"g1","name":"亚洲自动"},{"id":"g2","name":"兜底"}])";
const char *kSettings = R"({"log_retention_days":30,"guard":{"deny_api_group_create":false},
 "shared_inbound":{"mode":"shared","mixed_bind_address":"127.0.0.1","mixed_port":7890,"ws_port":7891}})";

QVariant role(const KeyedRowModel *m, int row, const char *name) {
    const auto roles = m->roleNames();
    return m->data(m->index(row), roles.key(name));
}

ServerRelay *loaded(api::ApiClient *main) {
    auto *r = new ServerRelay(main);
    r->applySettings(obj(kSettings));
    r->applyListeners(arr(kListeners), arr(kGroups), arr(R"([{"id":"n7","display_name":"🇯🇵东京 01"}])"));
    return r;
}
}  // namespace

class TestRelayPage : public QObject {
    Q_OBJECT
private slots:
    void serviceRowsShowTargetAddressAndLanState() {
        api::ApiClient main;
        std::unique_ptr<ServerRelay> r(loaded(&main));
        const KeyedRowModel *m = r->services();
        QCOMPARE(m->rowCount(), 6);  // the shared-inbound carrier is not a service
        QCOMPARE(m->idAt(0), QString("m"));  // shared members first
        QCOMPARE(role(m, 0, "address").toString(), QString("127.0.0.1:7890"));  // a member binds where the shared inbound does
        QVERIFY(!role(m, 0, "lan").toBool());
        QCOMPARE(role(m, 0, "lanNote").toString(), QString("共享入口成员跟随共享入口的地址"));
        const int a = m->rowOf("a"), b = m->rowOf("b"), c = m->rowOf("c"), d = m->rowOf("d");
        QCOMPARE(role(m, a, "target").toString(), QString("亚洲自动"));
        QCOMPARE(role(m, b, "target").toString(), QString("节点 🇯🇵东京 01"));
        QCOMPARE(role(m, b, "kindText").toString(), QString("SOCKS5"));
        QVERIFY(role(m, b, "lan").toBool());
        QCOMPARE(role(m, a, "lanNote").toString(), QString());
        QVERIFY(role(m, c, "lanNote").toString().contains("没有账号认证"));
        QVERIFY(role(m, d, "lanNote").toString().contains("反向代理"));
        QVERIFY(!role(m, c, "hasShare").toBool());
        QCOMPARE(r->lanCount(), 1);
        QVERIFY(!role(m, m->rowOf("e"), "lan").toBool());  // a Docker entry is open to containers only
        QVERIFY(role(m, m->rowOf("e"), "lanNote").toString().contains("Docker"));
        QVERIFY(r->sharedOn());
        QCOMPARE(r->sharedAddress(), QString("127.0.0.1:7890"));
    }

    void bindBodyOnlyMovesTheAddress() {
        const QJsonArray all = arr(kListeners);
        const QJsonObject pinned = relayrows::bindBody(all.at(1).toObject(), false);
        QCOMPARE(pinned.value("bind_address").toString(), QString("127.0.0.1"));
        QCOMPARE(pinned.value("node_id").toString(), QString("n7"));  // an omitted pin would be cleared
        QCOMPARE(pinned.value("version").toInt(), 1);
        QVERIFY(!pinned.contains("auth"));  // keeps the stored credential
        QVERIFY(!pinned.contains("clear_auth"));
        QVERIFY(!pinned.contains("transport"));
        const QJsonObject open = relayrows::bindBody(all.at(0).toObject(), true);
        QCOMPARE(open.value("bind_address").toString(), QString("0.0.0.0"));
        QCOMPARE(open.value("port").toInt(), 20101);
        QCOMPARE(open.value("proxy_group_id").toString(), QString("g1"));
        QVERIFY(open.value("enabled").toBool());
        QVERIFY(!open.contains("node_id"));
        const QJsonObject ws = relayrows::bindBody(all.at(3).toObject(), false);
        QCOMPARE(ws.value("transport").toObject().value("ws_path").toString(), QString("/__hx-proxy__/home"));
        QCOMPARE(ws.value("public_endpoint").toObject().value("host").toString(), QString("pxy.example"));
    }

    void lanIsRefusedLocallyWithoutAuth() {
        api::ApiClient main;  // no base URL: a request would fail, the refusal must not send one
        std::unique_ptr<ServerRelay> r(loaded(&main));
        QSignalSpy result(r.get(), &ServerRelay::result);
        QCOMPARE(r->lanRisk("c"), QString());
        r->setLan("c", true);
        QCOMPARE(result.count(), 1);
        QVERIFY(result.at(0).at(1).toBool());
        QVERIFY(result.at(0).at(0).toString().contains("没有账号认证"));
        QVERIFY(!role(r->services(), r->services()->rowOf("c"), "lan").toBool());
        QVERIFY(r->lanRisk("a").contains("0.0.0.0:20101"));
        QVERIFY(r->lanRisk("a").contains("密码"));
        QCOMPARE(r->lanRisk("m"), QString());  // members follow the shared inbound's switch
        QVERIFY(r->sharedLanRisk().contains("0.0.0.0:7890"));
    }

    void exportCommandsCarryTheShareCredentials() {
        const QUrl uri = relayrows::shareUri("vless://x@h:1#v\nsocks5://u%40x:p%3Aw@127.0.0.1:20102#s\n", "socks");
        QCOMPARE(uri.scheme(), QString("socks5"));
        QCOMPARE(relayrows::exportCommand("socks", "127.0.0.1:20102", uri),
                 QString("export all_proxy=socks5h://u%40x:p%3Aw@127.0.0.1:20102 no_proxy=localhost,127.0.0.1,::1"));
        QCOMPARE(relayrows::exportCommand("mixed", "127.0.0.1:7890", QUrl("http://asia:k3y@127.0.0.1:7890")),
                 QString("export http_proxy=http://asia:k3y@127.0.0.1:7890 https_proxy=http://asia:k3y@127.0.0.1:7890 "
                         "all_proxy=socks5h://asia:k3y@127.0.0.1:7890 no_proxy=localhost,127.0.0.1,::1"));
        QCOMPARE(relayrows::exportCommand("http", "127.0.0.1:20103", QUrl()),
                 QString("export http_proxy=http://127.0.0.1:20103 https_proxy=http://127.0.0.1:20103 no_proxy=localhost,127.0.0.1,::1"));
        QVERIFY(relayrows::shareUri("trojan://a@b:1", "http").isEmpty());
        const QJsonArray all = arr(kListeners);
        QCOMPARE(relayrows::dialAddress(all.at(1).toObject(), "127.0.0.1", 7890), QString("127.0.0.1:20102"));  // 0.0.0.0
        QCOMPARE(relayrows::dialAddress(all.at(4).toObject(), "0.0.0.0", 7890), QString("127.0.0.1:7890"));
        QCOMPARE(relayrows::dialAddress(all.at(4).toObject(), "192.168.1.5", 7890), QString("192.168.1.5:7890"));
    }

    void copiesGoOutAsSignals() {
        api::ApiClient main;
        main.setBaseUrl("http://127.0.0.1:19090");
        std::unique_ptr<ServerRelay> r(loaded(&main));
        QSignalSpy copy(r.get(), &ServerRelay::copy);
        r->applyShare("m", "http://asia:k3y@127.0.0.1:7890#成员\nsocks5://asia:k3y@127.0.0.1:7890#成员\n");
        QCOMPARE(role(r->services(), 0, "username").toString(), QString("asia"));  // username -> group
        r->copyExport("m");  // cached credential: no request
        QCOMPARE(copy.count(), 1);
        QVERIFY(copy.at(0).at(0).toString().startsWith("export http_proxy=http://asia:k3y@127.0.0.1:7890 "));
        r->copyClash("a");
        QCOMPARE(copy.at(1).at(0).toString(), QString("http://127.0.0.1:19090/sub/ta?format=clash"));
        r->copyUri("m");
        QCOMPARE(copy.at(2).at(0).toString(), QString("http://asia:k3y@127.0.0.1:7890#%E6%88%90%E5%91%98"));
        // a refetch keeps the username loaded from the share export
        r->applyListeners(arr(kListeners), arr(kGroups), {});
        QCOMPARE(role(r->services(), 0, "username").toString(), QString("asia"));
    }

    void dockerAssessmentToUrlPlanOrReason() {
        const QJsonObject ready = obj(R"({"state":"ready","entry":{"listener_id":"e","host":"172.17.0.1","port":17890,
            "schemes":["http","socks5h"],"share_path":"\/sub\/te"}})");
        QCOMPARE(relayrows::dockerUrl(ready, QUrl("http://dock:pw@127.0.0.1:17890")), QString("http://dock:pw@172.17.0.1:17890"));
        const QJsonObject socks = obj(R"({"state":"ready","entry":{"host":"fd00::1","port":1080,"schemes":["socks5h"]}})");
        QCOMPARE(relayrows::dockerUrl(socks, QUrl()), QString("socks5h://[fd00::1]:1080"));
        api::ApiClient main;
        std::unique_ptr<ServerRelay> r(loaded(&main));
        QSignalSpy plan(r.get(), &ServerRelay::dockerPlan);
        QSignalSpy result(r.get(), &ServerRelay::result);
        r->applyDocker("a", obj(R"({"state":"needs_entry","reason":"loopback_bind","plan":{"id":"p1","placement":"bridge",
            "name":"落地 · Docker","bind_address":"172.17.0.1","port":17891,"dial_host":"172.17.0.1"}})"));
        QCOMPARE(plan.count(), 1);
        QVERIFY(plan.at(0).at(1).toString().contains("只监听 Docker 网桥 172.17.0.1:17891"));
        r->applyDocker("c", obj(R"({"state":"blocked","reason":"missing_auth"})"));
        QCOMPARE(result.count(), 1);
        QCOMPARE(result.at(0).at(0).toString(), QString("服务没有账号认证, 不能对容器网络开放"));
    }

    void sharedBindBodyKeepsTheRestOfSettings() {
        const QJsonObject body = relayrows::sharedBindBody(obj(kSettings), true);
        QCOMPARE(body.value("log_retention_days").toInt(), 30);
        QVERIFY(body.contains("guard"));
        const QJsonObject s = body.value("shared_inbound").toObject();
        QCOMPARE(s.value("mixed_bind_address").toString(), QString("0.0.0.0"));
        QCOMPARE(s.value("mixed_port").toInt(), 7890);
        QCOMPARE(s.value("mode").toString(), QString("shared"));
        QVERIFY(relayrows::sharedState(body).value("lan").toBool());
        // an unset bind address is the daemon's default, 0.0.0.0
        QVERIFY(relayrows::sharedState(obj(R"({"shared_inbound":{"mode":"shared"}})")).value("lan").toBool());
        QVERIFY(!relayrows::sharedState(obj(R"({"shared_inbound":{"mode":"per_service"}})")).value("on").toBool());
    }

    void entryTenantsSlotsAndSecret() {
        api::ApiClient main;
        ServerEntry e(&main);
        e.applyStatus(200, obj(R"({"listen":"0.0.0.0:7880","pools":{"sub":6,"subresi":1,"resi":2},"connections":{"active":3}})"));
        QVERIFY(e.available());
        QCOMPARE(e.statusText(), QString("0.0.0.0:7880 · 订阅节点 6 · 订阅住宅 1 · 真住宅 2 · 活跃连接 3"));
        e.applyTenants(arr(R"([{"id":"t1","name":"alice","pools":["sub","group:亚洲自动","group"],"resi_used_bytes":1536,
            "resi_quota_bytes":0,"total_bytes":3400000000,"enabled":true,"version":2}])"));
        QCOMPARE(role(e.tenants(), 0, "poolsText").toString(), QString("sub, 组 亚洲自动, 全部代理组"));
        QCOMPARE(role(e.tenants(), 0, "usageText").toString(), QString("住宅 1.50 KB"));
        e.applySlots(obj(R"({"nodes":[{"tenant":"t1","slot":"job1","binding":{"NodeID":"n3","ExpiresAt":"2026-12-20T10:00:00.123456789Z","Rebinds":2}}],
            "residential":[{"tenant":"t9","slot":"r","binding":{"NodeID":"resi-1","ExpiresAt":"","Rebinds":0}}]})"));
        QCOMPARE(e.slotRows()->rowCount(), 2);
        QCOMPARE(e.slotRows()->idAt(0), QString("t1/job1"));
        QCOMPARE(role(e.slotRows(), 0, "tenantName").toString(), QString("alice"));
        QVERIFY(!role(e.slotRows(), 0, "expires").toString().isEmpty());
        QCOMPARE(role(e.slotRows(), 1, "tenantName").toString(), QString("t9"));
        QSignalSpy secret(&e, &ServerEntry::secretRevealed);
        e.applyRotated(obj(R"({"name":"alice","pools":["group:x","subresi"],"secret":"s\/3cr+t"})"));
        QCOMPARE(secret.count(), 1);
        const QStringList ex = secret.at(0).at(2).toStringList();
        QCOMPARE(ex.at(1), QString("socks5h://alice-pool-subresi:s%2F3cr%2Bt@127.0.0.1:7880"));
        QVERIFY(ex.at(0).startsWith("export http_proxy=http://alice-pool-subresi:"));
        e.applyStatus(404, {});
        QVERIFY(!e.available());
        QCOMPARE(e.tenants()->rowCount(), 0);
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
        ServerRelay r(&main);
        r.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(r.services()->rowOf("l_1") >= 0 && !r.loading(), 5000);
        QTRY_COMPARE_WITH_TIMEOUT(role(r.services(), r.services()->rowOf("l_5"), "username").toString(), QString("asia"), 3000);
        QSignalSpy copy(&r, &ServerRelay::copy);
        r.copyExport("l_2");
        QTRY_COMPARE_WITH_TIMEOUT(copy.count(), 1, 3000);
        QVERIFY(copy.at(0).at(0).toString().contains("socks5h://2user:p%40ss-l_2@127.0.0.1:20102"));
        r.setLan("l_1", true);
        QTRY_VERIFY_WITH_TIMEOUT(r.listener("l_1").value("bind_address").toString() == "0.0.0.0", 3000);
        r.setLan("l_1", false);
        QTRY_VERIFY_WITH_TIMEOUT(r.listener("l_1").value("bind_address").toString() == "127.0.0.1", 3000);
        r.copyDocker("l_1");
        QTRY_COMPARE_WITH_TIMEOUT(copy.count(), 2, 3000);
        QVERIFY(copy.at(1).at(0).toString().startsWith("http://7user:p%40ss-l_7@172.17.0.1:17890"));
        const QString before = r.listener("l_2").value("share_path").toString();
        r.rotateShare("l_2");
        QTRY_VERIFY_WITH_TIMEOUT(r.listener("l_2").value("share_path").toString() != before, 3000);

        ServerEntry e(&main);
        e.refresh();
        QTRY_VERIFY_WITH_TIMEOUT(e.slotRows()->rowCount() > 0, 3000);
        const int held = e.slotRows()->rowCount();
        e.switchSlot(e.slotRows()->idAt(0));
        QTRY_COMPARE_WITH_TIMEOUT(e.slotRows()->rowCount(), held - 1, 3000);
        QSignalSpy secret(&e, &ServerEntry::secretRevealed);
        e.resetSecret("t_1");
        QTRY_COMPARE_WITH_TIMEOUT(secret.count(), 1, 3000);
        QCOMPARE(secret.at(0).at(0).toString(), QString("alice"));
    }
};

QTEST_GUILESS_MAIN(TestRelayPage)
#include "test_relay_page.moc"

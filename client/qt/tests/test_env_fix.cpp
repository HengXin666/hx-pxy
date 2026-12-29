// 修复环境: against a fake hx-pxyd on a local socket. A failing checkup's system-level link offers 打开修复环境,
// which opens this preview and never changes the system itself. Only the daemon's own rows (user / net_admin) can be ticked,
// root and report rows (Clash Verge's ip rule) never can; apply sends exactly the ticked ids; results, the backups
// list and undo (done, undo_incomplete) read back; an older daemon without /envfix says so; calls never block.
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTcpServer>
#include <QTcpSocket>
#include <QTest>

#include "api/api_client.h"
#include "core/checkup.h"
#include "core/env_fix.h"

namespace {

// Answers "METHOD /path" from a table and records every request with its body.
class FakeDaemon : public QObject {
public:
    struct Answer {
        int status = 200;
        QByteArray body;
    };
    QHash<QByteArray, Answer> routes;
    QList<QPair<QByteArray, QByteArray>> requests;  // ("POST /api/v1/client/envfix/apply", body)

    FakeDaemon() {
        QVERIFY(server.listen(QHostAddress::LocalHost));
        connect(&server, &QTcpServer::newConnection, this, [this] {
            QTcpSocket *s = server.nextPendingConnection();
            connect(s, &QTcpSocket::readyRead, s, [this, s] { serve(s); });
        });
    }
    QString base() const { return QString("http://127.0.0.1:%1").arg(server.serverPort()); }
    QByteArray bodyOf(const QByteArray &route) const {
        for (const auto &r : requests)
            if (r.first == route) return r.second;
        return {};
    }
    int count(const QByteArray &route) const {
        int n = 0;
        for (const auto &r : requests) n += r.first == route;
        return n;
    }

private:
    void serve(QTcpSocket *s) {
        QByteArray &buf = pending[s];
        buf += s->readAll();
        const int end = buf.indexOf("\r\n\r\n");
        if (end < 0) return;
        const QList<QByteArray> lines = buf.left(end).split('\n');
        int length = 0;
        for (const auto &l : lines)
            if (l.toLower().startsWith("content-length:")) length = l.mid(15).trimmed().toInt();
        if (buf.size() < end + 4 + length) return;
        const QList<QByteArray> first = lines.value(0).trimmed().split(' ');
        const QByteArray route = first.value(0) + ' ' + first.value(1);
        requests << qMakePair(route, buf.mid(end + 4, length));
        pending.remove(s);
        const Answer a = routes.value(route, Answer{404, "404 page not found\n"});
        s->write("HTTP/1.1 " + QByteArray::number(a.status) + " X\r\nContent-Type: application/json\r\nContent-Length: " +
                 QByteArray::number(a.body.size()) + "\r\nConnection: close\r\n\r\n" + a.body);
        s->disconnectFromHost();
    }

    QTcpServer server;
    QHash<QTcpSocket *, QByteArray> pending;
};

const QByteArray kPlan = "GET /api/v1/client/envfix";
const QByteArray kApply = "POST /api/v1/client/envfix/apply";
const QByteArray kBackups = "GET /api/v1/client/envfix/backups";

QJsonObject action(const QString &id, const QString &kind, const QString &privilege, bool undoable,
                   const QString &manual = {}) {
    QJsonObject a{{"id", id}, {"kind", kind}, {"privilege", privilege}, {"target", "t-" + id},
                  {"summary", "s-" + id}, {"undoable", undoable}};
    if (!manual.isEmpty()) a["manual"] = manual;
    return a;
}

QByteArray plan() {
    const QJsonArray actions{
        action("system_proxy:kde", "system_proxy", "user", true),
        action("stale_mihomo:812", "stale_mihomo", "user", false),
        action("ip_rule:inet:9100:1a", "ip_rule", "net_admin", true, "sudo ip rule del priority 9100"),
        // Clash Verge's rule: the daemon only reports it, so the UI must never offer it
        action("ip_rule:inet:9000:2b", "ip_rule", "report", false),
        action("resolv_conf", "resolv_conf", "root", false, "sudo cp /etc/resolv.conf.bak /etc/resolv.conf"),
    };
    return QJsonDocument(QJsonObject{{"actions", actions}, {"checkedAt", "2026-12-29T15:00:00Z"}}).toJson();
}

QByteArray backups(bool undone) {
    QJsonObject b{{"id", "20261229-150102"},
                  {"createdAt", "2026-12-29T15:01:02Z"},
                  {"entries", QJsonArray{QJsonObject{{"action", action("system_proxy:kde", "system_proxy", "user", true)}}}}};
    if (undone) b["undoneAt"] = "2026-12-29T15:05:00Z";
    return QJsonDocument(QJsonObject{{"backups", QJsonArray{b}}}).toJson();
}

QStringList checkedIds(const EnvFix &fix) {
    QStringList ids;
    for (const auto &v : fix.actions())
        if (v.toMap().value("checked").toBool()) ids << v.toMap().value("id").toString();
    return ids;
}

}  // namespace

class TestEnvFix : public QObject {
    Q_OBJECT
private slots:
    void onlyTheDaemonsOwnRowsRun() {
        const auto actions = EnvFix::parsePlan(QJsonDocument::fromJson(plan()).object());
        QCOMPARE(actions.size(), 5);
        QVERIFY(actions[0].runnable());
        QVERIFY(actions[2].runnable());  // net_admin: the daemon's own CAP_NET_ADMIN
        QVERIFY(!actions[3].runnable());
        QVERIFY(!actions[4].runnable());
        QVERIFY(EnvFix::checkedByDefault(actions[0]));
        QVERIFY(!EnvFix::checkedByDefault(actions[1]));  // ending a process cannot be undone
        QVERIFY(!EnvFix::checkedByDefault(actions[3]));
        QCOMPARE(EnvFix::privilegeLabel("report"), QString("只报告"));
        QCOMPARE(EnvFix::privilegeLabel("something_new"), QString("只报告"));
        QCOMPARE(EnvFix::statusLabel("no_privilege"), QString("权限不足"));
        QCOMPARE(EnvFix::kindLabel("future_kind"), QString("future_kind"));
    }

    void previewAppliesOnlyTheTickedIds() {
        FakeDaemon d;
        d.routes[kPlan] = {200, plan()};
        d.routes[kBackups] = {200, backups(false)};
        d.routes[kApply] = {200, R"({"backupId":"20261229-150102","results":[{"id":"stale_mihomo:812","status":"done"},)"
                                 R"({"id":"ip_rule:inet:9100:1a","status":"no_privilege","manual":"sudo ip rule del priority 9100","error":"operation not permitted"}]})"};
        api::ApiClient api;
        api.setBaseUrl(d.base());
        api.setToken("t");
        EnvFix fix(&api);

        fix.preview();
        QCOMPARE(fix.busy(), QString("preview"));  // returned at once; the answer comes on the event loop
        fix.preview();                             // one call at a time
        QTRY_VERIFY(fix.previewed() && fix.busy().isEmpty());
        QCOMPARE(d.count(kPlan), 1);
        QCOMPARE(d.count(kBackups), 1);  // the preview loads the backups after it
        QCOMPARE(fix.backups().size(), 1);
        QCOMPARE(checkedIds(fix), (QStringList{"system_proxy:kde", "ip_rule:inet:9100:1a"}));
        const QVariantMap clash = fix.actions()[3].toMap();
        QVERIFY(!clash.value("runnable").toBool());
        QCOMPARE(clash.value("privilegeLabel").toString(), QString("只报告"));
        QCOMPARE(fix.actions()[4].toMap().value("manual").toString(), QString("sudo cp /etc/resolv.conf.bak /etc/resolv.conf"));

        fix.setChecked("ip_rule:inet:9000:2b", true);  // report: refused
        fix.setChecked("resolv_conf", true);           // root: refused
        fix.setChecked("unknown", true);
        fix.setChecked("system_proxy:kde", false);
        fix.setChecked("stale_mihomo:812", true);
        QCOMPARE(fix.selectedIds(), (QStringList{"stale_mihomo:812", "ip_rule:inet:9100:1a"}));
        QCOMPARE(fix.checkedCount(), 2);

        fix.apply();
        QCOMPARE(fix.busy(), QString("apply"));
        QTRY_VERIFY(fix.applied() && fix.busy().isEmpty());
        const QJsonArray sent = QJsonDocument::fromJson(d.bodyOf(kApply)).object().value("ids").toArray();
        QCOMPARE(sent, (QJsonArray{"stale_mihomo:812", "ip_rule:inet:9100:1a"}));
        QCOMPARE(fix.backupId(), QString("20261229-150102"));
        const QVariantList results = fix.results();
        QCOMPARE(results.size(), 2);
        QCOMPARE(results[0].toMap().value("summary").toString(), QString("s-stale_mihomo:812"));
        QVERIFY(results[0].toMap().value("ok").toBool());
        QCOMPARE(results[1].toMap().value("statusLabel").toString(), QString("权限不足"));
        QCOMPARE(results[1].toMap().value("manual").toString(), QString("sudo ip rule del priority 9100"));
        QVERIFY(!results[1].toMap().value("ok").toBool());
        QCOMPARE(d.count(kBackups), 2);  // reloaded after apply
        QCOMPARE(fix.checkedCount(), 0);
        fix.apply();  // nothing ticked any more: no request
        QCOMPARE(d.count(kApply), 1);
    }

    void undoReadsBack() {
        FakeDaemon d;
        const QByteArray undo = "POST /api/v1/client/envfix/backups/20261229-150102/undo";
        d.routes[kBackups] = {200, backups(true)};
        d.routes[undo] = {200, "{}"};
        api::ApiClient api;
        api.setBaseUrl(d.base());
        api.setToken("t");
        EnvFix fix(&api);

        fix.undo("20261229-150102");
        QTRY_VERIFY(d.count(kBackups) == 1 && fix.busy().isEmpty());
        QCOMPARE(fix.notice(), QString("已撤销, 原值已写回"));
        QVERIFY(fix.error().isEmpty());
        const QVariantMap b = fix.backups()[0].toMap();
        QVERIFY(b.value("undone").toBool());
        QCOMPARE(b.value("entries").toStringList(), QStringList{"s-system_proxy:kde"});

        d.routes[undo] = {409, R"({"error":{"code":"undo_incomplete","message":"kioslaverc: permission denied"}})"};
        fix.undo("20261229-150102");
        QTRY_VERIFY(d.count(kBackups) == 2 && fix.busy().isEmpty());
        QCOMPARE(fix.error(), QString("部分没有写回: kioslaverc: permission denied"));

        fix.undo("gone");
        QTRY_VERIFY(d.count(kBackups) == 3 && fix.busy().isEmpty());
        QCOMPARE(fix.error(), QString("这份备份已不存在"));
    }

    void olderDaemonWithoutEnvfix() {
        FakeDaemon d;  // no routes: Go's mux answers 404 text
        api::ApiClient api;
        api.setBaseUrl(d.base());
        api.setToken("t");
        EnvFix fix(&api);
        fix.preview();
        QTRY_VERIFY(fix.busy().isEmpty());
        QVERIFY(!fix.previewed());
        QCOMPARE(fix.error(), QString("这个 hx-pxyd 还没有修复环境, 先更新守护进程"));
        QVERIFY(fix.actions().isEmpty());
    }

    void failingCheckupOpensThePreview() {
        FakeDaemon d;
        const QJsonArray checks{
            QJsonObject{{"id", "config"}, {"title", "配置"}, {"status", "fail"}, {"detail", "unknown member"},
                        {"action", "apply_config"}, {"repairable", true}},
            QJsonObject{{"id", "system_proxy"}, {"title", "系统代理"}, {"status", "fail"}, {"detail", "桌面 (kde) 读回的代理不是 127.0.0.1:7897"},
                        {"cause", "浏览器不走代理"}, {"action", "open_envfix"}, {"repairable", true}},
            QJsonObject{{"id", "conflicts"}, {"title", "冲突"}, {"status", "fail"}, {"detail", "Clash Verge 在运行"}, {"repairable", false}},
        };
        const QByteArray report = QJsonDocument(QJsonObject{{"verdict", "fail"}, {"first", "config"}, {"checks", checks}}).toJson();
        d.routes["POST /api/v1/client/checkup"] = {200, report};
        d.routes["POST /api/v1/client/checkup/repair"] = {200, R"({"action":"apply_config","ok":true,"report":)" + report + "}"};
        d.routes[kPlan] = {200, plan()};
        d.routes[kBackups] = {200, R"({"backups":[]})"};
        api::ApiClient api;
        api.setBaseUrl(d.base());
        api.setToken("t");
        Checkup checkup(&api);
        EnvFix fix(&api);
        // what CheckupDialog does with the signal
        connect(&checkup, &Checkup::envFixRequested, &fix, &EnvFix::preview);

        checkup.start();
        QTRY_VERIFY(checkup.done() && !checkup.running());
        const QVariantList links = checkup.checks();
        QVERIFY(links[0].toMap().value("repairable").toBool());  // the 修复 button
        QVERIFY(!links[0].toMap().value("opensEnvFix").toBool());
        QVERIFY(links[1].toMap().value("repairable").toBool());  // the 打开修复环境 button
        QVERIFY(links[1].toMap().value("opensEnvFix").toBool());
        QVERIFY(!links[2].toMap().value("repairable").toBool());  // Clash Verge: no button

        QSignalSpy asked(&checkup, &Checkup::envFixRequested);
        checkup.repair("open_envfix");
        QCOMPARE(asked.count(), 1);
        QVERIFY(!checkup.running());  // nothing sent to /checkup/repair
        QTRY_VERIFY(fix.previewed() && fix.busy().isEmpty());
        QCOMPARE(d.count(kPlan), 1);
        QCOMPARE(d.count("POST /api/v1/client/checkup/repair"), 0);
        QCOMPARE(fix.actions().size(), 5);

        checkup.repair("apply_config");  // a direct repair still goes to the daemon
        QTRY_VERIFY(!checkup.running());
        QCOMPARE(QJsonDocument::fromJson(d.bodyOf("POST /api/v1/client/checkup/repair")).object().value("action").toString(),
                 QString("apply_config"));
        QCOMPARE(asked.count(), 1);
    }
};

QTEST_GUILESS_MAIN(TestEnvFix)
#include "test_env_fix.moc"

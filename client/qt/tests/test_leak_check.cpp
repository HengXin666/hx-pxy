// 泄露检测: parsing POST /leak-check answers into the path, findings (leaks first) and processes, the subtitle per TUN
// owner (hx-pxy, a foreign TUN such as Clash Verge, none), unknown hops keeping their name, and the per-protocol rows
// with the node's UDP flag.
#include <QJsonArray>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTest>

#include "core/leak_check.h"

namespace {
QJsonObject hop(const char *h, const char *label, const char *severity) {
    return QJsonObject{{"hop", h}, {"label", label}, {"severity", severity}};
}
QJsonObject finding(const char *id, const char *h, const char *severity, const char *title) {
    return QJsonObject{{"id", id}, {"hop", h}, {"severity", severity}, {"title", title}, {"detail", "…"}};
}
QJsonObject answer() {
    return QJsonObject{
        {"leaking", true}, {"tunOwner", "hx-pxy"}, {"strictActive", false},
        {"strictMode", QJsonObject{{"enabled", false}, {"ipv6", "proxy"}}},
        {"path", QJsonArray{hop("app", "程序", "leak"), hop("tun", "hx-pxy TUN", "ok"), hop("rule", "DomainSuffix claude.ai", "warn"),
                            hop("group", "节点选择", "ok"), hop("node", "日本01", "ok"), hop("exit", "203.0.113.9 (JP)", "ok")}},
        {"findings", QJsonArray{finding("tun_off", "tun", "ok", "TUN 已开"), finding("dns_upstream_direct", "dns", "warn", "DNS 上游直连"),
                                finding("udp_fallback_direct", "rule", "leak", "UDP 会落到直连")}},
        {"processes", QJsonArray{QJsonObject{{"process", "chrome"}, {"connections", 40}, {"direct", 3}, {"udpFallback", 1}}}}};
}
}  // namespace

class TestLeakCheck : public QObject {
    Q_OBJECT
private slots:
    void parsesPathAndSortsFindings() {
        const auto r = LeakCheck::parse(answer());
        QVERIFY(r.valid);
        QVERIFY(r.leaking);
        QCOMPARE(r.path.size(), 6);
        QCOMPARE(r.path[0].severity, QString("leak"));
        QCOMPARE(r.findings.size(), 3);
        QCOMPARE(r.findings[0].id, QString("udp_fallback_direct"));  // leaks first
        QCOMPARE(r.findings[1].id, QString("dns_upstream_direct"));
        QCOMPARE(r.findings[2].id, QString("tun_off"));
        QCOMPARE(r.processes[0].udpFallback, 1);
        QCOMPARE(r.strictIpv6, QString("proxy"));
    }

    void parsesProtocols() {
        QJsonObject o = answer();
        o["exits"] = QJsonObject{{"proxy", QJsonObject{{"skipped", true}, {"error", "诊断入口还没打开"}}}};
        o["protocols"] = QJsonArray{
            QJsonObject{{"id", "tcp"}, {"name", "TCP"}, {"rule", "Match"}, {"chain", QJsonArray{"节点选择", "日本01"}},
                        {"exit", "203.0.113.9 (JP)"}, {"severity", "ok"}, {"detail", ""}},
            QJsonObject{{"id", "udp"}, {"name", "UDP"}, {"rule", ""}, {"chain", QJsonArray{"DIRECT"}}, {"nodeUdp", false},
                        {"exit", "198.51.100.1"}, {"severity", "leak"}, {"detail", "UDP 落到直连"}}};
        const auto r = LeakCheck::parse(o);
        QVERIFY(r.proxySkipped);
        QCOMPARE(r.protocols.size(), 2);
        QCOMPARE(r.protocols[0].chain, QStringList({"节点选择", "日本01"}));
        QCOMPARE(r.protocols[0].nodeUdp, -1);  // absent = unknown
        QCOMPARE(r.protocols[1].nodeUdp, 0);
        LeakCheck lc;
        lc.apply(r);
        QVERIFY(lc.proxySkipped());
        QCOMPARE(lc.protocols()[1].toMap().value("severity").toString(), QString("leak"));
        lc.startWithProxy();  // no api: nothing runs
        QVERIFY(!lc.running());
    }

    void ownerLines() {
        LeakCheck::Result r;
        QVERIFY(LeakCheck::ownerLine(r).contains("只读"));
        r.valid = true;
        r.tunOwner = "foreign";
        r.foreignTun = {"Meta"};
        QVERIFY(LeakCheck::ownerLine(r).contains("Meta"));
        QVERIFY(LeakCheck::ownerLine(r).contains("不改动"));
        r.tunOwner = "hx-pxy";
        r.strictActive = true;
        QVERIFY(LeakCheck::ownerLine(r).contains("严格模式"));
    }

    void hopLabels() {
        QCOMPARE(LeakCheck::hopLabel("group"), QString("代理组"));
        QCOMPARE(LeakCheck::hopLabel("future"), QString("future"));
    }

    void applyExposesProperties() {
        LeakCheck lc;
        QSignalSpy changed(&lc, &LeakCheck::changed);
        QVERIFY(!lc.done());
        lc.start();  // no api: nothing runs
        QVERIFY(!lc.running());
        lc.apply(LeakCheck::parse(answer()));
        QVERIFY(lc.done());
        QCOMPARE(lc.leakCount(), 1);
        QCOMPARE(lc.warnCount(), 1);
        QCOMPARE(lc.path().size(), 6);
        QCOMPARE(lc.path()[3].toMap().value("name").toString(), QString("代理组"));
        QCOMPARE(lc.strictIpv6(), QString("proxy"));
        QVERIFY(!lc.strictEnabled());
        QCOMPARE(changed.count(), 1);
    }
};

QTEST_MAIN(TestLeakCheck)
#include "test_leak_check.moc"

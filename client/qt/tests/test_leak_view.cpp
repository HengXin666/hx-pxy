// 泄露检测的画法 (leak_view.h): an answer like the mock's leaking desktop (a node without UDP, IPv6 skipping the TUN,
// the time zone off the exit) folds into seven cards with the right tones and facts, the per-protocol paths mark
// the hops the leak sits on, and the one-click fix follows the TUN owner, strict mode and what is still untested.
#include <QJsonArray>
#include <QJsonObject>
#include <QTest>

#include "core/leak_check.h"
#include "core/leak_view.h"

namespace {
QJsonObject finding(const char *id, const char *hop, const char *severity, const char *title) {
    return QJsonObject{{"id", id}, {"hop", hop}, {"severity", severity}, {"title", title}, {"detail", "说明"}};
}
QJsonObject exitOf(const char *ip, const char *loc) { return QJsonObject{{"ip", ip}, {"location", loc}, {"ok", true}}; }
QJsonObject proto(const char *id, const char *rule, QJsonArray chain, const char *exit, const char *severity, const char *detail) {
    return QJsonObject{{"id", id}, {"name", id}, {"rule", rule}, {"chain", chain}, {"exit", exit}, {"severity", severity}, {"detail", detail}};
}
LeakCheck::Result leaking() {
    QJsonObject udp = proto("udp", "MATCH", {"DIRECT"}, "198.51.100.7 (CN)", "leak", "UDP 落到直连: STUN 走了 DIRECT");
    udp["nodeUdp"] = false;
    return LeakCheck::parse(QJsonObject{
        {"leaking", true}, {"tunOwner", "hx-pxy"}, {"strictMode", QJsonObject{{"enabled", false}, {"ipv6", "block"}}},
        {"path", QJsonArray{QJsonObject{{"hop", "app"}, {"label", "chrome"}, {"severity", "warn"}},
                            QJsonObject{{"hop", "tun"}, {"label", "hx-pxy TUN"}, {"severity", "leak"}},
                            QJsonObject{{"hop", "rule"}, {"label", "DOMAIN-SUFFIX claude.ai"}, {"severity", "leak"}},
                            QJsonObject{{"hop", "group"}, {"label", "CLAUDE"}, {"severity", "ok"}},
                            QJsonObject{{"hop", "node"}, {"label", "美国03"}, {"severity", "leak"}},
                            QJsonObject{{"hop", "exit"}, {"label", "203.0.113.47 (US)"}, {"severity", "ok"}}}},
        {"findings", QJsonArray{finding("proxy_exit", "exit", "ok", "claude.ai 出口"), finding("proxy_udp", "node", "leak", "UDP 落到直连"),
                                finding("udp_exit", "exit", "leak", "WebRTC 会露出真实 IP"), finding("route_v6", "tun", "leak", "IPv6 绕过 TUN"),
                                finding("dns_resolver", "dns", "leak", "DNS 解析器"), finding("dns_upstream_direct", "dns", "warn", "DNS 上游直连"),
                                finding("timezone", "app", "warn", "时区与出口地区不符"), finding("doh_route", "dns", "ok", "加密 DNS 走代理"),
                                finding("udp_fallback_direct", "rule", "leak", "UDP 会落到直连")}},
        {"exits", QJsonObject{{"self", exitOf("198.51.100.7", "CN")}, {"selfIpv6", exitOf("2001:db8::23", "CN")},
                              {"proxy", exitOf("203.0.113.47", "US")}, {"proxyUdp", exitOf("198.51.100.7", "CN")},
                              {"dnsResolver", "198.51.100.200 (CN)"}}},
        {"routes", QJsonArray{QJsonObject{{"target", "1.1.1.1:53"}, {"interface", "hx-pxy-tun"}},
                              QJsonObject{{"target", "[2606:4700:4700::1111]:53"}, {"interface", "wlan0"}}}},
        {"locale", QJsonObject{{"timeZone", "Asia/Shanghai"}, {"country", "CN"}, {"language", "zh_CN.UTF-8"}}},
        {"processes", QJsonArray{QJsonObject{{"process", "chrome"}, {"connections", 42}, {"direct", 9}, {"udpFallback", 3}}}},
        {"protocols", QJsonArray{proto("tcp", "DOMAIN-SUFFIX claude.ai", {"CLAUDE", "美国03"}, "203.0.113.47 (US)", "ok", ""), udp,
                                 proto("ipv6", "", {}, "2001:db8::23 (CN)", "leak", "IPv6 绕过 TUN: 走 wlan0")}}});
}
const leakview::Check &byId(const QList<leakview::Check> &checks, const QString &id) {
    for (const auto &c : checks)
        if (c.id == id) return c;
    static const leakview::Check none;
    return none;
}
}  // namespace

class TestLeakView : public QObject {
    Q_OBJECT
private slots:
    void cardsCarryTonesAndFacts() {
        const auto checks = leakview::checks(leaking());
        QCOMPARE(checks.size(), 7);
        const auto &exit = byId(checks, "exit");
        QCOMPARE(exit.tone, QString("success"));
        QCOMPARE(exit.facts[0].value, QString("203.0.113.47 · US"));
        QVERIFY(exit.facts[0].tone.isEmpty());  // the proxied exit differs from the direct one
        const auto &webrtc = byId(checks, "webrtc");
        QCOMPARE(webrtc.tone, QString("danger"));
        QCOMPARE(webrtc.status, QString("泄露"));
        QCOMPARE(webrtc.facts[0].tone, QString("danger"));  // STUN through the proxy saw the real address
        QVERIFY(webrtc.detail.startsWith("UDP 落到直连"));
        QCOMPARE(byId(checks, "ipv6").facts[1].value, QString("wlan0"));
        QCOMPARE(byId(checks, "dns").facts[0].tone, QString("danger"));
        QCOMPARE(byId(checks, "quic").facts[0].value, QString("不支持"));
        QCOMPARE(byId(checks, "quic").facts[1].value, QString("3 条"));
        const auto &tz = byId(checks, "timezone");
        QCOMPARE(tz.tone, QString("warning"));
        QCOMPARE(tz.facts[0].value, QString("Asia/Shanghai · zh_CN"));
        QCOMPARE(byId(checks, "doh").tone, QString("success"));
        QVERIFY(leakview::checks(LeakCheck::Result{}).isEmpty());
    }

    void chainsMarkTheLeakingHops() {
        const auto chains = leakview::chains(leaking());
        QCOMPARE(chains.size(), 4);  // overall + tcp, udp, ipv6
        QCOMPARE(chains[0].name, QString("总览"));
        QCOMPARE(chains[0].tone, QString("danger"));
        QCOMPARE(chains[0].hops[1].name, QString("入口"));
        QCOMPARE(chains[0].hops[1].note, QString("IPv6 绕过 TUN"));
        QCOMPARE(chains[0].hops[2].note, QString("DNS 解析器"));  // DNS findings sit on the rule hop
        const auto &tcp = chains[1];
        QCOMPARE(tcp.hops.size(), 6);
        for (const auto &h : tcp.hops) QCOMPARE(h.tone, QString("success"));
        const auto &udp = chains[2];
        QCOMPARE(udp.name, QString("UDP · WebRTC"));
        QCOMPARE(udp.hops.size(), 5);  // 程序 入口 规则 出站 出口
        QCOMPARE(udp.hops[3].label, QString("DIRECT"));
        QCOMPARE(udp.hops[3].tone, QString("danger"));
        QCOMPARE(udp.hops[3].note, QString("UDP 落到直连"));
        QCOMPARE(udp.hops[4].tone, QString("danger"));
        const auto &v6 = chains[3];
        QCOMPARE(v6.hops.size(), 3);  // no rule, no node
        QCOMPARE(v6.hops[1].tone, QString("danger"));
        QCOMPARE(v6.hops[2].tone, QString("danger"));
    }

    void fixFollowsOwnerAndStrictMode() {
        LeakCheck::Result r = leaking();
        QCOMPARE(leakview::fix(r, false).kind, QString("strict"));
        QCOMPARE(leakview::fix(r, true).kind, QString("advice"));  // stored, not active yet
        r.tunOwner = "none";
        QCOMPARE(leakview::fix(r, false).kind, QString("tun"));
        r.tunOwner = "foreign";
        r.foreignTun = {"Clash Verge"};
        QVERIFY(leakview::fix(r, false).title.contains("Clash Verge"));
        // nothing leaks: the untested proxied exit first, then the time zone, then nothing
        LeakCheck::Result clean = leaking();
        for (auto &f : clean.findings) if (f.severity == "leak") f.severity = "ok";
        clean.proxySkipped = true;
        QCOMPARE(leakview::fix(clean, false).kind, QString("proxy"));
        clean.proxySkipped = false;
        QCOMPARE(leakview::fix(clean, false).kind, QString("advice"));
        for (auto &f : clean.findings) f.severity = "ok";
        QCOMPARE(leakview::fix(clean, false).kind, QString("none"));
        QCOMPARE(leakview::fix(LeakCheck::Result{}, false).kind, QString("none"));
    }

    void variantsReachQml() {
        LeakCheck lc;
        lc.apply(leaking());
        QCOMPARE(lc.checks().size(), 7);
        QCOMPARE(lc.checks()[2].toMap().value("facts").toList().size(), 2);
        QCOMPARE(lc.chains()[2].toMap().value("hops").toList()[3].toMap().value("tone").toString(), QString("danger"));
        QCOMPARE(lc.fix().value("kind").toString(), QString("strict"));
        lc.applyFix();  // no api: nothing runs
        QVERIFY(!lc.strictBusy());
    }
};

QTEST_MAIN(TestLeakView)
#include "test_leak_view.moc"

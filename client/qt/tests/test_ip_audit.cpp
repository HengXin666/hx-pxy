// IP 验货单: a daemon report turned into the dialog's view (labels, findings grouped by axis with source, url and
// time, unknown kept as 未知) and a run's progress rows
#include <QJsonArray>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTest>

#include "core/ip_audit.h"

namespace {
QJsonObject report() {
    QJsonArray findings;
    findings.append(QJsonObject{{"axis", "type"}, {"source", "ip-api"}, {"check", "ip.usage"}, {"value", "hosting"},
                                {"signal", "info"}, {"note", "IP 分类: hosting true"}, {"url", "https://ip-api.com/#198.51.100.45"},
                                {"at", "2026-12-29T12:00:00Z"}});
    findings.append(QJsonObject{{"axis", "live"}, {"source", "reddit"}, {"check", "guest"}, {"value", "blocked"},
                                {"signal", "bad"}, {"penalty", 15}, {"note", "Reddit 游客: 被网络安全策略拦截"},
                                {"url", "https://www.reddit.com/r/popular/"}, {"at", "2026-12-29T12:00:01Z"}});
    findings.append(QJsonObject{{"axis", "reputation"}, {"source", "dnsbl"}, {"signal", "good"}, {"note", "不在 SpamCop"}});
    return QJsonObject{
        {"ip", "198.51.100.45"}, {"asn", 16509}, {"org", "Amazon.com, Inc."}, {"country", "US"},
        {"type", QJsonObject{{"type", "datacenter"}, {"origin", "unknown"}, {"confidence", "high"},
                             {"reasons", QJsonArray{QJsonObject{{"text", "ASN 分类为托管 / 机房"}, {"findings", QJsonArray{0}}}}}}},
        {"quality", QJsonObject{{"grade", "C"}, {"score", 75},
                                {"reasons", QJsonArray{QJsonObject{{"text", "-15 Reddit 游客: 被网络安全策略拦截"}}}}}},
        {"ai", QJsonObject{{"claude", QJsonObject{{"access", "yes"}, {"region", "US"}}}, {"openai", QJsonObject{{"access", "no"}}}}},
        {"findings", findings},
        {"skipped", QJsonArray{QJsonObject{{"source", "abuseipdb"}, {"reason", "no_key"}}}},
        {"tags", QJsonArray{"datacenter", "grade-c"}},
        {"checkedAt", "2026-12-29T12:00:02Z"},
    };
}
}  // namespace

class TestIpAudit : public QObject {
    Q_OBJECT
private slots:
    void reportViewKeepsVerdictsApart() {
        const QVariantMap v = IpAudit::reportView(report());
        QCOMPARE(v.value("typeLabel").toString(), QString("机房"));
        QCOMPARE(v.value("originLabel").toString(), QString("原生 / 广播 未知"));
        QCOMPARE(v.value("confidenceLabel").toString(), QString("把握高"));
        QCOMPARE(v.value("grade").toString(), QString("C"));
        QCOMPARE(v.value("score").toInt(), 75);
        QCOMPARE(v.value("where").toString(), QString("US · AS16509 Amazon.com, Inc."));
        QCOMPARE(v.value("qualityReasons").toList().size(), 1);
    }

    void findingsGroupedWithSources() {
        const QVariantList sections = IpAudit::reportView(report()).value("sections").toList();
        QCOMPARE(sections.size(), 3);
        QCOMPARE(sections[0].toMap().value("label").toString(), QString("游客实测"));  // the strongest signal first
        const QVariantMap reddit = sections[0].toMap().value("rows").toList()[0].toMap();
        QCOMPARE(reddit.value("source").toString(), QString("reddit"));
        QCOMPARE(reddit.value("penalty").toInt(), 15);
        QCOMPARE(reddit.value("url").toString(), QString("https://www.reddit.com/r/popular/"));
        QVERIFY(!reddit.value("at").toString().isEmpty());
        QCOMPARE(sections[2].toMap().value("label").toString(), QString("类型"));
    }

    void unknownStaysUnknown() {
        const QVariantMap v = IpAudit::reportView(QJsonObject{{"ip", "203.0.113.1"},
                                                              {"type", QJsonObject{{"type", "unknown"}}},
                                                              {"quality", QJsonObject{{"grade", "unknown"}, {"score", -1}}}});
        QCOMPARE(v.value("typeLabel").toString(), QString("未知"));
        QCOMPARE(v.value("grade").toString(), QString("未知"));
        QCOMPARE(v.value("gradeTone").toString(), QString("neutral"));
        const QVariantList ai = v.value("ai").toList();
        QCOMPARE(ai.size(), 3);
        QCOMPARE(ai[2].toMap().value("label").toString(), QString("未知"));
        QCOMPARE(IpAudit::skipLabel("no_key"), QString("未配置密钥"));
    }

    void runRowsAndPolling() {
        IpAudit audit(nullptr);
        QSignalSpy changed(&audit, &IpAudit::runChanged);
        audit.applyRun(QJsonObject{{"id", "r1"}, {"state", "running"}, {"total", 2}, {"done", 1},
                                   {"nodes", QJsonArray{QJsonObject{{"node", "香港 01"}, {"state", "done"}, {"type", "pseudo-residential"}, {"grade", "A"}},
                                                        QJsonObject{{"node", "日本 01"}, {"state", "running"}}}}});
        QVERIFY(audit.running());
        QCOMPARE(changed.count(), 1);
        const QVariantList nodes = audit.nodes();
        QCOMPARE(nodes[0].toMap().value("typeLabel").toString(), QString("伪家宽"));
        QCOMPARE(nodes[0].toMap().value("gradeTone").toString(), QString("success"));
        QCOMPARE(nodes[1].toMap().value("stateLabel").toString(), QString("验货中"));
        audit.applyRun(QJsonObject{{"id", "r1"}, {"state", "canceled"}, {"total", 2}, {"done", 1}});
        QVERIFY(!audit.running());
    }

    void autoStatusLine() {
        QCOMPARE(IpAudit::autoTextFrom(QJsonObject{{"auto", false}, {"state", "off"}}), QString("已关闭; 已有的分类组保留"));
        const QJsonObject running{{"auto", true}, {"state", "running"},
                                  {"current", QJsonObject{{"nodes", 7000}, {"traced", 1200}, {"uniqueExits", 300}, {"audited", 120}}}};
        QCOMPARE(IpAudit::autoTextFrom(running), QString("正在验货: 已看 1200 / 7000 个节点, 300 个出口, 验了 120 个"));
        QVERIFY(IpAudit::autoTextFrom(QJsonObject{{"auto", true}, {"state", "paused"}, {"pausedFor", "latency_test"}}).contains("暂停"));
        const QJsonObject idle{{"auto", true}, {"state", "idle"},
                               {"last", QJsonObject{{"traced", 7000}, {"uniqueExits", 350}, {"audited", 0}, {"cacheHits", 6860}, {"traceFailed", 140}}}};
        QVERIFY(IpAudit::autoTextFrom(idle).contains("350 个出口, 验了 0 个, 命中缓存 6860 个, 140 个连不上"));
        const QVariantList classes = IpAudit::classesFrom(QJsonArray{QJsonObject{{"id", "ai"}, {"group", "AI 可用"}, {"count", 12}}});
        QCOMPARE(classes[0].toMap().value("group").toString(), QString("AI 可用"));
        QCOMPARE(classes[0].toMap().value("count").toInt(), 12);
    }
};

QTEST_MAIN(TestIpAudit)
#include "test_ip_audit.moc"

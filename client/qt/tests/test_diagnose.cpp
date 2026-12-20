// 诊断: parsing POST /diagnose answers into stages, verdict labels and the route line, and the closeOnSwitch
// switch on /status (absent on older daemons, which always kept the old connections: reads true).
#include <QJsonArray>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTest>

#include "api/types.h"
#include "core/diagnose.h"

namespace {
QJsonObject answer() {
    QJsonArray stages;
    stages.append(QJsonObject{{"name", "controller"}, {"ms", 2}, {"ok", true}, {"detail", "Mihomo v1.19.29"}});
    stages.append(QJsonObject{{"name", "dns"}, {"ms", 0}, {"ok", true}, {"skipped", true}, {"detail", "IP 地址, 不用解析"}});
    stages.append(QJsonObject{{"name", "node_204"}, {"ms", 0}, {"ok", false}, {"detail", "hk01 → …: 超时或失败"}});
    stages.append(QJsonObject{{"name", "future_stage"}, {"ms", 7}, {"ok", true}, {"detail", ""}});
    return QJsonObject{{"url", "https://www.google.com"}, {"host", "www.google.com"}, {"status", 200},
                       {"rule", "DOMAIN-SUFFIX"}, {"rulePayload", "google.com"},
                       {"chains", QJsonArray{"hk01", "自动", "节点选择"}}, {"node", "hk01"},
                       {"stages", stages}, {"verdict", "node_down"}, {"summary", "节点 hk01 连 generate_204 都超时"}};
}
}  // namespace

class TestDiagnose : public QObject {
    Q_OBJECT
private slots:
    void parsesStages() {
        const auto r = Diagnose::parse(answer());
        QCOMPARE(r.url, QString("https://www.google.com"));
        QCOMPARE(r.status, 200);
        QCOMPARE(r.node, QString("hk01"));
        QCOMPARE(r.stages.size(), 4);
        QCOMPARE(r.stages[0].label, QString("控制器"));
        QCOMPARE(r.stages[0].ms, 2);
        QVERIFY(r.stages[1].skipped);
        QVERIFY(r.stages[1].ok);
        QVERIFY(!r.stages[2].ok);
        QCOMPARE(r.stages[2].label, QString("节点 → 204"));
        QCOMPARE(r.stages[3].label, QString("future_stage"));  // a stage this client does not know keeps its name
    }

    void routeReadsFromTheRuleOut() {
        const auto r = Diagnose::parse(answer());
        QCOMPARE(Diagnose::routeText(r), QString("DOMAIN-SUFFIX,google.com → 节点选择 → 自动 → hk01"));
        QCOMPARE(Diagnose::routeText(Diagnose::Result{}), QString());
    }

    void verdictLabels() {
        QCOMPARE(Diagnose::labelForVerdict("ok"), QString("正常"));
        QCOMPARE(Diagnose::labelForVerdict("node_down"), QString("节点不可用"));
        QCOMPARE(Diagnose::labelForVerdict("blocked_by_rule"), QString("被规则拒绝"));
        QCOMPARE(Diagnose::labelForVerdict("something_new"), QString("something_new"));
    }

    void applyExposesProperties() {
        Diagnose d(nullptr);
        QSignalSpy changed(&d, &Diagnose::changed);
        QVERIFY(!d.done());
        d.apply(Diagnose::parse(answer()));
        QCOMPARE(changed.count(), 1);
        QVERIFY(d.done());
        QVERIFY(!d.running());
        QCOMPARE(d.verdict(), QString("node_down"));
        QCOMPARE(d.verdictLabel(), QString("节点不可用"));
        const auto stages = d.stages();
        QCOMPARE(stages.size(), 4);
        QCOMPARE(stages[0].toMap().value("label").toString(), QString("控制器"));
        QCOMPARE(stages[1].toMap().value("skipped").toBool(), true);
        d.reset();
        QVERIFY(!d.done());
        QVERIFY(d.stages().isEmpty());
    }

    void statusCloseOnSwitch() {
        QVERIFY(api::Status::fromJson(QJsonObject{{"mode", "rule"}}).closeOnSwitch);
        QVERIFY(!api::Status::fromJson(QJsonObject{{"mode", "rule"}, {"closeOnSwitch", false}}).closeOnSwitch);
    }
};

QTEST_GUILESS_MAIN(TestDiagnose)
#include "test_diagnose.moc"

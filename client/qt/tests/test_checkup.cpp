// 一键诊断: parsing POST /checkup and /checkup/repair answers into the ordered chain, labels, and the exported
// report text (redacted again: no home path).
#include <QJsonArray>
#include <QJsonObject>
#include <QSignalSpy>
#include <QTest>

#include "core/checkup.h"

namespace {
QJsonObject answer() {
    QJsonArray checks;
    checks.append(QJsonObject{{"id", "daemon"}, {"title", "守护进程"}, {"status", "pass"}, {"detail", "hx-pxyd 0.3.19 在运行"}});
    checks.append(QJsonObject{{"id", "subscriptions"}, {"title", "订阅"}, {"status", "fail"},
                              {"detail", "41 个监听器被扣下 (pinned_node_unavailable)"}, {"cause", "订阅刷新失败"},
                              {"fix", "去机场后台换新链接"}, {"action", "refresh_sources"}, {"repairable", true}});
    checks.append(QJsonObject{{"id", "proxy"}, {"title", "代理出口"}, {"status", "skip"}, {"detail", "先修好「数据面 Mihomo」"}});
    checks.append(QJsonObject{{"id", "clock"}, {"title", "系统时间"}, {"status", "fail"}, {"detail", "本机比网站时间慢 125 秒"},
                              {"cause", "系统时间慢了 125 秒"}, {"manual", "sudo timedatectl set-ntp true"}});
    return QJsonObject{{"verdict", "fail"}, {"first", "subscriptions"}, {"summary", "订阅: 订阅刷新失败"},
                       {"at", "2026-12-29T15:00:00Z"}, {"durationMs", 812}, {"checks", checks}};
}
}  // namespace

class TestCheckup : public QObject {
    Q_OBJECT
private slots:
    void parsesTheChainInOrder() {
        const auto r = Checkup::parse(answer());
        QCOMPARE(r.verdict, QString("fail"));
        QCOMPARE(r.first, QString("subscriptions"));
        QCOMPARE(r.durationMs, 812);
        QCOMPARE(r.checks.size(), 4);
        QCOMPARE(r.checks[3].manual, QString("sudo timedatectl set-ntp true"));
        QCOMPARE(r.checks[0].id, QString("daemon"));
        QCOMPARE(r.checks[1].action, QString("refresh_sources"));
        QVERIFY(r.checks[1].repairable);
        QVERIFY(!r.checks[2].repairable);
        QVERIFY(r.checks[2].cause.isEmpty());
    }

    void labels() {
        QCOMPARE(Checkup::labelForVerdict("ok"), QString("链路正常"));
        QCOMPARE(Checkup::labelForVerdict("fail"), QString("有故障"));
        QCOMPARE(Checkup::labelForStatus("skip"), QString("跳过"));
        QCOMPARE(Checkup::labelForStatus("new_status"), QString("new_status"));
    }

    void reportTextHasCausesAndNoHomePath() {
        auto r = Checkup::parse(answer());
        r.checks[0].detail = "token file /home/hx/.local/share/hx-pxy/client-token";
        const QString text = Checkup::formatReport(r, "/home/hx");
        QVERIFY(text.contains("结论: 有故障 — 订阅: 订阅刷新失败"));
        QVERIFY(text.contains("[故障] 订阅: 41 个监听器被扣下"));
        QVERIFY(text.contains("    建议: 去机场后台换新链接"));
        QVERIFY(text.contains("    命令: sudo timedatectl set-ntp true"));
        QVERIFY(text.contains("~/.local/share"));
        QVERIFY(!text.contains("/home/hx"));
    }

    void applyExposesProperties() {
        Checkup c(nullptr);
        QSignalSpy changed(&c, &Checkup::changed);
        QVERIFY(!c.done());
        c.apply(Checkup::parse(answer()));
        QVERIFY(c.done());
        QCOMPARE(changed.count(), 1);
        QCOMPARE(c.verdictLabel(), QString("有故障"));
        QCOMPARE(c.checks().size(), 4);
        QCOMPARE(c.checks()[3].toMap().value("manual").toString(), QString("sudo timedatectl set-ntp true"));
        QCOMPARE(c.checks()[1].toMap().value("repairable").toBool(), true);
        QCOMPARE(c.durationMs(), 812);
    }
};

QTEST_GUILESS_MAIN(TestCheckup)
#include "test_checkup.moc"

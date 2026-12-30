// Issue #192: the status facts behind 概览's connection line (tun.active, systemProxy.applied, modeNotice) and the
// line itself (ClientStatus::connectionOf): 已连接 only when traffic really goes through hx-pxy, else why and one button.
#include <QJsonDocument>
#include <QTest>

#include "api/types.h"
#include "core/client_status.h"

namespace {
api::Status parse(const QByteArray &json) { return api::Status::fromJson(QJsonDocument::fromJson(json).object()); }

// a desktop-role status with one profile active and Mihomo running; parts replaced per case
QByteArray status(const QByteArray &mode, const QByteArray &tun, const QByteArray &proxy, const QByteArray &extra = {}) {
    return "{\"mode\":\"" + mode + "\",\"activeProfile\":\"p_1\",\"dataplane\":{\"running\":true,\"lastApplyError\":\"\"},"
           "\"ports\":{\"mixed\":7897},\"role\":{\"current\":\"desktop\"},\"tun\":" + tun + ",\"systemProxy\":" + proxy +
           extra + "}";
}
const QByteArray kTunOff = "{\"enabled\":false,\"available\":true,\"active\":false,\"activeReason\":\"\"}";
const QByteArray kProxyOff = "{\"enabled\":false,\"applied\":false,\"desktop\":\"kde\"}";
const QByteArray kProxyOn = "{\"enabled\":true,\"applied\":true,\"desktop\":\"kde\"}";
}  // namespace

class TestConnectionState : public QObject {
    Q_OBJECT
private slots:
    void parsesFactsAndNotice() {
        const auto s = parse(status("rule", "{\"enabled\":true,\"available\":true,\"active\":false,\"activeReason\":\"device_down\"}",
                                    "{\"enabled\":true,\"applied\":false,\"desktop\":\"kde\"}", ",\"modeNotice\":\"left_global\""));
        QVERIFY(s.valid);
        QVERIFY(s.tunEnabled);
        QVERIFY(!s.tunActive);
        QCOMPARE(s.tunActiveReason, QString("device_down"));
        QVERIFY(s.systemProxyEnabled);
        QVERIFY(!s.systemProxyApplied);
        QCOMPARE(s.modeNotice, QString("left_global"));
        QVERIFY(!(s == parse(status("rule", kTunOff, kProxyOff))));  // a change of the facts reaches QML
    }

    // a daemon from before the facts sends only the switches: they stand in for the facts, as before
    void olderDaemonReadsSwitches() {
        const auto s = parse("{\"mode\":\"rule\",\"activeProfile\":\"p\",\"dataplane\":{\"running\":true},"
                             "\"tun\":{\"enabled\":true,\"available\":true},\"systemProxy\":{\"enabled\":true}}");
        QVERIFY(s.tunActive);
        QVERIFY(s.systemProxyApplied);
        QCOMPARE(s.modeNotice, QString());
        QCOMPARE(ClientStatus::connectionOf(s).code, QString("connected"));
    }

    void connectionLine_data() {
        QTest::addColumn<QByteArray>("json");
        QTest::addColumn<QString>("code");
        QTest::addColumn<QString>("tone");
        QTest::addColumn<QString>("action");
        QTest::newRow("system proxy") << status("rule", kTunOff, kProxyOn) << "connected" << "success" << "";
        QTest::newRow("tun") << status("global", "{\"enabled\":true,\"available\":true,\"active\":true}", kProxyOff)
                             << "connected" << "success" << "";
        QTest::newRow("nothing on") << status("rule", kTunOff, kProxyOff) << "not_taken_over" << "warning" << "system_proxy";
        QTest::newRow("proxy not written") << status("rule", kTunOff, "{\"enabled\":true,\"applied\":false,\"desktop\":\"gnome\"}")
                                           << "system_proxy_not_applied" << "error" << "system_proxy";
        QTest::newRow("tun down") << status("rule", "{\"enabled\":true,\"available\":true,\"active\":false,\"activeReason\":\"withheld\"}", kProxyOff)
                                  << "tun_down" << "error" << "checkup";
        QTest::newRow("direct") << status("direct", kTunOff, kProxyOn) << "direct_mode" << "warning" << "rule";
        QTest::newRow("no profile") << QByteArray("{\"mode\":\"rule\",\"activeProfile\":\"\",\"dataplane\":{\"running\":false}}")
                                    << "no_profile" << "error" << "add_profile";
        QTest::newRow("mihomo down") << QByteArray("{\"mode\":\"rule\",\"activeProfile\":\"p\",\"dataplane\":{\"running\":false},"
                                                   "\"systemProxy\":{\"enabled\":true,\"applied\":true}}")
                                     << "dataplane_down" << "error" << "checkup";
        QTest::newRow("apply error") << QByteArray("{\"mode\":\"rule\",\"activeProfile\":\"p\",\"dataplane\":{\"running\":true,"
                                                   "\"lastApplyError\":\"bad yaml\"}}")
                                     << "apply_error" << "error" << "checkup";
        QTest::newRow("service role") << QByteArray("{\"mode\":\"rule\",\"activeProfile\":\"p\",\"role\":{\"current\":\"service\"}}")
                                      << "service_role" << "info" << "";
    }
    void connectionLine() {
        QFETCH(QByteArray, json);
        QFETCH(QString, code);
        QFETCH(QString, tone);
        QFETCH(QString, action);
        const auto c = ClientStatus::connectionOf(parse(json));
        QCOMPARE(c.code, code);
        QCOMPARE(c.tone, tone);
        QCOMPARE(c.action, action);
        QVERIFY(!c.title.isEmpty());
        QVERIFY(!c.text.isEmpty());
    }

    void connectionTextNamesTheWay() {
        QVERIFY(ClientStatus::connectionOf(parse(status("rule", kTunOff, kProxyOn))).text.contains("系统代理"));
        QVERIFY(ClientStatus::connectionOf(parse(status("global", "{\"enabled\":true,\"active\":true}", kProxyOff))).text.contains("全局"));
        QVERIFY(ClientStatus::connectionOf(parse(status("rule", kTunOff, "{\"enabled\":true,\"applied\":false,\"desktop\":\"gnome\"}")))
                    .text.contains("GNOME"));
        QVERIFY(ClientStatus::connectionOf(api::Status{}).code.isEmpty());  // nothing from hx-pxyd yet
    }

    void propertiesFollowSet() {
        ClientStatus st;
        int changes = 0;
        connect(&st, &ClientStatus::changed, this, [&] { ++changes; });
        st.set(parse(status("rule", kTunOff, kProxyOff, ",\"modeNotice\":\"left_global\"")));
        QCOMPARE(st.connection(), QString("not_taken_over"));
        QCOMPARE(st.modeNotice(), QString("left_global"));
        st.set(parse(status("rule", kTunOff, kProxyOn)));
        QCOMPARE(st.connection(), QString("connected"));
        QCOMPARE(st.connectionTone(), QString("success"));
        QVERIFY(st.systemProxyApplied());
        QCOMPARE(st.modeNotice(), QString());
        QCOMPARE(changes, 2);
    }
};

QTEST_GUILESS_MAIN(TestConnectionState)
#include "test_connection_state.moc"

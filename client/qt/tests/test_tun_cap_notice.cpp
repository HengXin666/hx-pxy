// Issue #89 d3: tun.bypassReason from /status, and the one-time "TUN 权限缺失" tray notification per daemon binary
// (tray/tun_cap_notice.h, remembered in AppSettings).
#include <QDateTime>
#include <QFile>
#include <QJsonDocument>
#include <QSettings>
#include <QTemporaryDir>
#include <QTest>

#include "api/types.h"
#include "core/app_settings.h"
#include "core/client_status.h"
#include "tray/tun_cap_notice.h"

namespace {
api::Status parse(const char *json) { return api::Status::fromJson(QJsonDocument::fromJson(json).object()); }

const char *const kLost = "{\"mode\":\"rule\",\"tun\":{\"enabled\":true,\"available\":true,\"reason\":\"\","
                          "\"bypassReason\":\"no_capability\",\"active\":true,\"activeReason\":\"\"}}";
const char *const kFine = "{\"mode\":\"rule\",\"tun\":{\"enabled\":true,\"available\":true,\"reason\":\"\","
                          "\"bypassReason\":\"\",\"active\":true,\"activeReason\":\"\"}}";
const char *const kOld = "{\"mode\":\"rule\",\"tun\":{\"enabled\":false,\"available\":false,\"reason\":\"no_capability\"}}";
}  // namespace

class TestTunCapNotice : public QObject {
    Q_OBJECT
private slots:
    void parsesBypassReason() {
        const auto lost = parse(kLost);
        QVERIFY(lost.valid);
        QCOMPARE(lost.tunBypassReason, QString("no_capability"));
        QCOMPARE(lost.tunReason, QString());
        QVERIFY(tray::bypassCapMissing(lost));
        QVERIFY(tray::tunCapMissing(lost));

        const auto fine = parse(kFine);
        QCOMPARE(fine.tunBypassReason, QString());
        QVERIFY(!tray::bypassCapMissing(fine));
        QVERIFY(!tray::tunCapMissing(fine));
        QVERIFY(!(lost == fine));  // a change of bypassReason alone reaches QML (ClientStatus::changed)

        // older daemons have no bypassReason; tun.reason alone still offers 启用 TUN 权限
        const auto old = parse(kOld);
        QCOMPARE(old.tunBypassReason, QString());
        QVERIFY(!tray::bypassCapMissing(old));
        QVERIFY(tray::tunCapMissing(old));
    }

    void exposedToQml() {
        ClientStatus st;
        st.set(parse(kLost));
        QCOMPARE(st.property("tunBypassReason").toString(), QString("no_capability"));
        st.set(parse(kFine));
        QCOMPARE(st.property("tunBypassReason").toString(), QString());
    }

    void shouldNotify() {
        const QString nc = QStringLiteral("no_capability");
        QVERIFY(tray::shouldNotifyTunCap(true, nc, "10:1", ""));
        QVERIFY(tray::shouldNotifyTunCap(true, nc, "10:2", "10:1"));   // binary replaced since the last notice
        QVERIFY(!tray::shouldNotifyTunCap(true, nc, "10:1", "10:1"));  // already told for this binary
        QVERIFY(!tray::shouldNotifyTunCap(true, "", "10:1", ""));      // capability present
        QVERIFY(!tray::shouldNotifyTunCap(false, nc, "10:1", ""));     // external daemon: not ours to setcap
        QVERIFY(!tray::shouldNotifyTunCap(true, nc, "", ""));          // binary unknown
        QVERIFY(!tray::shouldNotifyTunCap(true, "other", "10:1", ""));
        QVERIFY(tray::tunCapNoticeText().contains("局域网与直连绕行规则没有生效"));
        QVERIFY(tray::tunCapNoticeText().contains("「启用 TUN 权限…」"));
    }

    void binaryKey() {
        QTemporaryDir dir;
        const QString path = dir.filePath("hx-pxyd");
        QCOMPARE(tray::daemonBinaryKey(path), QString());
        QCOMPARE(tray::daemonBinaryKey(QString()), QString());
        QCOMPARE(tray::daemonBinaryKey(dir.path()), QString());  // a directory is not a binary
        {
            QFile f(path);
            QVERIFY(f.open(QIODevice::WriteOnly));
            f.write("v1");
            f.close();
            QVERIFY(f.open(QIODevice::ReadWrite));
            QVERIFY(f.setFileTime(QDateTime::fromMSecsSinceEpoch(1700000000000), QFileDevice::FileModificationTime));
        }
        const QString k1 = tray::daemonBinaryKey(path);
        QCOMPARE(k1, QString("2:1700000000000"));
        QCOMPARE(tray::daemonBinaryKey(path), k1);  // stable across starts
        {
            // the launcher's refreshCopy writes a new file when content changes
            QFile::remove(path);
            QFile f(path);
            QVERIFY(f.open(QIODevice::WriteOnly));
            f.write("v2-new");
            f.close();
        }
        QVERIFY(tray::daemonBinaryKey(path) != k1);
    }

    void noticePersistsPerBinary() {
        QTemporaryDir dir;
        QSettings::setPath(QSettings::IniFormat, QSettings::UserScope, dir.path());
        const QString nc = QStringLiteral("no_capability");
        {
            AppSettings s;
            QCOMPARE(s.tunCapNoticeKey(), QString());
            QVERIFY(tray::shouldNotifyTunCap(true, nc, "10:1", s.tunCapNoticeKey()));
            s.setTunCapNoticeKey("10:1");
        }
        AppSettings again;  // next start, same binary: quiet
        QVERIFY(!tray::shouldNotifyTunCap(true, nc, "10:1", again.tunCapNoticeKey()));
        QVERIFY(tray::shouldNotifyTunCap(true, nc, "12:5", again.tunCapNoticeKey()));
    }
};

QTEST_GUILESS_MAIN(TestTunCapNotice)
#include "test_tun_cap_notice.moc"

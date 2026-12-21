// Issue #87: login autostart is on by default. The first run with no decision on record writes the autostart
// entry and records the decision; a later 关 from the 设置 toggle sticks across restarts.
#include <QFile>
#include <QSettings>
#include <QSignalSpy>
#include <QTemporaryDir>
#include <QTest>

#include "core/app_settings.h"
#include "core/autostart.h"

class TestAutostartDefault : public QObject {
    Q_OBJECT
    QTemporaryDir m_conf, m_xdg;

private slots:
    void init() {
        QSettings::setPath(QSettings::IniFormat, QSettings::UserScope, m_conf.path());
        qputenv("XDG_CONFIG_HOME", m_xdg.path().toUtf8());
        QSettings(QSettings::IniFormat, QSettings::UserScope, "HX", "hx-pxy-client").clear();
        QFile::remove(autostart::desktopFilePath());
    }

    void firstRunTurnsItOn() {
        AppSettings s;
        QSignalSpy changed(&s, &AppSettings::autostartChanged);
        QVERIFY(!s.autostart());
        QVERIFY(s.applyAutostartDefault());
        QVERIFY(s.autostart());
        QVERIFY(QFile::exists(autostart::desktopFilePath()));
        QCOMPARE(changed.size(), 1);
        // only once
        QVERIFY(!s.applyAutostartDefault());
    }

    void offChoiceSticks() {
        {
            AppSettings s;
            QVERIFY(s.applyAutostartDefault());
            s.setAutostart(false);
            QVERIFY(!s.autostart());
        }
        AppSettings next; // next start
        QVERIFY(!next.applyAutostartDefault());
        QVERIFY(!next.autostart());
        QVERIFY(!QFile::exists(autostart::desktopFilePath()));
    }

    // The toggle records either answer as the user's decision, so the default never overrides it.
    void toggleBeforeDefaultCounts() {
        {
            AppSettings s;
            s.setAutostart(false);
        }
        AppSettings next;
        QVERIFY(!next.applyAutostartDefault());
        QVERIFY(!next.autostart());
    }
};

QTEST_GUILESS_MAIN(TestAutostartDefault)
#include "test_autostart_default.moc"

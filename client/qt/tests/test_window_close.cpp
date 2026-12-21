// Issue #87: closing the main window hides it to the tray (the first time with a one-time notification that is
// remembered in AppSettings); without a tray closing is 退出.
#include <QSettings>
#include <QTemporaryDir>
#include <QTest>

#include "core/app_settings.h"
#include "tray/window_close.h"

class TestWindowClose : public QObject {
    Q_OBJECT
private slots:
    void decisions() {
        QCOMPARE(tray::onWindowClosed(true, false), tray::CloseAction::HideFirstTime);
        QCOMPARE(tray::onWindowClosed(true, true), tray::CloseAction::Hide);
        QCOMPARE(tray::onWindowClosed(false, false), tray::CloseAction::Quit);
        QCOMPARE(tray::onWindowClosed(false, true), tray::CloseAction::Quit);
        QVERIFY(tray::hiddenHintText().contains("仍在托盘运行"));
        QVERIFY(tray::hiddenHintText().contains("「退出」"));
    }

    void hintShownPersists() {
        QTemporaryDir dir;
        QSettings::setPath(QSettings::IniFormat, QSettings::UserScope, dir.path());
        {
            AppSettings s;
            QVERIFY(!s.trayHintShown());
            s.setTrayHintShown(true);
        }
        AppSettings again;
        QVERIFY(again.trayHintShown());
        QCOMPARE(tray::onWindowClosed(true, again.trayHintShown()), tray::CloseAction::Hide);
    }
};

QTEST_GUILESS_MAIN(TestWindowClose)
#include "test_window_close.moc"

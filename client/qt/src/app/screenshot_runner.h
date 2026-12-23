// --screenshot-dir <dir> --screenshot-all: waits for live data, walks every page in dark and light, grabs the
// window to PNG, writes tray icon samples, then quits. Used for visual review under Xvfb.
#pragma once

#include <QElapsedTimer>
#include <QObject>
#include <QStringList>
#include <QTimer>

class QQuickItem;
class QQuickWindow;
class Backend;
class SiteTester;

class ScreenshotRunner : public QObject {
    Q_OBJECT
public:
    ScreenshotRunner(QQuickWindow *window, Backend *backend, QString dir, QStringList shots, QStringList themes,
                     QString prefix, QObject *parent = nullptr);

    void start();
    // the "tests" shot seeds its finished results (the mock has no internet)
    void setSiteTester(SiteTester *t) { m_siteTester = t; }

    static QStringList allShots();

private:
    void waitForData();
    void next();
    void grab();
    void writeTrayIcons();
    // shots Main.qml does not know: overview-hover pins the speed chart's tooltip
    void prepareExtra(const QString &name);
    void finish(int code);

    QQuickWindow *m_window;
    Backend *m_backend;
    QString m_dir;
    QStringList m_shots, m_themes;
    QString m_prefix;
    int m_theme = 0, m_shot = -1, m_waited = 0;
    QTimer m_timer;
    // page switch → first frame drawn after it, printed per shot (what a stutter costs, #102)
    QElapsedTimer m_switch;
    QMetaObject::Connection m_frame;
    SiteTester *m_siteTester = nullptr;
};

// --screenshot-dir <dir> --screenshot-all: waits for live data, walks every page in dark and light, grabs the
// window to PNG, writes tray icon samples, then quits. Used for visual review under Xvfb.
#pragma once

#include <QObject>
#include <QStringList>
#include <QTimer>

class QQuickWindow;
class Backend;

class ScreenshotRunner : public QObject {
    Q_OBJECT
public:
    ScreenshotRunner(QQuickWindow *window, Backend *backend, QString dir, QStringList shots, QStringList themes,
                     QString prefix, QObject *parent = nullptr);

    void start();

    static QStringList allShots();

private:
    void waitForData();
    void next();
    void grab();
    void writeTrayIcons();
    void finish(int code);

    QQuickWindow *m_window;
    Backend *m_backend;
    QString m_dir;
    QStringList m_shots, m_themes;
    QString m_prefix;
    int m_theme = 0, m_shot = -1, m_waited = 0;
    QTimer m_timer;
};

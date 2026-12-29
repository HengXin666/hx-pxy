// System tray: live speed icon (托盘样式: HX-UI-Qt TrayIndicator, numbers, or app icon) redrawn each second, tooltip with exact rates, and the menu (mode, system proxy, TUN,
// one submenu per selector group, open window, copy proxy command, 退出: stop the managed daemon and restore the network).
#pragma once

#include <QObject>
#include <QPointer>
#include <QTimer>

class QAction;
class QActionGroup;
class QMenu;
class QSystemTrayIcon;
class Backend;

class TrayController : public QObject {
    Q_OBJECT
public:
    explicit TrayController(Backend *backend, QObject *parent = nullptr);
    ~TrayController() override;

    bool available() const;
    // 退出 takes the icon away first, so the app looks gone while the network is restored.
    void hideIcon();
    // The bundled daemon is ours, so "启用 TUN 权限" can setcap its mihomo (daemon/daemon_launcher.h).
    void setDaemonManaged(bool managed);
    // A balloon / desktop notification from the tray icon.
    void showMessage(const QString &title, const QString &text);

signals:
    void showWindowRequested();
    // 退出: restore the network, stop the daemon when it is ours, quit (the only way out, issue #87)
    void quitRequested();
    void enableTunRequested();

private:
    void buildMenu();
    void syncState();
    void rebuildGroups();
    void redraw();
    bool darkPanel() const;

    Backend *m_backend;
    QSystemTrayIcon *m_tray = nullptr;
    QMenu *m_menu = nullptr;
    QActionGroup *m_modeGroup = nullptr;
    QAction *m_modeRule = nullptr, *m_modeGlobal = nullptr, *m_modeDirect = nullptr;
    QAction *m_sysProxy = nullptr, *m_tun = nullptr, *m_groupsAnchor = nullptr, *m_copyCmd = nullptr;
    QAction *m_tunSetup = nullptr;
    QAction *m_role = nullptr;  // 角色: switches service <-> desktop proxy (CLIENT.md §18)
    bool m_daemonManaged = false;
    QList<QPointer<QMenu>> m_groupMenus;
    QString m_groupsSignature;
    QTimer m_tick;
    qint64 m_lastUp = -1, m_lastDown = -1;
    int m_lastState = -1;
};

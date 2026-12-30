#include "tray/tray_controller.h"

#include <QActionGroup>
#include <QGuiApplication>
#include <QMenu>
#include <QStyleHints>
#include <QSystemTrayIcon>

#include "core/backend.h"
#include "core/client_status.h"
#include "core/format.h"
#include "models/group_model.h"
#include "models/traffic_history.h"
#include "tray/tray_icon_renderer.h"
#include "tray/tun_cap_notice.h"

#include <QLocale>
#include <desktop/trayindicator.h>

TrayController::TrayController(Backend *backend, QObject *parent) : QObject(parent), m_backend(backend) {
    m_tray = new QSystemTrayIcon(this);
    m_menu = new QMenu();
    buildMenu();
    m_tray->setContextMenu(m_menu);
    connect(m_tray, &QSystemTrayIcon::activated, this, [this](QSystemTrayIcon::ActivationReason r) {
        if (r == QSystemTrayIcon::Trigger || r == QSystemTrayIcon::DoubleClick) emit showWindowRequested();
    });
    connect(backend->status(), &ClientStatus::changed, this, &TrayController::syncState);
    connect(backend, &Backend::connectedChanged, this, &TrayController::syncState);
    connect(backend->tunOp(), &SwitchOp::changed, this, &TrayController::syncState);
    connect(backend->systemProxyOp(), &SwitchOp::changed, this, &TrayController::syncState);
    connect(backend, &Backend::groupsReplaced, this, &TrayController::rebuildGroups);
    // The menu may be open when groups change; rebuild once it closes so items never vanish under the cursor.
    connect(m_menu, &QMenu::aboutToHide, this, [this] { QTimer::singleShot(0, this, &TrayController::rebuildGroups); });
    m_tick.setInterval(1000);
    connect(&m_tick, &QTimer::timeout, this, &TrayController::redraw);
    m_tick.start();
    syncState();
    redraw();
    m_tray->show();
}

TrayController::~TrayController() { delete m_menu; }

void TrayController::setDaemonManaged(bool managed) {
    m_daemonManaged = managed;
    syncState();
}

void TrayController::showMessage(const QString &title, const QString &text) {
    m_tray->showMessage(title, text, QSystemTrayIcon::Information, 8000);
}

bool TrayController::available() const { return QSystemTrayIcon::isSystemTrayAvailable(); }

void TrayController::hideIcon() {
    if (m_tray) m_tray->hide();
}

bool TrayController::darkPanel() const {
    const QString env = qEnvironmentVariable("HX_PXY_TRAY_THEME");
    if (env == QLatin1String("light")) return false;
    if (env == QLatin1String("dark")) return true;
    // Panels are dark far more often than not; only an explicit light scheme flips the text dark.
    return QGuiApplication::styleHints()->colorScheme() != Qt::ColorScheme::Light;
}

void TrayController::buildMenu() {
    m_menu->addAction(QStringLiteral("打开主窗口"), this, &TrayController::showWindowRequested);
    // 一键体检 (#190): the window comes up on 概览 with the checkup running, so a broken network is one click away
    m_menu->addAction(QStringLiteral("一键体检"), this, [this] {
        emit showWindowRequested();
        m_backend->checkup()->requestOpen();
    });
    m_menu->addSeparator();

    m_modeGroup = new QActionGroup(this);
    m_modeGroup->setExclusive(true);
    const auto mode = [this](const QString &label, const QString &value) {
        QAction *a = m_menu->addAction(label);
        a->setCheckable(true);
        m_modeGroup->addAction(a);
        connect(a, &QAction::triggered, this, [this, value] { m_backend->setMode(value); });
        return a;
    };
    m_modeRule = mode(QStringLiteral("规则模式"), QStringLiteral("rule"));
    m_modeGlobal = mode(QStringLiteral("全局模式"), QStringLiteral("global"));
    m_modeDirect = mode(QStringLiteral("直连模式"), QStringLiteral("direct"));
    m_menu->addSeparator();

    // A switch to the desktop proxy with something to take over opens the window's confirmation first.
    m_role = m_menu->addAction(QStringLiteral("角色: 服务"));
    connect(m_role, &QAction::triggered, this, [this] {
        const bool service = m_backend->status()->serviceRole();
        if (service && !m_backend->status()->value().roleTakeover.isEmpty()) emit showWindowRequested();
        m_backend->requestRole(service ? QStringLiteral("desktop") : QStringLiteral("service"));
    });
    m_sysProxy = m_menu->addAction(QStringLiteral("系统代理"));
    m_sysProxy->setCheckable(true);
    connect(m_sysProxy, &QAction::triggered, this, [this](bool on) { m_backend->setSystemProxy(on); });
    m_tun = m_menu->addAction(QStringLiteral("TUN 模式"));
    m_tun->setCheckable(true);
    connect(m_tun, &QAction::triggered, this, [this](bool on) { m_backend->setTun(on); });
    m_tunSetup = m_menu->addAction(QStringLiteral("启用 TUN 权限…"), this, &TrayController::enableTunRequested);
    m_tunSetup->setVisible(false);
    m_groupsAnchor = m_menu->addSeparator();

    m_copyCmd = m_menu->addAction(QStringLiteral("复制终端代理命令"), this, [this] {
        m_backend->copyText(m_backend->proxyCommand(), QStringLiteral("终端代理命令"));
    });
    m_menu->addSeparator();
    // One way out (issue #87): closing the window only hides it; 退出 stops the proxy and restores the network.
    m_menu->addAction(QStringLiteral("退出"), this, &TrayController::quitRequested);
}

void TrayController::syncState() {
    const auto &s = m_backend->status()->value();
    const bool live = m_backend->connected() && s.valid;
    for (QAction *a : m_modeGroup->actions()) a->setEnabled(live);
    m_modeRule->setChecked(s.mode == QLatin1String("rule"));
    m_modeGlobal->setChecked(s.mode == QLatin1String("global"));
    m_modeDirect->setChecked(s.mode == QLatin1String("direct"));
    // While a switch's PUT runs it shows the asked-for state and takes no click (core/switch_op.h).
    const SwitchOp *proxyOp = m_backend->systemProxyOp(), *tunOp = m_backend->tunOp();
    const bool service = m_backend->status()->serviceRole();
    m_role->setVisible(live && m_backend->status()->roleKnown());
    m_role->setText(service ? QStringLiteral("角色: 服务 · 切到桌面代理…") : QStringLiteral("角色: 桌面代理 · 切到服务"));
    m_sysProxy->setEnabled(live && !service && !proxyOp->pending());
    m_sysProxy->setChecked(proxyOp->shown(s.systemProxyEnabled));
    m_tun->setChecked(tunOp->shown(s.tunEnabled));
    // TUN stays clickable to turn off even when unavailable; turning on needs availability.
    m_tun->setEnabled(live && !tunOp->pending() && (s.tunAvailable || s.tunEnabled));
    m_tun->setText(live && !s.tunAvailable
                       ? QStringLiteral("TUN 模式 (%1)").arg(ClientStatus::reasonText(s.tunReason, s.foreignTun))
                       : QStringLiteral("TUN 模式"));
    m_copyCmd->setEnabled(s.mixedPort > 0);
    // One-time pkexec setcap, offered when the missing capability blocks TUN on our own mihomo, or when our hx-pxyd
    // lost it (an update replaced the stable copy) and cannot write the bypass ip rules.
    m_tunSetup->setVisible(m_daemonManaged && live && tray::tunCapMissing(s));
    if (!live) rebuildGroups();
    redraw();
}

namespace {
constexpr int kTrayMembers = 50;
}  // namespace

void TrayController::rebuildGroups() {
    if (m_menu->isVisible()) return;
    const bool live = m_backend->connected();
    QString sig;
    const auto &groups = m_backend->groups()->all();
    if (live)
        for (const auto &g : groups) {
            if (g.type != QLatin1String("select") || g.hidden) continue;
            sig += g.name + '\x1f' + g.now + '\x1f';
            for (const auto &n : g.all) sig += n.name + '\x1e';
        }
    if (sig == m_groupsSignature) return;
    m_groupsSignature = sig;
    for (const auto &menu : std::as_const(m_groupMenus))
        if (menu) {
            m_menu->removeAction(menu->menuAction());
            menu->deleteLater();
        }
    m_groupMenus.clear();
    if (!live) return;
    QAction *before = m_groupsAnchor;
    for (const auto &g : groups) {
        if (g.type != QLatin1String("select") || g.hidden) continue;
        auto *sub = new QMenu(QStringLiteral("%1  ·  %2").arg(g.name, g.now), m_menu);
        auto *exclusive = new QActionGroup(sub);
        // a pool of thousands would be a menu of thousands: list the first kTrayMembers and the current one
        int listed = 0;
        for (const auto &n : g.all) {
            if (listed >= kTrayMembers && n.name != g.now) continue;
            ++listed;
            QAction *a = sub->addAction(n.name);
            a->setCheckable(true);
            a->setChecked(n.name == g.now);
            exclusive->addAction(a);
            const QString group = g.name, node = n.name;
            connect(a, &QAction::triggered, this, [this, group, node] { m_backend->selectNode(group, node); });
        }
        if (listed < g.all.size()) {
            sub->addSeparator();
            sub->addAction(QStringLiteral("共 %1 个, 其余在 代理 页").arg(g.all.size()))->setEnabled(false);
        }
        m_menu->insertMenu(before, sub);
        m_groupMenus << sub;
    }
}

void TrayController::redraw() {
    const auto *t = m_backend->traffic();
    const bool live = m_backend->connected();
    const qint64 up = live ? t->up() : 0, down = live ? t->down() : 0;
    // 托盘样式 (设置): indicator = HX-UI-Qt's glyph meter (no digits; numbers in the tooltip), text = the numbers
    // drawn into the icon, icon = the static app icon.
    const QString style = m_backend->prefs()->trayStyle();
    const int styleId = style == QLatin1String("text") ? 1 : style == QLatin1String("icon") ? 2 : 0;
    const int state = (live ? 1 : 0) | (darkPanel() ? 2 : 0) | (styleId << 2);
    if (up != m_lastUp || down != m_lastDown || state != m_lastState) {
        m_lastUp = up;
        m_lastDown = down;
        m_lastState = state;
        const QIcon app = tray::appIcon();
        if (styleId == 2 && !app.isNull()) {
            m_tray->setIcon(app);
        } else if (styleId == 1) {
            // Offline there is no rate to draw: show the app icon (the drawn "offline" icon if it is missing).
            const QIcon fallback = live ? QIcon() : app;
            m_tray->setIcon(!fallback.isNull() ? fallback : tray::speedIcon(up, down, {darkPanel(), live}));
        } else {
            hxui::TrayIndicator::Style st;
            st.darkPanel = darkPanel();
            // the Plasma widget's colours: upload amber, download teal (tray_icon_renderer.cpp, plasmoid main.qml)
            st.up = st.darkPanel ? QColor("#f5a524") : QColor("#92400e");
            st.down = st.darkPanel ? QColor("#2dd4bf") : QColor("#115e59");
            const auto ind = !live ? hxui::TrayIndicator::Offline
                             : (up < 1024 && down < 1024) ? hxui::TrayIndicator::Idle
                                                          : hxui::TrayIndicator::Busy;
            m_tray->setIcon(hxui::TrayIndicator::icon(double(up), double(down), ind, st));
        }
    }
    const auto &s = m_backend->status()->value();
    QString tip;
    if (!live) {
        tip = QStringLiteral("HX-Pxy\n未连接: %1").arg(m_backend->connectionError());
    } else {
        const QString mode = s.mode == QLatin1String("global") ? QStringLiteral("全局")
                             : s.mode == QLatin1String("direct") ? QStringLiteral("直连")
                                                                 : QStringLiteral("规则");
        // exact rates: the indicator icon carries no digits
        tip = QStringLiteral("HX-Pxy · %1模式\n↑ %2 (%3 B/s)\n↓ %4 (%5 B/s)\n系统代理 %6 · TUN %7")
                  .arg(mode, fmt::speed(up), QLocale::c().toString(up), fmt::speed(down), QLocale::c().toString(down),
                       s.systemProxyEnabled ? QStringLiteral("开") : QStringLiteral("关"),
                       s.tunEnabled ? QStringLiteral("开") : QStringLiteral("关"));
    }
    if (m_tray->toolTip() != tip) m_tray->setToolTip(tip);
}

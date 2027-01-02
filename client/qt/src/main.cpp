// hx-pxy-client: Qt Quick frontend for hx-pxyd's client profile (docs/CLIENT.md §6.2, docs/CLIENT_API.md).
#include <QApplication>
#include <QCommandLineParser>
#include <QDateTime>
#include <QDir>
#include <QIcon>
#include <QJsonDocument>
#include <QJsonObject>
#include <QQmlApplicationEngine>
#include <QQmlContext>
#include <QtQml/qqml.h>
#include <QQuickStyle>
#include <QQuickWindow>
#include <QTimer>
#include <functional>
#include <memory>
#include <optional>

#include "app/frame_log.h"
#include "hxpxy_version.h"

#include "app/screenshot_runner.h"
#include "api/api_client.h"
#include "app/single_instance.h"
#include "app/handover_state.h"
#include "core/server_nodes.h"
#include "core/server_egress.h"
#include "core/server_entry.h"
#include "core/server_groups.h"
#include "core/server_relay.h"
#include "core/server_services.h"
#include "core/server_remotes.h"
#include "core/client_forwards.h"
#include "core/env_fix.h"
#include "core/listener_repin.h"
#include "core/remote_terminal.h"
#include "core/server_residential.h"
#include "core/app_settings.h"
#include "core/backend.h"
#include "core/client_status.h"
#include "core/agent_access.h"
#include "core/leak_check.h"
#include "core/node_board.h"
#include "core/rule_topology.h"
#include "core/smart_pick.h"
#include "core/node_cleanup.h"
#include "core/exit_ip.h"
#include "core/site_test.h"
#include "daemon/daemon_launcher.h"
#include "desktop/plasmoid_installer.h"
#include "models/connection_filter.h"
#include "models/brand_match.h"
#include "models/connection_model.h"
#include "models/group_model.h"
#include "models/log_model.h"
#include "models/node_model.h"
#include "models/profile_model.h"
#include "models/rule_model.h"
#include "models/topology_model.h"
#include "models/traffic_history.h"
#include "tray/tray_controller.h"
#include "tray/tray_icon_renderer.h"
#include "tray/tun_cap_notice.h"
#include "tray/window_close.h"

#include <HxUi/HxUi.h>
#include <update/updater.h>  // hxui::HxUpdater (HX-UI-Qt)
#include <brands.h>          // hxui::HxBrands (HX-UI-Qt), the matcher behind brand::forName / forHost

namespace {

void registerTypes() {
    // Types reached through Backend's properties; QML reads them, never creates them. Their own URI: registering
    // into "HxPxy" by hand would mark that module as present and skip its generated registration (SpeedChart).
    qmlRegisterAnonymousType<ClientStatus>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<GroupModel>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<NodeModel>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<ConnectionModel>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<ConnectionFilter>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<LogModel>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<LogFilter>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<RuleFilter>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<ProfileModel>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<TrafficHistory>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<AppSettings>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<UiPrefs>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<SpeedTest>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<Diagnose>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<Checkup>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<RuleGroupModel>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<RuleProviderModel>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<KeyedRowModel>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<TopologyRuleRows>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<TargetSearch>("HxPxy.Backend", 1);
    qmlRegisterAnonymousType<NodeGroups>("HxPxy.Backend", 1);
    // created by pages (import HxPxy.Backend): the 拓扑 aggregation and the 概览 出口 IP lookup
    qmlRegisterType<TopologyModel>("HxPxy.Backend", 1, 0, "TopologyModel");
    qmlRegisterType<ExitIpProbe>("HxPxy.Backend", 1, 0, "ExitIpProbe");
    qmlRegisterType<AgentAccess>("HxPxy.Backend", 1, 0, "AgentAccess");
    qmlRegisterType<LeakCheck>("HxPxy.Backend", 1, 0, "LeakCheck");
    qmlRegisterType<NodeBoard>("HxPxy.Backend", 1, 0, "NodeBoard");
    qmlRegisterAnonymousType<SiteTester>("HxPxy.Backend", 1);
}

void raise(QQuickWindow *w) {
    if (!w) return;
    w->show();
    if (w->visibility() == QWindow::Minimized) w->showNormal();
    w->raise();
    w->requestActivate();
}

}  // namespace

/*
 * 界面只用 HX-UI-Qt: hxui::init 装令牌与外壳, 自更新交给 HxUpdater
 * .agents/notes/implemented/feature/2026-12-19-client-ui-hx-ui-qt.md
 */
int main(int argc, char *argv[]) {
    QApplication app(argc, argv);
    QApplication::setOrganizationName("HX");
    QApplication::setApplicationName("hx-pxy-client");
    QApplication::setApplicationDisplayName("HX-Pxy");
    QApplication::setApplicationVersion(HXPXY_VERSION);
    QApplication::setDesktopFileName("hx-pxy");  // packaging/hx-pxy.desktop
    QApplication::setQuitOnLastWindowClosed(false);  // closing the window hides to the tray (or is 退出 without one)

    QCommandLineParser cli;
    cli.setApplicationDescription("hx-pxy 桌面客户端");
    cli.addHelpOption();
    cli.addVersionOption();
    const QCommandLineOption hidden("hidden", "Start in the tray without showing the window.");
    const QCommandLineOption page("page", "Open on page <n>: 0 概览 1 代理 2 配置 3 连接 4 规则 5 日志 6 设置 7 拓扑 8 测试 9 节点 10 出口 11 中转 12 服务器 13 终端 (远程时) 14 端口映射 15 泄露检测.", "n");
    const QCommandLineOption theme("theme", "Theme for this session: system, dark or light.", "theme");
    const QCommandLineOption replace("replace", "Take the window over from a running HX-Pxy even of the same build (the daemon keeps running).");
    const QCommandLineOption shotDir("screenshot-dir", "Write page screenshots to <dir>.", "dir");
    const QCommandLineOption shotAll("screenshot-all", "Capture every page in dark and light, then exit.");
    const QCommandLineOption shotPages("screenshot-pages", "Comma separated subset of shots.", "names");
    const QCommandLineOption shotThemes("screenshot-themes", "Comma separated themes (default dark,light).", "names");
    const QCommandLineOption shotPrefix("screenshot-prefix", "File name prefix for screenshots.", "prefix");
    const QCommandLineOption shotSize("screenshot-size", "Window size for screenshots, WxH (default 1220x800).", "size");
    cli.addOptions({hidden, page, theme, replace, shotDir, shotAll, shotPages, shotThemes, shotPrefix, shotSize});
    cli.process(app);

    const bool screenshot = cli.isSet(shotDir) && (cli.isSet(shotAll) || cli.isSet(shotPages));

    // A newer build takes the UI over from the running one; the daemon, proxy and TUN stay (#109, single_instance.h).
    SingleInstance single(SingleInstance::defaultName());
    const instance::Hello self{instance::kProtocol, QStringLiteral(HXPXY_VERSION),
                               instance::buildId(QCoreApplication::applicationFilePath()), QCoreApplication::applicationPid(),
                               cli.isSet(replace)};
    bool tookOver = false; // launched while another instance ran, and took its UI over
    if (!screenshot) {
        const SingleInstance::Contact peer = single.contact(self);
        tookOver = peer.kind == SingleInstance::Contact::Handover || peer.kind == SingleInstance::Contact::NoReply;
        switch (peer.kind) {
        case SingleInstance::Contact::NoneRunning: break;
        case SingleInstance::Contact::Show: return 0;
        case SingleInstance::Contact::Handover:
            // it saved its window state and quits its UI only; wait for it so one tray icon shows at a time
            if (!SingleInstance::waitGone(peer.peerPid, 5000)) qWarning("[instance] 旧实例 5 秒内没有退出, 继续启动");
            qInfo("[instance] 已从运行中的实例接管界面");
            break;
        case SingleInstance::Contact::NoReply:
            // a v1 instance (it raised on the hello, which is all it knows): replace it without its 退出
            if (!SingleInstance::replaceV1(peer.peerPid, 5000)) return 0;
            qInfo("[instance] 已替换旧版实例 (pid %lld)", peer.peerPid);
            break;
        }
        if (!single.listen(self)) {
            // an instance started in the same instant holds the socket (autostart plus session restore, #125)
            if (single.contact(self).kind == SingleInstance::Contact::Show) return 0;
            qWarning("[instance] cannot listen on %s", qPrintable(SingleInstance::defaultName()));
        }
    }

    QQuickStyle::setStyle("Basic");
    hxui::init(app);
    const QIcon icon = tray::appIcon();
    QApplication::setWindowIcon(icon.isNull() ? tray::speedIcon(0, 0, {true, true}) : icon);

    AppSettings settings;
    if (cli.isSet(theme)) settings.overrideTheme(cli.value(theme));
    // the client is the one entry: it starts with the session unless the user turned that off (issue #87)
    if (!screenshot && settings.applyAutostartDefault()) qInfo("[autostart] 已默认开启登录时启动");
    Backend backend(&settings);
    // 测试 page: site tiles go through the client's own inbound (mixed, else HTTP, else SOCKS5 port)
    SiteTester siteTester(&settings);
    QObject::connect(backend.status(), &ClientStatus::changed, &siteTester, [&siteTester, st = backend.status()] {
        if (st->mixedPort() > 0) siteTester.setProxy(QStringLiteral("127.0.0.1"), st->mixedPort());
        else if (st->httpPort() > 0) siteTester.setProxy(QStringLiteral("127.0.0.1"), st->httpPort());
        else siteTester.setProxy(QStringLiteral("127.0.0.1"), st->socksPort(), QNetworkProxy::Socks5Proxy);
    });

    // Which hx-pxyd to use, starting the bundled one when nothing usable answers (daemon/launch_plan.h).
    hxpxy::daemon::DaemonLauncher launcher(hxpxy::daemon::DaemonLauncher::inputsFromEnvironment(settings.baseUrl()));
    QObject::connect(&launcher, &hxpxy::daemon::DaemonLauncher::ready, &backend,
                     [&settings, &backend](const hxpxy::daemon::Plan &plan) {
                         settings.setSessionConnection(plan.baseUrl, plan.tokenFile);
                         backend.start();
                     });
    // 立即重试 on the banner: start our unit again when it is down, then reconnect (an external one: reconnect only)
    QObject::connect(&launcher, &hxpxy::daemon::DaemonLauncher::ensured, &backend,
                     [&backend](bool ok, const QString &message) {
                         if (!ok) emit backend.toast(message, true);
                         backend.reconnect();
                     });
    // the launcher restarts our daemon while connected (启用 TUN 权限): an expected drop, not a disconnect
    QObject::connect(&launcher, &hxpxy::daemon::DaemonLauncher::restartExpected, &backend,
                     [&backend] { backend.expectRestart(QStringLiteral("正在重启后台以应用 TUN 权限…")); });
    QObject::connect(&launcher, &hxpxy::daemon::DaemonLauncher::tunSetupFinished, &backend,
                     [&backend](bool ok, const QString &message) {
                         emit backend.toast(message, !ok);
                         if (ok) backend.reconnect();  // re-reads /status: TUN availability
                     });

    // Self-update (HX-UI-Qt's HxUpdater): client-v* releases of hx-pxy, preferences in [update] of
    // ~/.config/HX/hx-pxy-client.conf. Restart keeps the daemon and the proxy running: only the UI is replaced,
    // after this instance has released the single-instance socket (handleRestart off).
    hxui::HxUpdater updater;
    updater.setProperty("owner", QStringLiteral("HengXin666"));
    updater.setProperty("repo", QStringLiteral("hx-pxy"));
    updater.setProperty("currentVersion", QStringLiteral(HXPXY_VERSION));
    updater.setProperty("tagPrefix", QStringLiteral("client-v"));
    updater.setProperty("assetPattern", QStringLiteral("HX-Pxy-{version}-x86_64.AppImage"));
    updater.setProperty("urlEnv", QStringLiteral("HX_PXY_UPDATE_URL"));
    updater.setProperty("stableLink", QStringLiteral("HX-Pxy.AppImage"));  // packaging/install-local.sh
    updater.setProperty("desktopFiles", QStringList{QStringLiteral("{config}/autostart/hx-pxy-client.desktop"),
                                                    QStringLiteral("{data}/applications/hx-pxy.desktop")});
    updater.setProperty("handleRestart", false);
    updater.setSettingsGroup(QStringLiteral("update"));
    // The check and the download take the profile's fastest node: hx-pxyd's fetch listener (CLIENT_API §3.6)
    QObject::connect(&backend, &Backend::connectedChanged, &updater, [&backend, &updater] {
        if (!backend.connected()) return;
        backend.apiClient()->sendJson(
            "POST", QStringLiteral("/fetch-proxy"), QJsonDocument(QJsonObject{}), &updater,
            [&updater](const api::Reply &r) {
                updater.setProxy(r.ok() ? r.json().object().value(QStringLiteral("address")).toString() : QString());
            },
            false);
    });
    QString restartPath;
    // what the next process restores (window, page, remote target); set once the window exists
    std::function<void()> saveHandover = [] {};
    QObject::connect(&updater, &hxui::HxUpdater::restartRequested, &app, [&restartPath, &saveHandover](const QString &path) {
        restartPath = path;
        saveHandover();
        QCoreApplication::quit();
    });

    registerTypes();
    brand::setResolver(&hxui::HxBrands::brandFor);
    PlasmoidInstaller plasmoid;  // before the engine: QML bindings read it until the engine is gone
    ServerNodes serverNodes(backend.apiClient());  // 节点 page: the daemon's own pool (/api/v1)
    ServerResidential serverResidential(backend.apiClient());  // 节点 · 住宅 tab
    ServerGroups serverGroups(backend.apiClient(), backend.groups());  // 出口 page
    ServerEgress serverEgress(backend.apiClient());
    ServerRelay serverRelay(backend.apiClient());  // 中转 / 入口 page
    ServerServices serverServices(backend.apiClient());  // its 新建 / 编辑代理服务 dialog
    ServerEntry serverEntry(backend.apiClient());
    // 服务器 page; its target (this daemon or a remote through it) is what every server page above talks to
    ServerRemotes serverRemotes(backend.apiClient());
    QObject::connect(&serverRemotes, &ServerRemotes::targetChanged, &app,
                     [&serverNodes, &serverResidential, &serverGroups, &serverEgress, &serverRelay, &serverEntry] {
                         serverNodes.refresh();
                         serverResidential.refresh();
                         serverGroups.refresh();
                         serverEgress.refresh();
                         serverRelay.refresh();
                         serverEntry.refresh();
                     });
    RemoteTerminal remoteTerminal(backend.apiClient());  // 终端 page: the shell of the remote being managed
    ClientForwards clientForwards(backend.apiClient());  // 端口映射 page: this machine's ssh -L forwards
    EnvFix envFix(backend.apiClient());  // 设置 · 修复环境
    ListenerRepin listenerRepin(backend.apiClient());  // 体检 / 中转: 改钉预览
    RuleTopology ruleTopology(backend.apiClient());  // 规则拓扑: every rule and where it goes, retarget, node groups
    SmartPick smartPick(backend.apiClient());  // 智能选配: purpose × region slots, toggle, unpin
    NodeCleanup nodeCleanup(backend.apiClient());  // 节点池 · 清理: dead-node plan, confirm, tombstones
    QQmlApplicationEngine engine;
    engine.rootContext()->setContextProperty("backend", &backend);
    engine.rootContext()->setContextProperty("serverNodes", &serverNodes);
    engine.rootContext()->setContextProperty("serverResidential", &serverResidential);
    engine.rootContext()->setContextProperty("serverGroups", &serverGroups);
    engine.rootContext()->setContextProperty("serverEgress", &serverEgress);
    engine.rootContext()->setContextProperty("serverRelay", &serverRelay);
    engine.rootContext()->setContextProperty("serverServices", &serverServices);
    engine.rootContext()->setContextProperty("serverEntry", &serverEntry);
    engine.rootContext()->setContextProperty("serverRemotes", &serverRemotes);
    engine.rootContext()->setContextProperty("remoteTerminal", &remoteTerminal);
    engine.rootContext()->setContextProperty("clientForwards", &clientForwards);
    engine.rootContext()->setContextProperty("envFix", &envFix);
    engine.rootContext()->setContextProperty("listenerRepin", &listenerRepin);
    engine.rootContext()->setContextProperty("ruleTopology", &ruleTopology);
    engine.rootContext()->setContextProperty("smartPick", &smartPick);
    engine.rootContext()->setContextProperty("nodeCleanup", &nodeCleanup);
    engine.rootContext()->setContextProperty("qtVersion", QString::fromLatin1(qVersion()));
    engine.rootContext()->setContextProperty("appVersion", QStringLiteral(HXPXY_VERSION));
    engine.rootContext()->setContextProperty("appUpdater", &updater);
    engine.rootContext()->setContextProperty("daemon", &launcher);
    engine.rootContext()->setContextProperty("plasmoid", &plasmoid);
    engine.rootContext()->setContextProperty("siteTester", &siteTester);
    engine.rootContext()->setContextProperty("screenshotMode", screenshot);
    engine.loadFromModule("HxPxy", "Main");
    if (engine.rootObjects().isEmpty()) return 1;
    auto *window = qobject_cast<QQuickWindow *>(engine.rootObjects().constFirst());
    installFrameLog(window);

    saveHandover = [window, &serverRemotes] {
        HandoverState h;
        h.page = window->property("page").toInt();
        h.hidden = !window->isVisible() || window->visibility() == QWindow::Minimized;
        if (window->visibility() == QWindow::Windowed) h.geometry = window->geometry();
        h.remoteTarget = serverRemotes.targetId();
        h.fromVersion = QStringLiteral(HXPXY_VERSION);
        h.writtenAtMs = QDateTime::currentMSecsSinceEpoch();
        if (!h.save(HandoverState::defaultPath())) qWarning("[handover] cannot write %s", qPrintable(HandoverState::defaultPath()));
    };
    // Left by the previous process (self-update restart, or an older build handing over): restore it once.
    const std::optional<HandoverState> handed =
        screenshot ? std::nullopt : HandoverState::take(HandoverState::defaultPath(), QDateTime::currentMSecsSinceEpoch());

    TrayController *tray = nullptr;
    // Set once 退出 runs, and after the event loop: tearing the window down must not count as closing it.
    auto quitting = std::make_shared<bool>(false);
    if (!screenshot) {
        tray = new TrayController(&backend, &app);
        // 退出 (tray, or closing the window without a tray): restore the network, stop our daemon, quit. Once.
        // The window and icon go first: restoring waits for the TUN-off Apply (issue #174), and the user should
        // not watch a frozen window while it and the unit stop run.
        const auto quitAll = [&backend, &launcher, quitting, window, tray] {
            if (*quitting) return;
            *quitting = true;
            window->hide();
            tray->hideIcon();
            backend.restoreNetwork([&launcher] {
                launcher.stopIfManaged();
                QCoreApplication::quit();
            });
        };
        QObject::connect(tray, &TrayController::showWindowRequested, window, [window] { raise(window); });
        QObject::connect(tray, &TrayController::quitRequested, &app, quitAll);
        // Closing the window (X, Alt+F4, Ctrl+W) hides it while there is a tray (AppWindow.closeHides); the
        // first time the tray says the proxy keeps running. Without a tray, closing is 退出.
        QObject::connect(window, &QWindow::visibleChanged, &app, [tray, &settings, quitAll, quitting](bool visible) {
            if (visible || *quitting) return;
            switch (tray::onWindowClosed(tray->available(), settings.trayHintShown())) {
            case tray::CloseAction::Quit: return quitAll();
            case tray::CloseAction::HideFirstTime:
                tray->showMessage(tray::hiddenHintTitle(), tray::hiddenHintText());
                settings.setTrayHintShown(true);
                return;
            case tray::CloseAction::Hide: return;
            }
        });
        QObject::connect(tray, &TrayController::enableTunRequested, &launcher,
                         &hxpxy::daemon::DaemonLauncher::enableTun);
        QObject::connect(&launcher, &hxpxy::daemon::DaemonLauncher::changed, tray,
                         [tray, &launcher] { tray->setDaemonManaged(launcher.managed()); });
        // Our hx-pxyd lost CAP_NET_ADMIN (an update replaced it): say so once per binary (tray/tun_cap_notice.h).
        QObject::connect(backend.status(), &ClientStatus::changed, tray, [tray, &backend, &launcher, &settings] {
            const QString reason = backend.status()->value().tunBypassReason;
            const QString key = launcher.managed() && !reason.isEmpty()
                                    ? tray::daemonBinaryKey(QDir(launcher.plan().binDir).filePath(QStringLiteral("hx-pxyd")))
                                    : QString();
            if (!tray::shouldNotifyTunCap(launcher.managed(), reason, key, settings.tunCapNoticeKey())) return;
            tray->showMessage(tray::tunCapNoticeTitle(), tray::tunCapNoticeText());
            settings.setTunCapNoticeKey(key);
        });
        QObject::connect(&single, &SingleInstance::showRequested, window, [window] { raise(window); });
        // A newer build took over: hand it the window state and quit the UI only. No 退出: the daemon, the system
        // proxy and TUN are left exactly as they are. The socket goes first, so it never unlinks the newcomer's.
        QObject::connect(&single, &SingleInstance::handoverRequested, &app, [&single, &saveHandover, quitting] {
            if (*quitting) return;
            *quitting = true;
            saveHandover();
            qInfo("[instance] 新版本接管界面, 本进程只退出界面");
            QTimer::singleShot(0, &single, [&single] {
                single.close();
                QCoreApplication::quit();
            });
        });
    }

    // Screenshot mode runs against HX_PXY_URL (the mock) and never starts a daemon.
    if (screenshot) backend.start();
    else launcher.start();
    if (!screenshot) updater.checkOnStartup();

    if (handed && handed->geometry.isValid()) window->setGeometry(handed->geometry);
    // Without a tray there is no way back to a hidden window, so show it regardless of --hidden.
    // A launch that took over was asked for by the user: show the window unless it says --hidden. The self-update
    // restart keeps whatever the window was.
    const bool startHidden = handed && !tookOver ? handed->hidden : cli.isSet(hidden);
    if (screenshot || !startHidden || !tray || !tray->available()) raise(window);
    window->setProperty("trayAvailable", tray && tray->available());
    if (handed) window->setProperty("page", qBound(0, handed->page, 15));
    if (cli.isSet(page)) window->setProperty("page", qBound(0, cli.value(page).toInt(), 15));
    if (handed && !handed->remoteTarget.isEmpty()) {
        // the remote being managed comes back once this daemon answers (it relays the remote)
        auto conn = std::make_shared<QMetaObject::Connection>();
        *conn = QObject::connect(&backend, &Backend::connectedChanged, &serverRemotes,
                                 [conn, &backend, &serverRemotes, id = handed->remoteTarget] {
                                     if (!backend.connected()) return;
                                     QObject::disconnect(*conn);
                                     serverRemotes.switchTo(id);
                                 });
    }
    if (handed && handed->fromVersion != QLatin1String(HXPXY_VERSION))
        emit backend.toast(QStringLiteral("已更新到 v%1, 后台继续运行").arg(QStringLiteral(HXPXY_VERSION)), false);

    ScreenshotRunner *runner = nullptr;
    if (screenshot) {
        const QStringList shots = cli.isSet(shotPages) ? cli.value(shotPages).split(',', Qt::SkipEmptyParts)
                                                       : ScreenshotRunner::allShots();
        const QStringList themes = cli.isSet(shotThemes) ? cli.value(shotThemes).split(',', Qt::SkipEmptyParts)
                                                         : QStringList{"dark", "light"};
        if (cli.isSet(shotSize)) {
            const QStringList wh = cli.value(shotSize).split('x');
            if (wh.size() == 2) window->resize(wh.at(0).toInt(), wh.at(1).toInt());
        }
        runner = new ScreenshotRunner(window, &backend, cli.value(shotDir), shots, themes, cli.value(shotPrefix), &app);
        runner->setSiteTester(&siteTester);
        runner->start();
    }
    const int rc = app.exec();
    *quitting = true;
    delete tray;
    if (!restartPath.isEmpty()) {
        single.close();
        // the original arguments (--hidden, --theme) minus --page: the handover file carries the page now
        hxui::HxUpdater::startDetachedClean(restartPath, restartArguments(QCoreApplication::arguments().mid(1)));
    }
    return rc;
}

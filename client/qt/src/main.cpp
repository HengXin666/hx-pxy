// hx-pxy-client: Qt Quick frontend for hx-pxyd's client profile (docs/CLIENT.md §6.2, docs/CLIENT_API.md).
#include <QApplication>
#include <QFontDatabase>
#include <QCommandLineParser>
#include <QFileInfo>
#include <QIcon>
#include <QProcess>
#include <QSettings>
#include <QQmlApplicationEngine>
#include <QQmlContext>
#include <QtQml/qqml.h>
#include <QQuickStyle>
#include <QQuickWindow>

#include "hxpxy_version.h"

#include "app/screenshot_runner.h"
#include "app/single_instance.h"
#include "core/app_settings.h"
#include "core/backend.h"
#include "core/client_status.h"
#include "daemon/daemon_launcher.h"
#include "models/connection_filter.h"
#include "models/connection_model.h"
#include "models/group_model.h"
#include "models/log_model.h"
#include "models/node_model.h"
#include "models/profile_model.h"
#include "models/rule_model.h"
#include "models/traffic_history.h"
#include "tray/tray_controller.h"
#include "tray/tray_icon_renderer.h"
#include "update/installer.h"
#include "update/updater.h"

namespace {

// HX-UI's mono stack, first installed family wins; else the system fixed font.
QString monoFamily() {
    for (const char *f : {"Geist Mono", "JetBrains Mono", "Noto Sans Mono", "DejaVu Sans Mono"})
        if (QFontDatabase::hasFamily(QString::fromLatin1(f))) return QString::fromLatin1(f);
    return QFontDatabase::systemFont(QFontDatabase::FixedFont).family();
}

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
}

void raise(QQuickWindow *w) {
    if (!w) return;
    w->show();
    if (w->visibility() == QWindow::Minimized) w->showNormal();
    w->raise();
    w->requestActivate();
}

// Update preferences live next to the UI preferences (~/.config/HX/hx-pxy-client.conf, [update]).
hxpxy::UpdatePrefs loadUpdatePrefs() {
    QSettings s(QSettings::IniFormat, QSettings::UserScope, "HX", "hx-pxy-client");
    return {s.value("update/autoCheck", true).toBool(), s.value("update/autoInstall", false).toBool(),
            s.value("update/lastCheck", 0).toLongLong()};
}

void saveUpdatePrefs(const hxpxy::UpdatePrefs &p) {
    QSettings s(QSettings::IniFormat, QSettings::UserScope, "HX", "hx-pxy-client");
    s.setValue("update/autoCheck", p.autoCheck);
    s.setValue("update/autoInstall", p.autoInstall);
    s.setValue("update/lastCheck", p.lastCheck);
}

// Self-update restart: the new AppImage must not inherit this one's mount paths from AppRun.
void startDetachedClean(const QString &path) {
    QProcess p;
    QProcessEnvironment e = QProcessEnvironment::systemEnvironment();
    for (const char *k : {"LD_LIBRARY_PATH", "QT_PLUGIN_PATH", "QML_IMPORT_PATH", "QML2_IMPORT_PATH", "APPDIR",
                          "APPIMAGE", "ARGV0", "OWD"})
        e.remove(QString::fromLatin1(k));
    p.setProgram(path);
    p.setProcessEnvironment(e);
    p.startDetached();
}

}  // namespace

int main(int argc, char *argv[]) {
    QApplication app(argc, argv);
    QApplication::setOrganizationName("HX");
    QApplication::setApplicationName("hx-pxy-client");
    QApplication::setApplicationDisplayName("HX-Pxy");
    QApplication::setApplicationVersion(HXPXY_VERSION);
    QApplication::setDesktopFileName("hx-pxy");  // packaging/hx-pxy.desktop
    QApplication::setQuitOnLastWindowClosed(false);  // closing the window hides to the tray

    QCommandLineParser cli;
    cli.setApplicationDescription("hx-pxy 桌面客户端");
    cli.addHelpOption();
    cli.addVersionOption();
    const QCommandLineOption hidden("hidden", "Start in the tray without showing the window.");
    const QCommandLineOption page("page", "Open on page <n>: 0 概览 1 代理 2 配置 3 连接 4 规则 5 日志 6 设置.", "n");
    const QCommandLineOption theme("theme", "Theme for this session: system, dark or light.", "theme");
    const QCommandLineOption shotDir("screenshot-dir", "Write page screenshots to <dir>.", "dir");
    const QCommandLineOption shotAll("screenshot-all", "Capture every page in dark and light, then exit.");
    const QCommandLineOption shotPages("screenshot-pages", "Comma separated subset of shots.", "names");
    const QCommandLineOption shotThemes("screenshot-themes", "Comma separated themes (default dark,light).", "names");
    const QCommandLineOption shotPrefix("screenshot-prefix", "File name prefix for screenshots.", "prefix");
    cli.addOptions({hidden, page, theme, shotDir, shotAll, shotPages, shotThemes, shotPrefix});
    cli.process(app);

    const bool screenshot = cli.isSet(shotDir) && (cli.isSet(shotAll) || cli.isSet(shotPages));

    SingleInstance single(SingleInstance::defaultName());
    if (!screenshot) {
        if (single.notifyRunning()) return 0;
        single.listen();
    }

    QQuickStyle::setStyle("Basic");
    const QIcon icon = tray::appIcon();
    QApplication::setWindowIcon(icon.isNull() ? tray::speedIcon(0, 0, {true, true}) : icon);

    AppSettings settings;
    if (cli.isSet(theme)) settings.overrideTheme(cli.value(theme));
    Backend backend(&settings);

    // Which hx-pxyd to use, starting the bundled one when nothing usable answers (daemon/launch_plan.h).
    hxpxy::daemon::DaemonLauncher launcher(hxpxy::daemon::DaemonLauncher::inputsFromEnvironment(settings.baseUrl()));
    QObject::connect(&launcher, &hxpxy::daemon::DaemonLauncher::ready, &backend,
                     [&settings, &backend](const hxpxy::daemon::Plan &plan) {
                         settings.setSessionConnection(plan.baseUrl, plan.tokenFile);
                         backend.start();
                     });
    QObject::connect(&launcher, &hxpxy::daemon::DaemonLauncher::tunSetupFinished, &backend,
                     [&backend](bool ok, const QString &message) {
                         emit backend.toast(message, !ok);
                         if (ok) backend.reconnect();  // re-reads /status: TUN availability
                     });

    // $APPIMAGE resolved: launched through the HX-Pxy.AppImage link, the versioned file is what gets replaced.
    const QString appImage = qEnvironmentVariableIsEmpty("APPIMAGE")
                                 ? QString()
                                 : QFileInfo(qEnvironmentVariable("APPIMAGE")).canonicalFilePath();
    hxpxy::Updater updater({HXPXY_VERSION, appImage, hxpxy::Updater::defaultReleaseUrl(),
                            hxpxy::update::defaultDesktopFiles()},
                           loadUpdatePrefs());
    QObject::connect(&updater, &hxpxy::Updater::prefsChanged, &updater, [&updater] { saveUpdatePrefs(updater.prefs()); });
    QString restartPath;
    // Restart keeps the daemon and the proxy running: only the UI is replaced.
    QObject::connect(&updater, &hxpxy::Updater::restartRequested, &app, [&restartPath](const QString &path) {
        restartPath = path;
        QCoreApplication::quit();
    });

    registerTypes();
    QQmlApplicationEngine engine;
    engine.rootContext()->setContextProperty("backend", &backend);
    engine.rootContext()->setContextProperty("monoFamily", monoFamily());
    engine.rootContext()->setContextProperty("qtVersion", QString::fromLatin1(qVersion()));
    engine.rootContext()->setContextProperty("appVersion", QStringLiteral(HXPXY_VERSION));
    engine.rootContext()->setContextProperty("updater", &updater);
    engine.rootContext()->setContextProperty("daemon", &launcher);
    engine.loadFromModule("HxPxy", "Main");
    if (engine.rootObjects().isEmpty()) return 1;
    auto *window = qobject_cast<QQuickWindow *>(engine.rootObjects().constFirst());

    TrayController *tray = nullptr;
    if (!screenshot) {
        tray = new TrayController(&backend, &app);
        QObject::connect(tray, &TrayController::showWindowRequested, window, [window] { raise(window); });
        QObject::connect(tray, &TrayController::quitRequested, &app, [&backend, &launcher](bool restore) {
            // 退出 (还原代理) also stops the bundled daemon when it is ours; 关闭界面 leaves it running.
            if (restore) backend.restoreNetwork([&launcher] {
                launcher.stopIfManaged();
                QCoreApplication::quit();
            });
            else QCoreApplication::quit();
        });
        QObject::connect(tray, &TrayController::enableTunRequested, &launcher,
                         &hxpxy::daemon::DaemonLauncher::enableTun);
        QObject::connect(&launcher, &hxpxy::daemon::DaemonLauncher::changed, tray,
                         [tray, &launcher] { tray->setDaemonManaged(launcher.managed()); });
        QObject::connect(&single, &SingleInstance::messageReceived, window, [window] { raise(window); });
    }

    // Screenshot mode runs against HX_PXY_URL (the mock) and never starts a daemon.
    if (screenshot) backend.start();
    else launcher.start();
    if (!screenshot) updater.checkOnStartup();

    // Without a tray there is no way back to a hidden window, so show it regardless of --hidden.
    if (screenshot || !cli.isSet(hidden) || !tray || !tray->available()) raise(window);
    window->setProperty("trayAvailable", tray && tray->available());
    if (cli.isSet(page)) window->setProperty("page", qBound(0, cli.value(page).toInt(), 6));

    ScreenshotRunner *runner = nullptr;
    if (screenshot) {
        const QStringList shots = cli.isSet(shotPages) ? cli.value(shotPages).split(',', Qt::SkipEmptyParts)
                                                       : ScreenshotRunner::allShots();
        const QStringList themes = cli.isSet(shotThemes) ? cli.value(shotThemes).split(',', Qt::SkipEmptyParts)
                                                         : QStringList{"dark", "light"};
        runner = new ScreenshotRunner(window, &backend, cli.value(shotDir), shots, themes, cli.value(shotPrefix), &app);
        runner->start();
    }
    const int rc = app.exec();
    delete tray;
    if (!restartPath.isEmpty()) {
        single.close();
        startDetachedClean(restartPath);
    }
    return rc;
}

// hx-pxy-client: Qt Quick frontend for hx-pxyd's client profile (docs/CLIENT.md §6.2, docs/CLIENT_API.md).
#include <QApplication>
#include <QFontDatabase>
#include <QCommandLineParser>
#include <QIcon>
#include <QQmlApplicationEngine>
#include <QQmlContext>
#include <QtQml/qqml.h>
#include <QQuickStyle>
#include <QQuickWindow>

#include "app/screenshot_runner.h"
#include "app/single_instance.h"
#include "core/app_settings.h"
#include "core/backend.h"
#include "core/client_status.h"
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

}  // namespace

int main(int argc, char *argv[]) {
    QApplication app(argc, argv);
    QApplication::setOrganizationName("HX");
    QApplication::setApplicationName("hx-pxy-client");
    QApplication::setApplicationDisplayName("HX-Pxy");
    QApplication::setApplicationVersion(HXPXY_VERSION);
    QApplication::setDesktopFileName("hx-pxy-client");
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
    QApplication::setWindowIcon(tray::speedIcon(0, 0, {true, true}));

    AppSettings settings;
    if (cli.isSet(theme)) settings.overrideTheme(cli.value(theme));
    Backend backend(&settings);

    registerTypes();
    QQmlApplicationEngine engine;
    engine.rootContext()->setContextProperty("backend", &backend);
    engine.rootContext()->setContextProperty("monoFamily", monoFamily());
    engine.rootContext()->setContextProperty("qtVersion", QString::fromLatin1(qVersion()));
    engine.loadFromModule("HxPxy", "Main");
    if (engine.rootObjects().isEmpty()) return 1;
    auto *window = qobject_cast<QQuickWindow *>(engine.rootObjects().constFirst());

    TrayController *tray = nullptr;
    if (!screenshot) {
        tray = new TrayController(&backend, &app);
        QObject::connect(tray, &TrayController::showWindowRequested, window, [window] { raise(window); });
        QObject::connect(tray, &TrayController::quitRequested, &app, [&backend](bool restore) {
            if (restore) backend.restoreNetwork([] { QCoreApplication::quit(); });
            else QCoreApplication::quit();
        });
        QObject::connect(&single, &SingleInstance::messageReceived, window, [window] { raise(window); });
    }

    backend.start();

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
    return rc;
}

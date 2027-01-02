#include "app/screenshot_runner.h"

#include <QCoreApplication>
#include <QDir>
#include <QImage>
#include <QQuickItem>
#include <QQuickWindow>
#include <QSGRendererInterface>
#include <cstdio>

#include "core/app_settings.h"
#include "core/backend.h"
#include "core/client_status.h"
#include "core/site_test.h"
#include "models/connection_model.h"
#include "models/group_model.h"
#include "models/traffic_history.h"
#include "tray/tray_icon_renderer.h"
#include "hxpxy_version.h"

namespace {
constexpr int kPollMs = 250;
constexpr int kMaxWaitMs = 70000;
constexpr int kSettleMs = 1400;

// Shots Main.qml's prepareShot does not know: open its base shot, then call a demo function on the page.
struct Extra {
    const char *shot, *base, *page, *method;
};
constexpr Extra kExtras[] = {
    {"proxies-testing", "proxies", "ProxiesPage", "demoTesting"},
    {"proxies-groups", "proxies", "ProxiesPage", "demoGroups"},
    {"proxies-ipaudit", "proxies", "ProxiesPage", "demoIpAudit"},
    {"connections-detail", "connections", "ConnectionsPage", "demoDetail"},
    {"nodes-open", "nodes", "NodesPage", "demoOpen"},
    {"overview-firstrun", "overview", "OverviewPage", "demoFirstRun"},
    {"nodes-add", "nodes", "NodesPage", "demoAdd"},
    {"connections-diagnose", "connections", "ConnectionsPage", "demoDiagnose"},
    {"overview-checkup-envfix", "overview-checkup", "CheckupDialog", "demoEnvFix"},
    {"overview-checkup-repair", "overview-checkup", "CheckupDialog", "demoRepair"},
    {"overview-checkup-repin", "overview-checkup", "CheckupDialog", "demoRepin"},
    {"settings-ipaudit", "settings", "SettingsPage", "demoIpAudit"},
    // 网速 (#253, #259): 测一下 running, the board by speed, one node's results; the sampler and 切换后断开旧连接 in 设置
    {"board-speed-testing", "board", "NodeBoardPage", "demoSpeedTesting"},
    {"board-speed", "board", "NodeBoardPage", "demoSpeed"},
    {"board-speed-history", "board", "NodeBoardPage", "demoSpeedHistory"},
    {"settings-speed", "settings", "SettingsPage", "demoSpeed"},
    {"settings-ipkeys", "settings", "SettingsPage", "demoIpKeys"},
};

const Extra *extraFor(const QString &shot) {
    for (const Extra &e : kExtras)
        if (shot == QLatin1String(e.shot)) return &e;
    return nullptr;
}

// The page instance of a QML type (class names read "ConnectionsPage_QMLTYPE_12").
QQuickItem *findPage(QQuickItem *item, const char *type) {
    if (!item) return nullptr;
    if (QString::fromLatin1(item->metaObject()->className()).startsWith(QLatin1String(type) + QLatin1Char('_')))
        return item;
    for (QQuickItem *child : item->childItems())
        if (QQuickItem *hit = findPage(child, type)) return hit;
    return nullptr;
}
// A non-item QML object (a Dialog is a QQuickPopup) of a type anywhere under the window.
QObject *findObject(QObject *root, const char *type) {
    const QString prefix = QLatin1String(type) + QLatin1Char('_');
    for (QObject *o : root->findChildren<QObject *>())
        if (QString::fromLatin1(o->metaObject()->className()).startsWith(prefix)) return o;
    return nullptr;
}
// How many items of a QML type exist under `item`: the delegate count a page pays for (NodeTile on 代理).
int countType(QQuickItem *item, const char *type) {
    if (!item) return 0;
    int n = QString::fromLatin1(item->metaObject()->className()).startsWith(QLatin1String(type) + QLatin1Char('_'));
    for (QQuickItem *child : item->childItems()) n += countType(child, type);
    return n;
}
}  // namespace

ScreenshotRunner::ScreenshotRunner(QQuickWindow *window, Backend *backend, QString dir, QStringList shots,
                                   QStringList themes, QString prefix, QObject *parent)
    : QObject(parent),
      m_window(window),
      m_backend(backend),
      m_dir(std::move(dir)),
      m_shots(std::move(shots)),
      m_themes(std::move(themes)),
      m_prefix(std::move(prefix)) {
    m_timer.setSingleShot(true);
}

QStringList ScreenshotRunner::allShots() {
    return {"overview", "overview-guide", "overview-checkup", "proxies", "proxies-folded", "proxies-big", "proxies-menu", "proxies-speedtest", "proxies-streaming", "proxies-groupmenu",
            "proxies-refused", "proxies-hidden", "profiles", "profiles-editor",
            "profiles-import", "connections", "rules", "rules-expanded", "logs", "settings", "settings-mid", "settings-about", "settings-agent",
            "overview-hover", "topology", "tests", "tests-dialog",
            "tests-menu", "proxies-testing", "proxies-groups", "proxies-ipaudit", "connections-detail", "nodes", "nodes-open", "nodes-residential", "nodes-provider", "nodes-channel", "exit", "exit-dialog", "relay", "relay-lan", "relay-secret", "relay-entry",
            "relay-service", "relay-service-edit", "relay-tenant",
            "servers", "servers-add", "servers-remote", "terminal-code", "terminal", "forwards", "forwards-edit",
            "board", "board-groups", "board-consumers", "board-flow", "board-batch", "overview-firstrun", "leak", "leak-udp", "leak-fixed",
            "nodes-add", "connections-diagnose", "overview-checkup-envfix", "overview-checkup-repair", "overview-checkup-repin", "settings-ipaudit", "relay-repin", "relay-unused", "relay-unused-confirm",
            "rule-topology", "rule-topology-picker", "rule-topology-group",
            "board-speed-testing", "board-speed", "board-speed-history", "settings-speed", "settings-ipkeys"};
}

void ScreenshotRunner::start() {
    QDir().mkpath(m_dir);
    // The software scene graph (QT_QPA_PLATFORM=offscreen) draws Shape items, i.e. every HX-UI-Qt Icon, without
    // their Flickable / ListView clip and leaves stale copies behind: stray icons at the window's bottom edge.
    const auto *ri = m_window->rendererInterface();
    if (ri && ri->graphicsApi() == QSGRendererInterface::Software)
        std::fprintf(stderr, "screenshot: software scene graph; icons inside scrolling views are drawn unclipped. "
                             "Use xvfb-run -a with QT_QPA_PLATFORM=xcb for faithful shots.\n");
    if (m_prefix.isEmpty()) writeTrayIcons();  // prefixed runs are extra variants of pages only
    waitForData();
}

void ScreenshotRunner::waitForData() {
    // Enough traffic samples for the chart to have a shape, plus groups and connections.
    const bool ready = m_backend->status()->valid() && m_backend->groups()->rowCount() > 0 &&
                       m_backend->traffic()->ups().size() >= 60;
    if (ready) {
        next();
        return;
    }
    m_waited += kPollMs;
    if (m_waited > kMaxWaitMs) {
        std::fprintf(stderr, "screenshot: no data from %s after %d ms (%s); capturing anyway\n",
                     qPrintable(m_backend->settings()->effectiveBaseUrl()), kMaxWaitMs,
                     qPrintable(m_backend->connectionError()));
        next();
        return;
    }
    QTimer::singleShot(kPollMs, this, &ScreenshotRunner::waitForData);
}

void ScreenshotRunner::next() {
    ++m_shot;
    if (m_shot >= m_shots.size()) {
        m_shot = 0;
        ++m_theme;
    }
    if (m_theme >= m_themes.size()) {
        finish(0);
        return;
    }
    if (m_shot == 0) m_backend->settings()->overrideTheme(m_themes.at(m_theme));
    if (m_siteTester && m_shots.at(m_shot).startsWith(QLatin1String("tests"))) m_siteTester->seedDemo();
    QObject *root = m_window;
    const QString shot = m_shots.at(m_shot);
    const Extra *extra = extraFor(shot);
    if (QQuickItem *conns = findPage(m_window->contentItem(), "ConnectionsPage"))
        QMetaObject::invokeMethod(conns, "closeOverlays");  // the detail drawer must not leak into later shots
    m_switch.start();
    disconnect(m_frame);
    m_frame = connect(m_window, &QQuickWindow::frameSwapped, this, [this, shot] {
        disconnect(m_frame);
        std::fprintf(stderr, "screenshot: %s firstFrame=%lld ms\n", qPrintable(shot), m_switch.elapsed());
    });
    // proxies-folded: 代理 with every group folded (headers: 共 N 个 · 可用 M 个); proxies-big: only its largest
    // group opened (the GridView's bounded tile count, #102). Plain "proxies" opens every group.
    const bool big = shot == QLatin1String("proxies-big") || shot == QLatin1String("proxies-folded");
    const QString base = extra ? QString::fromLatin1(extra->base) : big ? QStringLiteral("proxies-hidden") : shot;
    QMetaObject::invokeMethod(root, "prepareShot", Q_ARG(QVariant, base));
    if (extra) {
        QObject *page = findPage(m_window->contentItem(), extra->page);
        if (!page) page = findObject(m_window, extra->page);
        if (page)
            QMetaObject::invokeMethod(page, extra->method);
        else
            std::fprintf(stderr, "screenshot: no %s for %s\n", extra->page, qPrintable(shot));
    }
    prepareExtra(shot);
    // the speed test shot waits for the mock's run to draw a graph, the terminal shots for switch, 2FA and commands
    const bool slow = m_shots.at(m_shot).contains(QLatin1String("speedtest")) || m_shots.at(m_shot).startsWith(QLatin1String("terminal"));
    QTimer::singleShot(slow ? 5000 : kSettleMs, this, &ScreenshotRunner::grab);
}

void ScreenshotRunner::grab() {
    const QImage img = m_window->grabWindow();
    const QString name = QStringLiteral("%1/%2%3-%4-%5.png")
                             .arg(m_dir, m_prefix, m_themes.at(m_theme))
                             .arg(m_shot + 1, 2, 10, QLatin1Char('0'))
                             .arg(m_shots.at(m_shot));
    if (img.isNull() || !img.save(name)) std::fprintf(stderr, "screenshot: failed to save %s\n", qPrintable(name));
    else std::printf("%s\n", qPrintable(name));
    if (m_shots.at(m_shot).startsWith(QLatin1String("proxies")))
        std::fprintf(stderr, "screenshot: %s NodeTile=%d\n", qPrintable(m_shots.at(m_shot)),
                     countType(m_window->contentItem(), "NodeTile"));
    std::fflush(stdout);
    next();
}

void ScreenshotRunner::prepareExtra(const QString &name) {
    GroupModel *groups = m_backend->groups();
    if (name == QLatin1String("proxies-big") || name == QLatin1String("proxies-folded")) {
        groups->setShowHidden(false);
        groups->expandAll(false);
    }
    if (name == QLatin1String("proxies-big")) {
        int biggest = -1, size = 0;
        for (int i = 0; i < groups->rowCount(); ++i) {
            const int n = groups->index(i).data(GroupModel::NodeCountRole).toInt();
            if (n > size) biggest = i, size = n;
        }
        if (biggest >= 0) groups->setExpanded(groups->index(biggest).data(GroupModel::NameRole).toString(), true);
    }
    // overview-restarting (only when asked for by --screenshot-pages): the soft disconnect of an expected restart
    if (name == QLatin1String("overview-restarting"))
        m_backend->expectRestart(QStringLiteral("后台正在切换到 v%1…").arg(QStringLiteral(HXPXY_VERSION)));
    // the overview's speed chart pins its tooltip for overview-hover and releases it for every other shot
    if (QQuickItem *overview = findPage(m_window->contentItem(), "OverviewPage"))
        QMetaObject::invokeMethod(overview, "demoHover", Q_ARG(QVariant, name == QLatin1String("overview-hover")));
}

void ScreenshotRunner::writeTrayIcons() {
    struct Sample {
        qint64 up, down;
        const char *tag;
    };
    const Sample samples[] = {{1258291, 38797312, "busy"}, {0, 0, "idle"}, {845, 23552, "slow"}};
    for (int size : {22, 24, 32}) {
        for (bool dark : {true, false}) {
            const char *panel = dark ? "dark" : "light";
            for (const auto &s : samples) {
                const QImage img = tray::renderSpeedIcon(s.up, s.down, size, {dark, true});
                img.save(QStringLiteral("%1/%2tray-%3-%4-%5.png").arg(m_dir, m_prefix).arg(size).arg(panel, s.tag));
            }
            tray::renderSpeedIcon(0, 0, size, {dark, false})
                .save(QStringLiteral("%1/%2tray-%3-%4-offline.png").arg(m_dir, m_prefix).arg(size).arg(panel));
        }
    }
}

void ScreenshotRunner::finish(int code) { QCoreApplication::exit(code); }

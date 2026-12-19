#include "app/screenshot_runner.h"

#include <QCoreApplication>
#include <QDir>
#include <QImage>
#include <QQmlComponent>
#include <QQmlEngine>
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
    {"connections-detail", "connections", "ConnectionsPage", "demoDetail"},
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
    return {"overview", "proxies", "proxies-menu", "proxies-speedtest", "proxies-streaming", "proxies-groupmenu",
            "proxies-refused", "proxies-hidden", "profiles", "profiles-editor",
            "profiles-import", "connections", "rules", "rules-expanded", "logs", "settings", "settings-mid", "settings-about",
            "overview-hover", "topology", "tests", "tests-dialog",
            "tests-menu", "proxies-testing", "proxies-groups", "connections-detail"};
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
    QMetaObject::invokeMethod(root, "prepareShot", Q_ARG(QVariant, extra ? QString::fromLatin1(extra->base) : shot));
    if (extra) {
        if (QQuickItem *page = findPage(m_window->contentItem(), extra->page))
            QMetaObject::invokeMethod(page, extra->method);
        else
            std::fprintf(stderr, "screenshot: no %s for %s\n", extra->page, qPrintable(shot));
    }
    prepareExtra(shot);
    // the speed test shot waits for the mock's run to draw a graph
    const bool slow = m_shots.at(m_shot).contains(QLatin1String("speedtest"));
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
    std::fflush(stdout);
    cleanupExtra();
    next();
}

QQuickItem *ScreenshotRunner::findItem(const char *typePrefix, bool visibleOnly) const {
    QList<QQuickItem *> todo{m_window->contentItem()};
    while (!todo.isEmpty()) {
        QQuickItem *it = todo.takeFirst();
        if (QByteArray(it->metaObject()->className()).startsWith(typePrefix) && (!visibleOnly || it->isVisible())) return it;
        todo += it->childItems();
    }
    return nullptr;
}

void ScreenshotRunner::prepareExtra(const QString &name) {
    if (QQuickItem *overview = findItem("OverviewPage", false))
        QMetaObject::invokeMethod(overview, "demoHover", Q_ARG(QVariant, name == QLatin1String("overview-hover")));
    if (name != QLatin1String("topology") || findItem("TopologyPage", true)) return;
    // Main.qml has no 拓扑 entry yet: lay a TopologyPage over the page that is showing, same geometry
    QQuickItem *under = findItem("OverviewPage", true);
    QQmlEngine *engine = qmlEngine(m_window);
    if (!under || !engine) return;
    QQmlComponent comp(engine, QStringLiteral("HxPxy"), QStringLiteral("TopologyPage"));
    auto *page = qobject_cast<QQuickItem *>(comp.create(engine->rootContext()));
    if (!page) {
        std::fprintf(stderr, "screenshot: TopologyPage: %s\n", qPrintable(comp.errorString()));
        return;
    }
    const QPointF at = under->mapToItem(m_window->contentItem(), QPointF(0, 0));
    page->setParentItem(m_window->contentItem());
    page->setPosition(at);
    page->setSize(under->size());
    page->setZ(10);
    under->setOpacity(0);
    m_overlay = page;
    m_covered = under;
}

void ScreenshotRunner::cleanupExtra() {
    if (m_covered) m_covered->setOpacity(1);
    if (m_overlay) m_overlay->deleteLater();
    m_overlay = nullptr;
    m_covered = nullptr;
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

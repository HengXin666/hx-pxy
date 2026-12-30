// Frame pacing log for performance work (#123): render frame gaps, GUI thread stalls and page switches
#include "app/frame_log.h"

#include <QCoreApplication>
#include <QDateTime>
#include <QElapsedTimer>
#include <QFile>
#include <QMutex>
#include <QQmlContext>
#include <QQmlEngine>
#include <QQuickItem>
#include <QQuickWindow>
#include <QTextStream>
#include <QTimer>
#include <QPointer>
#include <functional>
#include <memory>

#include "models/group_model.h"

namespace {

struct FrameLog {
    QMutex mutex;  // frameSwapped runs on the render thread, the rest on the GUI thread
    QFile file;
    QElapsedTimer clock;
    qint64 lastFrame = -1;
    qint64 lastTick = -1;
    int frames = 0;
    qint64 worstFrame = 0;
    qint64 worstTick = 0;

    void line(const QString &text) {
        QMutexLocker lock(&mutex);
        QTextStream(&file) << clock.elapsed() << ' ' << text << '\n';
        file.flush();
    }
};

// What keeps the scene redrawing: every running QML animation under the window, with the file it lives in
void logRunningAnimations(FrameLog *log, QObject *o, int depth = 0) {
    if (depth > 200) return;
    if (o->inherits("QQuickAbstractAnimation") && o->property("running").toBool()) {
        QString where;
        for (QObject *p = o; p && where.isEmpty(); p = p->parent())
            if (QQmlContext *c = qmlContext(p)) where = c->baseUrl().fileName();
        QString chain;
        int n = 0;
        for (QObject *p = o->parent(); p && n < 4; p = p->parent(), ++n) chain += QLatin1Char('/') + QString::fromLatin1(p->metaObject()->className());
        log->line(QStringLiteral("anim %1 %2 %3").arg(QString::fromLatin1(o->metaObject()->className()), where, chain));
    }
    for (QObject *c : o->children()) logRunningAnimations(log, c, depth + 1);
}

// The 代理 page: the Page (a Flickable) whose title is 代理
QQuickItem *findProxiesPage(QQuickItem *item) {
    if (!item) return nullptr;
    if (item->property("title").toString() == QStringLiteral("代理") && item->property("contentY").isValid()) return item;
    for (QQuickItem *c : item->childItems())
        if (QQuickItem *found = findProxiesPage(c)) return found;
    return nullptr;
}

/*
HX_PXY_PERF_TOUR=3: what a user does on 代理 with a big subscription (#193). Waits for the groups, then
search, clear, open the biggest group, scroll it, switch the node of the first select group three times, and quits.
Each step logs "step <name>"; tests/perf/proxies_steps.py turns the gui/frame lines between steps into a table.
*/
void runProxiesScenario(const std::shared_ptr<FrameLog> &log, QQuickWindow *window) {
    QQmlEngine *engine = qmlEngine(window);
    QObject *backend = engine ? qvariant_cast<QObject *>(engine->rootContext()->contextProperty(QStringLiteral("backend"))) : nullptr;
    auto *groups = backend ? qobject_cast<GroupModel *>(qvariant_cast<QObject *>(backend->property("groups"))) : nullptr;
    if (!groups) { log->line(QStringLiteral("summary no-backend")); QCoreApplication::quit(); return; }
    log->line(QStringLiteral("epoch %1").arg(QDateTime::currentMSecsSinceEpoch() - log->clock.elapsed()));
    auto *poll = new QTimer(window);
    poll->setInterval(5);
    auto seen = std::make_shared<int>(0);
    QObject::connect(poll, &QTimer::timeout, window, [log, window, backend, groups, poll, seen] {
        const int n = groups->rowCount();
        if (n == *seen) return;
        *seen = n;
        log->line(QStringLiteral("groups %1").arg(n));
        if (n == 0) return;
        poll->stop();
        struct Step { int at; std::function<void()> run; };
        auto page = std::make_shared<QPointer<QQuickItem>>();
        QString first, big;
        int bigSize = -1;
        for (int i = 0; i < groups->rowCount(); ++i) {
            const QModelIndex idx = groups->index(i, 0);
            const QString name = idx.data(GroupModel::NameRole).toString();
            if (first.isEmpty() && idx.data(GroupModel::SelectableRole).toBool()) first = name;
            const int size = idx.data(GroupModel::NodeCountRole).toInt();
            if (size > bigSize) { bigSize = size; big = name; }
        }
        const QList<Step> steps{
            {2000, [log] { log->line(QStringLiteral("step settle")); }},
            {5000, [log, groups] { log->line(QStringLiteral("step search")); groups->setProperty("filter", QStringLiteral("香港")); }},
            {8000, [log, groups] { log->line(QStringLiteral("step clear")); groups->setProperty("filter", QString()); }},
            {11000, [log, groups, big] { log->line(QStringLiteral("step expand")); groups->setExpanded(big, true); }},
            {14000, [log, window, page] { log->line(QStringLiteral("step scroll")); *page = findProxiesPage(window->contentItem()); }},
            {19000, [log, backend, groups, first] {
                log->line(QStringLiteral("step switch"));
                const QStringList names = groups->memberNames(first);
                for (int k = 0; k < 3 && names.size() > 40; ++k)
                    QTimer::singleShot(k * 1500, backend, [backend, first, names, k] { QMetaObject::invokeMethod(backend, "selectNode", Q_ARG(QString, first), Q_ARG(QString, names.at(30 + k))); });
            }},
            {25000, [log] { log->line(QStringLiteral("summary done")); QCoreApplication::quit(); }},
        };
        for (const Step &st : steps) QTimer::singleShot(st.at, window, st.run);
        // scroll: 600 px every 16 ms for 4 s, like dragging the scroll bar down the open group
        auto *scroll = new QTimer(window);
        scroll->setInterval(16);
        QObject::connect(scroll, &QTimer::timeout, window, [page, scroll] {
            QQuickItem *p = page->data();
            if (!p) return;
            const qreal end = qMax<qreal>(0, p->property("contentHeight").toReal() - p->height());
            p->setProperty("contentY", qMin(end, p->property("contentY").toReal() + 600));
        });
        QTimer::singleShot(14000, scroll, [scroll] { scroll->start(); });
        QTimer::singleShot(18000, scroll, [scroll] { scroll->stop(); });
        log->line(QStringLiteral("scenario first=%1 big=%2 size=%3").arg(first, big).arg(bigSize));
    });
    poll->start();
}

}  // namespace

/**
 * 记录渲染帧间隔, GUI 线程卡顿与切页, 供性能排查 (#123)
 * 渲染: 连续出帧 (上一帧 50 ms 内) 后的间隔超过 20 ms 记 frame; GUI: 4 ms 定时器迟到超过 20 ms 记 gui。
 */
void installFrameLog(QQuickWindow *window) {
    // perf runs (tests/perf/big_groups.sh): offscreen there is no tray, so --hidden still shows the window, and
    // hiding it would be 退出; minimized counts as off screen the same way (Main.qml backend.windowShown)
    if (const int ms = qEnvironmentVariableIntValue("HX_PXY_PERF_HIDE_MS"); ms > 0 && window)
        QTimer::singleShot(ms, window, [window] { window->showMinimized(); });
    const QString path = qEnvironmentVariable("HX_PXY_FRAME_LOG");
    if (path.isEmpty() || !window) return;
    auto log = std::make_shared<FrameLog>();
    log->file.setFileName(path);
    if (!log->file.open(QIODevice::WriteOnly | QIODevice::Truncate)) return;
    log->clock.start();
    log->line(QStringLiteral("start"));

    // frameSwapped is emitted on the render thread with the threaded loop; handled there, so a blocked GUI thread
    // does not hide render gaps
    QObject::connect(window, &QQuickWindow::frameSwapped, window, [log] {
        const qint64 now = log->clock.elapsed();
        ++log->frames;
        if (log->lastFrame >= 0) {
            const qint64 dt = now - log->lastFrame;
            if (dt > 20 && dt < 1000) {
                log->line(QStringLiteral("frame %1").arg(dt));
                log->worstFrame = qMax(log->worstFrame, dt);
            }
        }
        log->lastFrame = now;
    }, Qt::DirectConnection);

    auto *tick = new QTimer(window);
    tick->setTimerType(Qt::PreciseTimer);
    tick->setInterval(4);
    QObject::connect(tick, &QTimer::timeout, window, [log] {
        const qint64 now = log->clock.elapsed();
        if (log->lastTick >= 0 && now - log->lastTick > 24) {
            log->line(QStringLiteral("gui %1").arg(now - log->lastTick - 4));
            log->worstTick = qMax(log->worstTick, now - log->lastTick - 4);
        }
        log->lastTick = now;
    });
    tick->start();
    const int idx = window->metaObject()->indexOfProperty("page");
    if (idx >= 0) {
        auto *relay = new QTimer(window);  // poll: page is a QML property, its notify has no C++ signature
        relay->setInterval(5);
        auto lastPage = std::make_shared<int>(window->property("page").toInt());
        QObject::connect(relay, &QTimer::timeout, window, [log, window, lastPage] {
            const int p = window->property("page").toInt();
            if (p == *lastPage) return;
            *lastPage = p;
            log->line(QStringLiteral("page %1").arg(p));
        });
        relay->start();
    }

    const int tourMode = qEnvironmentVariableIntValue("HX_PXY_PERF_TOUR");  // 1: tour; 2: only the idle check; 3: 代理 page
    if (tourMode == 3) { runProxiesScenario(log, window); return; }
    if (tourMode != 1 && tourMode != 2) return;
    // every page except the terminal (13), twice, one per 1.2 s, then a summary and quit
    // HX_PXY_PERF_PAGES=1,4,9 narrows the tour to those pages
    QList<int> pages{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 14, 0};
    if (const QString only = qEnvironmentVariable("HX_PXY_PERF_PAGES"); !only.isEmpty()) {
        pages.clear();
        for (const QString &p : only.split(QLatin1Char(','))) pages << p.toInt();
    }
    auto step = std::make_shared<int>(tourMode == 2 ? 2 * int(pages.size()) : 0);
    auto *tour = new QTimer(window);
    tour->setInterval(1200);
    QObject::connect(tour, &QTimer::timeout, window, [log, window, step, tour, pages] {
        const int n = int(pages.size());
        if (*step >= 2 * n) {
            // then 5 s untouched on 设置 (nothing on it animates): any frame now is a needless redraw
            tour->stop();
            window->setProperty("page", 6);
            QTimer::singleShot(1000, window, [log, window] {
                const int before = log->frames;
                logRunningAnimations(log.get(), window->contentItem());
                QTimer::singleShot(5000, window, [log, before] {
                    log->line(QStringLiteral("summary frames=%1 worstFrame=%2 worstGui=%3 idleFps=%4")
                                  .arg(log->frames).arg(log->worstFrame).arg(log->worstTick)
                                  .arg((log->frames - before) / 5));
                    QCoreApplication::quit();
                });
            });
            return;
        }
        if (*step == n) log->line(QStringLiteral("revisits"));
        window->setProperty("page", pages[*step % n]);
        ++*step;
    });
    // started with --hidden (tray start): shown when the tour starts, after HX_PXY_PERF_DELAY ms (3000)
    const int delay = qEnvironmentVariableIntValue("HX_PXY_PERF_DELAY");
    QTimer::singleShot(delay > 0 ? delay : 3000, tour, [tour, window] {
        if (!window->isVisible()) window->show();
        tour->start();
    });
}

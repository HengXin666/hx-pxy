// Frame pacing log for performance work (#123): render frame gaps, GUI thread stalls and page switches
#include "app/frame_log.h"

#include <QCoreApplication>
#include <QElapsedTimer>
#include <QFile>
#include <QGuiApplication>
#include <QMutex>
#include <QQmlContext>
#include <QQmlEngine>
#include <QQuickItem>
#include <QQuickWindow>
#include <QTextStream>
#include <QTimer>
#include <memory>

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

}  // namespace

/**
 * 记录渲染帧间隔, GUI 线程卡顿与切页, 供性能排查 (#123)
 * 渲染: 连续出帧 (上一帧 50 ms 内) 后的间隔超过 20 ms 记 frame; GUI: 4 ms 定时器迟到超过 20 ms 记 gui。
 */
void installFrameLog(QQuickWindow *window) {
    // perf runs (tests/perf/big_groups.sh): offscreen there is no tray, so --hidden still shows the window; this
    // hides it the way closing it to the tray does
    if (const int ms = qEnvironmentVariableIntValue("HX_PXY_PERF_HIDE_MS"); ms > 0 && window)
        QTimer::singleShot(ms, window, [window] {
            QGuiApplication::setQuitOnLastWindowClosed(false);  // the tray keeps it running in real use
            window->hide();
        });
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

    const int tourMode = qEnvironmentVariableIntValue("HX_PXY_PERF_TOUR");  // 1: tour; 2: only the idle check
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

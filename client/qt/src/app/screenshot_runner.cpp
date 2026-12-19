#include "app/screenshot_runner.h"

#include <QCoreApplication>
#include <QDir>
#include <QImage>
#include <QQuickWindow>
#include <cstdio>

#include "core/app_settings.h"
#include "core/backend.h"
#include "core/client_status.h"
#include "models/connection_model.h"
#include "models/group_model.h"
#include "models/traffic_history.h"
#include "tray/tray_icon_renderer.h"

namespace {
constexpr int kPollMs = 250;
constexpr int kMaxWaitMs = 70000;
constexpr int kSettleMs = 1400;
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
            "profiles-import", "connections", "rules", "rules-expanded", "logs", "settings", "settings-mid", "settings-about"};
}

void ScreenshotRunner::start() {
    QDir().mkpath(m_dir);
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
    QObject *root = m_window;
    QMetaObject::invokeMethod(root, "prepareShot", Q_ARG(QVariant, m_shots.at(m_shot)));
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
    next();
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

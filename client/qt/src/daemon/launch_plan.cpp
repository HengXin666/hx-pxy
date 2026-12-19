#include "daemon/launch_plan.h"

#include <QDir>

namespace hxpxy::daemon {

QString dataDirFor(const QString &xdgDataHome, const QString &home) {
    const QString base = xdgDataHome.isEmpty() ? QDir(home).filePath(QStringLiteral(".local/share")) : xdgDataHome;
    return QDir::cleanPath(QDir(base).filePath(QStringLiteral("hx-pxy-client")));
}

Plan decide(const Inputs &in, const Probes &probes) {
    Plan p;
    p.dataDir = dataDirFor(in.xdgDataHome, in.home);
    p.binDir = QDir(p.dataDir).filePath(QStringLiteral("bin"));
    if (!in.urlEnv.isEmpty()) {
        p.action = Action::UseOverride;
        p.reason = QStringLiteral("HX_PXY_URL 指定了 %1, 不启动内置守护进程").arg(in.urlEnv);
        return p;
    }
    if (!in.settingsUrl.isEmpty()) {
        p.action = Action::UseOverride;
        p.reason = QStringLiteral("设置页指定了 %1, 不启动内置守护进程").arg(in.settingsUrl);
        return p;
    }
    if (probes.atDefault == Backend::Client) {
        p.action = Action::UseExisting;
        p.reason = QStringLiteral("使用已在 %1 运行的 hx-pxyd (client)").arg(QLatin1String(kDefaultUrl));
        return p;
    }
    const QString bundledUrl = QStringLiteral("http://") + QLatin1String(kBundledListen);
    const QString token = QDir(p.dataDir).filePath(QStringLiteral("client-token"));
    if (probes.atBundled == Backend::Client) {
        p.action = Action::UseBundled;
        p.baseUrl = bundledUrl;
        p.tokenFile = token;
        p.reason = QStringLiteral("内置守护进程已在 %1 运行").arg(bundledUrl);
        return p;
    }
    if (!in.bundleHasDaemon) {
        p.action = Action::Unavailable;
        p.reason = probes.atDefault == Backend::Server
                       ? QStringLiteral("%1 上是服务端形态的 hx-pxyd, 且没有内置守护进程").arg(QLatin1String(kDefaultUrl))
                       : QStringLiteral("没有可用的 hx-pxyd, 也没有内置守护进程 (源码构建)");
        return p;
    }
    p.action = Action::LaunchBundled;
    p.baseUrl = bundledUrl;
    p.tokenFile = token;
    p.reason = probes.atDefault == Backend::Server
                   ? QStringLiteral("%1 是服务端形态, 启动内置守护进程于 %2").arg(QLatin1String(kDefaultUrl), bundledUrl)
                   : QStringLiteral("启动内置守护进程于 %1").arg(bundledUrl);
    return p;
}

QList<QPair<QString, QString>> daemonEnvironment(const Plan &plan) {
    const QDir data(plan.dataDir);
    return {
        {QStringLiteral("HX_PXY_CONFIG"), data.filePath(QStringLiteral("config.yaml"))},
        {QStringLiteral("HX_PXY_DATA_DIR"), plan.dataDir},
        {QStringLiteral("HX_PXY_LISTEN"), QLatin1String(kBundledListen)},
        {QStringLiteral("HX_PXY_MIHOMO"), QDir(plan.binDir).filePath(QStringLiteral("mihomo"))},
        {QStringLiteral("HX_PXY_PROFILE"), QStringLiteral("client")},
        // the in-browser terminal is a server-profile feature; nothing on the desktop needs it
        {QStringLiteral("HX_PXY_TERMINAL"), QStringLiteral("0")},
    };
}

namespace {

// systemd (Environment=, ExecStart=): a value with spaces, quotes or backslashes needs "..." with \" and \\ escaped; % is a specifier
QString quoted(const QString &s) {
    QString v = s;
    v.replace(QLatin1Char('\\'), QStringLiteral("\\\\")).replace(QLatin1Char('"'), QStringLiteral("\\\""));
    v.replace(QLatin1Char('%'), QStringLiteral("%%"));
    return QLatin1Char('"') + v + QLatin1Char('"');
}

} // namespace

QString unitText(const Plan &plan) {
    QString env;
    for (const auto &[k, v] : daemonEnvironment(plan))
        env += QStringLiteral("Environment=%1\n").arg(quoted(k + QLatin1Char('=') + v));
    return QStringLiteral("# Written by HX-Pxy (hx-pxy-client); rewritten on every start, edits are lost.\n"
                          "[Unit]\n"
                          "Description=hx-pxy client daemon (bundled with the HX-Pxy AppImage)\n"
                          "After=network-online.target\n"
                          "\n"
                          "[Service]\n"
                          "Type=simple\n"
                          "WorkingDirectory=%1\n"
                          "%2"
                          "ExecStart=%3\n"
                          "Restart=on-failure\n"
                          "RestartSec=3\n"
                          "TimeoutStopSec=15\n")
        .arg(QString(plan.dataDir).replace(QLatin1Char('%'), QStringLiteral("%%")), env, quoted(QDir(plan.binDir).filePath(QStringLiteral("hx-pxyd"))));
}

} // namespace hxpxy::daemon

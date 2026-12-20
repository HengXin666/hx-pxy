#include "daemon/launch_plan.h"

#include <QDir>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>

namespace hxpxy::daemon {

/**
 * 桌面客户端发成一个 AppImage, 自带 hx-pxyd 与 Mihomo, 从 GitHub Release 自更新
 * .agents/notes/implemented/feature/2026-12-19-client-appimage.md
 */
QString dataDirFor(const QString &xdgDataHome, const QString &home) {
    const QString base = xdgDataHome.isEmpty() ? QDir(home).filePath(QStringLiteral(".local/share")) : xdgDataHome;
    return QDir::cleanPath(QDir(base).filePath(QStringLiteral("hx-pxy-client")));
}

std::optional<Probe> probeFromSystemInfo(const QByteArray &body, const std::function<bool(const QString &)> &readable) {
    const QJsonObject info = QJsonDocument::fromJson(body).object();
    const QJsonValue features = info.value(QStringLiteral("features"));
    if (!features.isArray()) return std::nullopt;
    if (!features.toArray().contains(QStringLiteral("client"))) return Probe(Backend::Server);
    const QString token = info.value(QStringLiteral("client_token_file")).toString();
    return Probe(Backend::Client, !token.isEmpty() && readable(token) ? token : QString(), !token.isEmpty());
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
    // A daemon that advertises its token file but whose file this user cannot read (another user's service)
    // is not usable without HX_PXY_CLIENT_TOKEN_FILE; fall through to the bundled one.
    const bool defaultUsable = probes.atDefault == Backend::Client &&
                               (!probes.defaultTokenAdvertised || !probes.defaultTokenFile.isEmpty() ||
                                !in.tokenFileEnv.isEmpty());
    if (defaultUsable) {
        p.action = Action::UseExisting;
        if (!probes.defaultTokenFile.isEmpty()) {
            p.baseUrl = QLatin1String(kDefaultUrl);
            // HX_PXY_CLIENT_TOKEN_FILE still wins inside AppSettings
            p.tokenFile = probes.defaultTokenFile;
        }
        p.reason = QStringLiteral("使用已在 %1 运行的 hx-pxyd (含客户端层)").arg(QLatin1String(kDefaultUrl));
        return p;
    }
    const bool unreadable = probes.atDefault == Backend::Client;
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
    p.reason = unreadable ? QStringLiteral("%1 的本机令牌不可读 (可设 HX_PXY_CLIENT_TOKEN_FILE), 启动内置守护进程于 %2")
                                .arg(QLatin1String(kDefaultUrl), bundledUrl)
               : probes.atDefault == Backend::Server
                   ? QStringLiteral("%1 没有客户端层, 启动内置守护进程于 %2").arg(QLatin1String(kDefaultUrl), bundledUrl)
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

/**
 * 无损更新: 单元重启只换 hx-pxyd, Mihomo 留给新的 hx-pxyd 接管; 退出时的停止标记见 stopMarkerPath
 * .agents/notes/implemented/feature/2026-12-20-lossless-update-adopt-dataplane.md
 */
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
                          "TimeoutStopSec=15\n"
                          "KillMode=process\n")
        .arg(QString(plan.dataDir).replace(QLatin1Char('%'), QStringLiteral("%%")), env, quoted(QDir(plan.binDir).filePath(QStringLiteral("hx-pxyd"))));
}

QString stopMarkerPath(const Plan &plan) { return QDir(plan.dataDir).filePath(QLatin1String(kStopMarkerName)); }

} // namespace hxpxy::daemon

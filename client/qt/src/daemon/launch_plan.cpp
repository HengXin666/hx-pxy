#include "daemon/launch_plan.h"

#include <QDir>
#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QRegularExpression>

#include "app/instance_protocol.h"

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
    Probe p(Backend::Client, !token.isEmpty() && readable(token) ? token : QString(), !token.isEmpty());
    p.version = info.value(QStringLiteral("version")).toString();
    const QJsonObject schema = info.value(QStringLiteral("schema")).toObject();
    p.schemaNewer = info.value(QStringLiteral("schema_newer")).toBool() ||
                    (schema.value(QStringLiteral("supported")).toInt() > 0 &&
                     schema.value(QStringLiteral("version")).toInt() > schema.value(QStringLiteral("supported")).toInt());
    return p;
}

QString normalizedVersion(const QString &version) {
    QString v = version.trimmed();
    if (v.startsWith(QLatin1String("client-"))) v.remove(0, 7);
    if (v.startsWith(QLatin1Char('v'))) v.remove(0, 1);
    return v;
}

bool isReleaseVersion(const QString &version) {
    static const QRegularExpression release(QStringLiteral("^\\d+(\\.\\d+)*$"));
    return release.match(normalizedVersion(version)).hasMatch();
}

/**
 * 版本协商: 运行中的守护进程更新或库更新时不替换, 不降级 (#111)
 * .agents/notes/implemented/feature/2026-12-23-client-handover.md
 */
Replace replaceRule(const QString &bundledVersion, const QString &runningVersion, bool schemaNewer) {
    if (schemaNewer) return Replace::KeepSchemaNewer;
    if (!isReleaseVersion(bundledVersion) || !isReleaseVersion(runningVersion)) return Replace::Allowed;
    return instance::compareVersions(normalizedVersion(runningVersion), normalizedVersion(bundledVersion)) > 0
               ? Replace::KeepNewer
               : Replace::Allowed;
}

namespace {

QString trimmedUrl(QString u) {
    u = u.trimmed();
    while (u.endsWith(QLatin1Char('/'))) u.chop(1);
    return u;
}

} // namespace

/**
 * 客户端托管 hx-pxyd: 自己的单元占 19090, 被别的程序占用时才退到 19390 (issue #87)
 * docs/CLIENT.md「客户端托管守护进程」
 */
Plan decide(const Inputs &in, const Probes &probes) {
    Plan p;
    p.dataDir = dataDirFor(in.xdgDataHome, in.home);
    p.binDir = QDir(p.dataDir).filePath(QStringLiteral("bin"));
    if (!in.urlEnv.isEmpty()) {
        p.action = Action::UseOverride;
        p.reason = QStringLiteral("HX_PXY_URL 指定了 %1, 不启动内置守护进程").arg(in.urlEnv);
        return p;
    }
    // The 设置 field holding the default address itself is no override: that is where our own daemon listens.
    if (!in.settingsUrl.isEmpty() && trimmedUrl(in.settingsUrl) != QLatin1String(kDefaultUrl)) {
        p.action = Action::UseOverride;
        p.reason = QStringLiteral("设置页指定了 %1, 不启动内置守护进程").arg(in.settingsUrl);
        return p;
    }
    const QString defaultUrl = QLatin1String(kDefaultUrl);
    const QString fallbackUrl = QStringLiteral("http://") + QLatin1String(kBundledListen);
    const QString token = QDir(p.dataDir).filePath(QStringLiteral("client-token"));
    const auto ours = [&](Action action, bool fallback, const QString &reason) {
        p.action = action;
        p.listen = QLatin1String(fallback ? kBundledListen : kDefaultListen);
        p.baseUrl = fallback ? fallbackUrl : defaultUrl;
        p.tokenFile = token;
        p.reason = reason;
        if (action != Action::UseBundled) return p;
        p.daemonVersion = fallback ? probes.bundledVersion : probes.defaultVersion;
        switch (replaceRule(in.clientVersion, p.daemonVersion, fallback ? probes.bundledSchemaNewer : probes.defaultSchemaNewer)) {
        case Replace::Allowed: break;
        case Replace::KeepNewer:
            p.keepDaemon = true;
            p.reason += QStringLiteral("; 它是更新的 %1, 不用客户端自带的 %2 替换").arg(p.daemonVersion, in.clientVersion);
            break;
        case Replace::KeepSchemaNewer:
            p.keepDaemon = true;
            p.reason += QStringLiteral("; 它的数据库来自更新的版本, 不替换");
            break;
        }
        return p;
    };
    // Our own unit answers on 19090: it advertises the token in our data dir.
    if (probes.atDefault == Backend::Client && probes.defaultTokenFile == token)
        return ours(Action::UseBundled, false, QStringLiteral("客户端托管的守护进程已在 %1 运行").arg(defaultUrl));
    // A daemon that advertises its token file but whose file this user cannot read (another user's service)
    // is not usable without HX_PXY_CLIENT_TOKEN_FILE; fall through to the bundled one.
    const bool defaultUsable = probes.atDefault == Backend::Client &&
                               (!probes.defaultTokenAdvertised || !probes.defaultTokenFile.isEmpty() ||
                                !in.tokenFileEnv.isEmpty());
    if (defaultUsable) {
        p.action = Action::UseExisting;
        if (!probes.defaultTokenFile.isEmpty()) {
            p.baseUrl = defaultUrl;
            // HX_PXY_CLIENT_TOKEN_FILE still wins inside AppSettings
            p.tokenFile = probes.defaultTokenFile;
        }
        p.reason = QStringLiteral("使用已在 %1 运行的外部 hx-pxyd (含客户端层, 不受客户端管理)").arg(defaultUrl);
        return p;
    }
    // 19090 is ours to take unless something else holds it.
    const bool defaultFree = probes.atDefault == Backend::None && probes.defaultPortFree;
    if (!in.bundleHasDaemon) {
        if (probes.atBundled == Backend::Client)
            return ours(Action::UseBundled, true, QStringLiteral("内置守护进程已在 %1 运行").arg(fallbackUrl));
        p.action = Action::Unavailable;
        p.reason = probes.atDefault == Backend::Server
                       ? QStringLiteral("%1 上是服务端形态的 hx-pxyd, 且没有内置守护进程").arg(defaultUrl)
                       : QStringLiteral("没有可用的 hx-pxyd, 也没有内置守护进程 (源码构建)");
        return p;
    }
    if (defaultFree)
        // An earlier session's daemon on the fallback port moves here: a new unit and a lossless restart.
        return ours(Action::LaunchBundled, false,
                    probes.atBundled == Backend::Client
                        ? QStringLiteral("%1 已空出, 把客户端托管的守护进程从 %2 移到 %1").arg(defaultUrl, fallbackUrl)
                        : QStringLiteral("启动客户端托管的守护进程于 %1").arg(defaultUrl));
    if (probes.atBundled == Backend::Client)
        return ours(Action::UseBundled, true,
                    QStringLiteral("%1 被其他程序占用, 客户端托管的守护进程在 %2 运行").arg(defaultUrl, fallbackUrl));
    const QString why = probes.atDefault == Backend::Client
                            ? QStringLiteral("%1 的本机令牌不可读 (可设 HX_PXY_CLIENT_TOKEN_FILE)").arg(defaultUrl)
                        : probes.atDefault == Backend::Server ? QStringLiteral("%1 上的 hx-pxyd 没有客户端层").arg(defaultUrl)
                                                              : QStringLiteral("%1 被其他程序占用").arg(defaultUrl);
    return ours(Action::LaunchBundled, true, QStringLiteral("%1, 启动内置守护进程于 %2").arg(why, fallbackUrl));
}

QString ownership(const Plan &plan) {
    if (plan.managed()) return QStringLiteral("managed");
    if (plan.action == Action::UseOverride || plan.action == Action::UseExisting) return QStringLiteral("external");
    return QStringLiteral("none");
}

QString ownershipText(const Plan &plan) {
    if (plan.managed()) return QStringLiteral("由客户端托管");
    if (plan.action == Action::UseOverride || plan.action == Action::UseExisting)
        return QStringLiteral("外部实例 (不受客户端管理)");
    return QStringLiteral("没有可用的守护进程");
}

QList<QPair<QString, QString>> daemonEnvironment(const Plan &plan) {
    const QDir data(plan.dataDir);
    return {
        {QStringLiteral("HX_PXY_CONFIG"), data.filePath(QStringLiteral("config.yaml"))},
        {QStringLiteral("HX_PXY_DATA_DIR"), plan.dataDir},
        {QStringLiteral("HX_PXY_LISTEN"), plan.listen.isEmpty() ? QLatin1String(kDefaultListen) : plan.listen},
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

// ExecStart= / ExecStop= arguments also expand $VAR and ${VAR}: a literal $ is $$
QString quotedArg(const QString &s) { return quoted(s).replace(QLatin1Char('$'), QStringLiteral("$$")); }

// Run by ExecStop= before KillMode=process signals hx-pxyd. It writes the stop marker only while the user
// manager itself is stopping (logout, shutdown), so that exit also stops Mihomo; on a plain restart or stop the
// manager is "running" and Mihomo is left for the next hx-pxyd. The marker path is $1, never part of the script.
// $$ is systemd's literal $ (the shell sees $(...) and $1); unitText wraps it in '...' (no ' or backslash inside).
constexpr char kStopOnShutdownScript[] =
    "case \"$$(systemctl --user is-system-running 2>/dev/null)\" in stopping) : > \"$$1\";; esac";

} // namespace

/**
 * 无损更新: 单元重启只换 hx-pxyd, Mihomo 留给新的 hx-pxyd 接管; 退出时的停止标记见 stopMarkerPath,
 * 注销 / 关机时由 ExecStop 写 (issue #87); Type=notify: hx-pxyd 在 API 可用后发 READY=1
 * .agents/notes/implemented/feature/2026-12-20-lossless-update-adopt-dataplane.md
 * .agents/notes/implemented/feature/2026-12-23-invisible-daemon-restart.md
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
                          // hx-pxyd sends READY=1 once its API serves (#108): restart returns when it is usable
                          "Type=notify\n"
                          "WorkingDirectory=%1\n"
                          "%2"
                          "ExecStart=%3\n"
                          // logout / shutdown: stop Mihomo too, restoring the network (issue #87)
                          "ExecStop=-/bin/sh -c %4 sh %5\n"
                          "Restart=on-failure\n"
                          "RestartSec=3\n"
                          "TimeoutStopSec=15\n"
                          "KillMode=process\n")
        .arg(QString(plan.dataDir).replace(QLatin1Char('%'), QStringLiteral("%%")), env,
             quotedArg(QDir(plan.binDir).filePath(QStringLiteral("hx-pxyd"))),
             QLatin1Char('\'') + QLatin1String(kStopOnShutdownScript) + QLatin1Char('\''), quotedArg(stopMarkerPath(plan)));
}

QString stopMarkerPath(const Plan &plan) { return QDir(plan.dataDir).filePath(QLatin1String(kStopMarkerName)); }

} // namespace hxpxy::daemon

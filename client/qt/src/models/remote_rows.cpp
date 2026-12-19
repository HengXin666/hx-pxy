#include "models/remote_rows.h"

#include <QJsonArray>
#include <QRegularExpression>
#include <QUrl>

#include "core/format.h"

namespace remoterows {

namespace {

QString text(const QVariantMap &form, const char *key) { return form.value(QLatin1String(key)).toString().trimmed(); }

bool sshWord(const QString &s) {
    if (s.isEmpty() || s.startsWith('-')) return false;
    for (const QChar c : s) {
        if (c.isSpace() || c.category() == QChar::Other_Control) return false;
    }
    return true;
}

QString address(const QJsonObject &r) {
    if (r.value("transport").toString() != QLatin1String("ssh")) return r.value("url").toString();
    const QJsonObject ssh = r.value("ssh").toObject();
    QString host = ssh.value("host").toString();
    const QString user = ssh.value("user").toString();
    if (!user.isEmpty()) host = user + '@' + host;
    const int port = ssh.value("port").toInt();
    if (port > 0 && port != 22) host += ':' + QString::number(port);
    return host + QStringLiteral(" → 127.0.0.1:") + QString::number(ssh.value("remote_port").toInt(19090));
}

}  // namespace

/**
 * 服务器页: 远程登记与目标切换, API Key 只经过请求体, 行里只有掩码
 * .agents/notes/implemented/feature/2026-12-20-remote-servers.md
 */
QVariantMap row(const QJsonObject &remote, const QString &currentId) {
    const QJsonObject test = remote.value("last_test").toObject();
    const bool ssh = remote.value("transport").toString() == QLatin1String("ssh");
    QStringList features;
    for (const auto &f : test.value("features").toArray()) features << f.toString();
    QString dataplane = QStringLiteral("—");
    if (test.value("dataplane").isObject()) {
        const QJsonObject dp = test.value("dataplane").toObject();
        dataplane = dp.value("running").toBool() ? QStringLiteral("运行中") : QStringLiteral("未运行");
        // "Mihomo Meta v1.19.29 linux arm64 with go…" -> v1.19.29
        for (const QString &word : dp.value("version").toString().split(QRegularExpression(QStringLiteral("\\s+")))) {
            if (word.size() > 1 && word.startsWith('v') && word.at(1).isDigit()) {
                dataplane += QStringLiteral(" · ") + word;
                break;
            }
        }
    }
    QString today = QStringLiteral("—");
    if (test.value("today").isObject()) {
        const QJsonObject t = test.value("today").toObject();
        today = QStringLiteral("↑ %1  ↓ %2")
                    .arg(fmt::bytes(qint64(t.value("upload_bytes").toDouble())), fmt::bytes(qint64(t.value("download_bytes").toDouble())));
    }
    const QString id = remote.value("id").toString();
    return {
        {"id", id},
        {"name", remote.value("name").toString()},
        {"transport", remote.value("transport").toString()},
        {"transportText", ssh ? QStringLiteral("SSH 隧道") : QStringLiteral("HTTPS")},
        {"address", address(remote)},
        {"keyMasked", remote.value("api_key_masked").toString()},
        {"status", status(test)},
        {"statusText", statusText(test)},
        {"version", test.value("version").toString()},
        {"dataplaneText", dataplane},
        {"todayText", today},
        {"current", !id.isEmpty() && id == currentId},
        {"features", features},
        {"publicBase", publicBase(remote)},
    };
}

QString status(const QJsonObject &test) {
    if (test.isEmpty()) return QStringLiteral("unknown");
    return test.value("ok").toBool() ? QStringLiteral("ok") : QStringLiteral("error");
}

QString statusText(const QJsonObject &test) {
    if (test.isEmpty()) return QStringLiteral("未测试");
    if (test.value("ok").toBool()) return QStringLiteral("在线 · %1 ms").arg(test.value("latency_ms").toInt());
    return codeText(test.value("code").toString(), test.value("message").toString());
}

QString codeText(const QString &code, const QString &message) {
    const QString detail = message.isEmpty() ? QString() : QStringLiteral(" (") + message + ')';
    if (code == QLatin1String("unreachable")) return QStringLiteral("连不上") + detail;
    if (code == QLatin1String("unauthorized")) return QStringLiteral("API Key 被拒绝, 在远程新建一个再填入");
    if (code == QLatin1String("version_skew")) return QStringLiteral("远程版本过旧, 先在远程升级 hx-pxyd");
    if (code == QLatin1String("tls_error")) return QStringLiteral("证书不受信任或 TLS 握手失败") + detail;
    return code.isEmpty() ? message : code + detail;
}

QString publicBase(const QJsonObject &remote) {
    return remote.value("transport").toString() == QLatin1String("ssh") ? QString() : remote.value("url").toString();
}

QString formError(const QVariantMap &form) {
    if (text(form, "name").isEmpty()) return QStringLiteral("名称必填");
    const QString key = text(form, "apiKey");
    for (const QChar c : key) {
        if (c.isSpace()) return QStringLiteral("API Key 不能含空白");
    }
    if (text(form, "transport") == QLatin1String("ssh")) {
        if (!sshWord(text(form, "host"))) return QStringLiteral("主机必填, 不能以 - 开头或含空白");
        const QString user = text(form, "user");
        if (!user.isEmpty() && !sshWord(user)) return QStringLiteral("用户名不能以 - 开头或含空白");
        const QString identity = text(form, "identityFile");
        if (!identity.isEmpty() && !(identity.startsWith('/') || identity.startsWith(QLatin1String("~/"))))
            return QStringLiteral("私钥路径写绝对路径或 ~/ 开头");
        for (const char *port : {"port", "remotePort"}) {
            const QString p = text(form, port);
            bool ok = true;
            const int n = p.toInt(&ok);
            if (!p.isEmpty() && (!ok || n < 1 || n > 65535)) return QStringLiteral("端口在 1 到 65535 之间");
        }
        return {};
    }
    const QUrl url(text(form, "url"));
    if (!url.isValid() || url.host().isEmpty()) return QStringLiteral("地址写完整的 https://…");
    const QString host = url.host();
    const bool loopback = host == QLatin1String("127.0.0.1") || host == QLatin1String("localhost") || host == QLatin1String("::1");
    if (url.scheme() != QLatin1String("https") && !(url.scheme() == QLatin1String("http") && loopback))
        return QStringLiteral("只支持 https; 明文 http 只能连本机, 远程请用 SSH 隧道");
    return {};
}

QJsonObject createBody(const QVariantMap &form) {
    QJsonObject body{{"name", text(form, "name")}};
    const QString key = text(form, "apiKey");
    if (!key.isEmpty()) body.insert("api_key", key);
    if (text(form, "transport") != QLatin1String("ssh")) {
        body.insert("transport", "https");
        body.insert("url", text(form, "url"));
        return body;
    }
    QJsonObject ssh{{"host", text(form, "host")}};
    if (const QString user = text(form, "user"); !user.isEmpty()) ssh.insert("user", user);
    if (const QString identity = text(form, "identityFile"); !identity.isEmpty()) ssh.insert("identity_file", identity);
    if (const int port = text(form, "port").toInt(); port > 0) ssh.insert("port", port);
    if (const int remotePort = text(form, "remotePort").toInt(); remotePort > 0) ssh.insert("remote_port", remotePort);
    body.insert("transport", "ssh");
    body.insert("ssh", ssh);
    return body;
}

}  // namespace remoterows

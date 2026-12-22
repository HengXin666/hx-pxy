#include "models/forward_rows.h"

#include <QDateTime>

#include "core/error_text.h"

namespace forwardrows {

namespace {

QString text(const QVariantMap &form, const char *key) { return form.value(QLatin1String(key)).toString().trimmed(); }

// an ssh argument the daemon also accepts: no leading '-', no whitespace or control characters
bool sshWord(const QString &s) {
    if (s.isEmpty() || s.startsWith('-')) return false;
    for (const QChar c : s) {
        if (c.isSpace() || c.category() == QChar::Other_Control) return false;
    }
    return true;
}

bool portOk(const QString &p, bool optional) {
    if (p.isEmpty()) return optional;
    bool ok = false;
    const int n = p.toInt(&ok);
    return ok && n >= 1 && n <= 65535;
}

QString detail(const QString &state, const QJsonObject &status) {
    const int restarts = status.value("restarts").toInt();
    const QString again = restarts > 0 ? QStringLiteral(" · 已重启 %1 次").arg(restarts) : QString();
    if (state == QLatin1String("running"))
        return (status.value("healthy").toBool() ? QStringLiteral("本机端口可连接") : QStringLiteral("本机端口暂时连不上")) + again;
    if (state == QLatin1String("starting")) return QStringLiteral("ssh 已启动, 等本机端口应答") + again;
    if (state == QLatin1String("stopped")) return QStringLiteral("已关闭, 打开开关后由 hx-pxyd 启动 ssh");
    if (state == QLatin1String("failed")) {
        const QDateTime next = QDateTime::fromString(status.value("nextRetryAt").toString(), Qt::ISODateWithMs);
        QString line = status.value("lastError").toString().trimmed();
        if (line.isEmpty()) line = QStringLiteral("ssh 已退出");
        if (next.isValid()) line += QStringLiteral(" · %1 重试").arg(next.toLocalTime().toString(QStringLiteral("HH:mm:ss")));
        return line;
    }
    return QStringLiteral("状态未知");
}

}  // namespace

/**
 * 端口映射页: 行, 表单与接管横幅都是纯函数, 守护进程是唯一事实来源
 * .agents/notes/implemented/feature/2026-12-22-client-port-forwards-page.md
 */
QVariantMap row(const QJsonObject &view) {
    const QJsonObject status = view.value("status").toObject();
    const bool enabled = view.value("enabled").toBool();
    QString state = status.value("state").toString();
    if (state.isEmpty()) state = enabled ? QStringLiteral("starting") : QStringLiteral("stopped");
    const QString localHost = view.value("localHost").toString();
    const int localPort = view.value("localPort").toInt();
    QString local = view.value("localAddress").toString();
    if (local.isEmpty()) local = hostPort(localHost.isEmpty() ? QStringLiteral("127.0.0.1") : localHost, localPort);
    const QString remoteHost = view.value("remoteHost").toString();
    return {
        {"id", view.value("id").toString()},
        {"name", view.value("name").toString()},
        {"target", view.value("target").toString()},
        {"identity", view.value("identity").toString()},
        {"localHost", localHost},
        {"localPort", localPort},
        {"remoteHost", remoteHost},
        {"remotePort", view.value("remotePort").toInt()},
        {"enabled", enabled},
        {"note", view.value("note").toString()},
        {"adoptedUnit", view.value("adoptedUnit").toString()},
        {"localAddress", local},
        {"remoteAddress", hostPort(remoteHost.isEmpty() ? QStringLiteral("127.0.0.1") : remoteHost, view.value("remotePort").toInt())},
        {"status", state},
        {"stateText", stateText(state)},
        {"healthy", status.value("healthy").toBool()},
        {"lastError", status.value("lastError").toString()},
        {"restarts", status.value("restarts").toInt()},
        {"detailText", detail(state, status)},
    };
}

QString stateText(const QString &state) {
    if (state == QLatin1String("running")) return QStringLiteral("运行中");
    if (state == QLatin1String("starting")) return QStringLiteral("连接中");
    if (state == QLatin1String("failed")) return QStringLiteral("失败");
    if (state == QLatin1String("stopped")) return QStringLiteral("已关闭");
    return QStringLiteral("未知");
}

QString hostPort(const QString &host, int port) {
    const QString h = host.contains(':') && !host.startsWith('[') ? '[' + host + ']' : host;
    return h + ':' + QString::number(port);
}

QString formError(const QVariantMap &form) {
    if (!sshWord(text(form, "target"))) return QStringLiteral("SSH 目标必填 (主机, user@host 或 ~/.ssh/config 里的别名), 不能以 - 开头或含空白");
    const QString identity = text(form, "identity");
    if (!identity.isEmpty() && !(identity.startsWith('/') || identity.startsWith(QLatin1String("~/"))))
        return QStringLiteral("私钥路径写绝对路径或 ~/ 开头");
    if (!portOk(text(form, "localPort"), false)) return QStringLiteral("本机端口在 1 到 65535 之间");
    if (!portOk(text(form, "remotePort"), false)) return QStringLiteral("远端端口在 1 到 65535 之间");
    const QString remoteHost = text(form, "remoteHost");
    if (!remoteHost.isEmpty() && !sshWord(remoteHost)) return QStringLiteral("远端主机不能以 - 开头或含空白");
    return {};
}

QJsonObject body(const QVariantMap &form) {
    return QJsonObject{
        {"name", text(form, "name")},
        {"target", text(form, "target")},
        {"identity", text(form, "identity")},
        {"localHost", text(form, "localHost")},
        {"localPort", text(form, "localPort").toInt()},
        {"remoteHost", text(form, "remoteHost")},
        {"remotePort", text(form, "remotePort").toInt()},
        {"note", text(form, "note")},
    };
}

QJsonObject toggleBody(const QVariantMap &row, bool enabled) {
    QJsonObject out = body(formOf(row));
    out.insert("enabled", enabled);
    return out;
}

QVariantMap formOf(const QVariantMap &row) {
    return {
        {"name", row.value("name").toString()},
        {"target", row.value("target").toString()},
        {"identity", row.value("identity").toString()},
        {"localHost", row.value("localHost").toString()},
        {"localPort", QString::number(row.value("localPort").toInt())},
        {"remoteHost", row.value("remoteHost").toString()},
        {"remotePort", QString::number(row.value("remotePort").toInt())},
        {"note", row.value("note").toString()},
    };
}

QString errorText(const QString &code, const QString &message) {
    if (code == QLatin1String("forward_port_taken")) return QStringLiteral("这个本机地址已被另一条端口映射占用, 换一个本机端口");
    if (code == QLatin1String("too_many_forwards")) return QStringLiteral("端口映射已达上限 (64 条), 先删掉不用的");
    if (code == QLatin1String("invalid_request") || code == QLatin1String("bad_request"))
        return QStringLiteral("填写有误") + (message.isEmpty() ? QString() : QStringLiteral(": ") + message);
    return errtext::forCode(code, message);
}

Scan scan(const QJsonObject &reply) {
    Scan out;
    out.actionable = reply.value("actionable").toInt();
    for (const auto &v : reply.value("candidates").toArray()) {
        const QJsonObject c = v.toObject();
        if (!c.value("supported").toBool()) {
            ++out.unsupported;
            continue;
        }
        if (!c.value("active").toBool() && !c.value("unitEnabled").toBool()) continue;
        out.units << c.value("unit").toString();
        const QString name = c.value("name").toString().isEmpty() ? c.value("unit").toString() : c.value("name").toString();
        out.names << QStringLiteral("%1 (%2 → %3)").arg(name, hostPort(c.value("localHost").toString(), c.value("localPort").toInt()),
                                                         c.value("target").toString());
    }
    return out;
}

AdoptSummary adoptSummary(const QJsonArray &results) {
    AdoptSummary out;
    QStringList failures;
    for (const auto &v : results) {
        const QJsonObject r = v.toObject();
        if (r.value("ok").toBool()) {
            ++out.adopted;
            continue;
        }
        ++out.failed;
        const QString back = r.value("rolledBack").toBool() ? QStringLiteral(", 已交还单元") : QString();
        failures << QStringLiteral("%1: %2%3").arg(r.value("unit").toString(), r.value("error").toString(), back);
    }
    out.error = out.failed > 0;
    if (!out.error) {
        out.text = QStringLiteral("已接管 %1 个单元; 单元已停用, 端口由 hx-pxyd 看护").arg(out.adopted);
    } else {
        out.text = (out.adopted > 0 ? QStringLiteral("已接管 %1 个, %2 个失败: ").arg(out.adopted).arg(out.failed)
                                    : QStringLiteral("%1 个单元接管失败: ").arg(out.failed)) +
                   failures.join(QStringLiteral("; "));
    }
    return out;
}

}  // namespace forwardrows

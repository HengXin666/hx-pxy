#include "core/checkup.h"

#include <QDir>
#include <QJsonArray>
#include <QJsonDocument>
#include <QNetworkAccessManager>
#include <QNetworkReply>

#include "api/api_client.h"
#include "core/error_text.h"

namespace {
// the daemon answers within its own 9 s budget; a repair runs first and then checks again
constexpr int kCheckupTimeoutMs = 30000;
}  // namespace

// Why: .agents/notes/implemented/feature/2026-12-29-checkup-chain.md
Checkup::Checkup(api::ApiClient *api, QObject *parent) : QObject(parent), m_api(api) {}

Checkup::~Checkup() {
    if (m_reply) m_reply->abort();
}

QString Checkup::labelForVerdict(const QString &verdict) {
    if (verdict == QLatin1String("ok")) return QStringLiteral("链路正常");
    if (verdict == QLatin1String("warn")) return QStringLiteral("有需要注意的地方");
    if (verdict == QLatin1String("fail")) return QStringLiteral("有故障");
    return verdict;
}

QString Checkup::labelForStatus(const QString &status) {
    if (status == QLatin1String("pass")) return QStringLiteral("正常");
    if (status == QLatin1String("warn")) return QStringLiteral("注意");
    if (status == QLatin1String("fail")) return QStringLiteral("故障");
    if (status == QLatin1String("skip")) return QStringLiteral("跳过");
    return status;
}

Checkup::Report Checkup::parse(const QJsonObject &o) {
    Report r;
    r.verdict = o.value("verdict").toString();
    r.summary = o.value("summary").toString();
    r.first = o.value("first").toString();
    r.at = o.value("at").toString();
    r.durationMs = o.value("durationMs").toInt();
    for (const auto &v : o.value("checks").toArray()) {
        const QJsonObject c = v.toObject();
        r.checks << Check{c.value("id").toString(),     c.value("title").toString(), c.value("status").toString(),
                          c.value("detail").toString(), c.value("cause").toString(), c.value("fix").toString(),
                          c.value("action").toString(), c.value("repairable").toBool(), c.value("manual").toString()};
    }
    return r;
}

QString Checkup::formatReport(const Report &r, const QString &homePath) {
    QStringList lines;
    lines << QStringLiteral("hx-pxy 链路体检 %1 (%2 ms)").arg(r.at).arg(r.durationMs);
    lines << QStringLiteral("结论: %1 — %2").arg(labelForVerdict(r.verdict), r.summary);
    for (const auto &c : r.checks) {
        lines << QStringLiteral("[%1] %2: %3").arg(labelForStatus(c.status), c.title, c.detail);
        if (!c.cause.isEmpty()) lines << QStringLiteral("    原因: ") + c.cause;
        if (!c.fix.isEmpty()) lines << QStringLiteral("    建议: ") + c.fix;
        if (!c.manual.isEmpty()) lines << QStringLiteral("    命令: ") + c.manual;
    }
    QString text = lines.join(QLatin1Char('\n')) + QLatin1Char('\n');
    if (homePath.size() > 1) text.replace(homePath, QStringLiteral("~"));
    return text;
}

QString Checkup::reportText() const { return formatReport(m_report, QDir::homePath()); }

QVariantList Checkup::checks() const {
    QVariantList out;
    for (const auto &c : m_report.checks)
        out << QVariantMap{{"id", c.id},       {"title", c.title}, {"status", c.status},    {"detail", c.detail},
                           {"cause", c.cause}, {"fix", c.fix},     {"action", c.action}, {"repairable", c.repairable},
                           {"opensEnvFix", opensEnvFix(c.action)}, {"manual", c.manual}};
    return out;
}

void Checkup::apply(const Report &r) {
    m_report = r;
    m_error.clear();
    emit changed();
}

void Checkup::start() {
    if (running()) return;
    send(QStringLiteral("/checkup"), QByteArrayLiteral("{}"));
}

void Checkup::repair(const QString &action) {
    if (running() || action.isEmpty()) return;
    if (opensEnvFix(action)) {
        emit envFixRequested();
        return;
    }
    m_repairing = action;
    send(QStringLiteral("/checkup/repair"), QJsonDocument(QJsonObject{{"action", action}}).toJson(QJsonDocument::Compact));
}

void Checkup::send(const QString &path, const QByteArray &body) {
    m_error.clear();
    QNetworkRequest req = m_api->request(path);
    req.setHeader(QNetworkRequest::ContentTypeHeader, QByteArrayLiteral("application/json"));
    req.setTransferTimeout(kCheckupTimeoutMs);
    m_reply = m_api->network()->post(req, body);
    connect(m_reply, &QNetworkReply::finished, this, &Checkup::onFinished);
    emit changed();
}

void Checkup::cancel() {
    if (!m_reply) return;
    QNetworkReply *r = m_reply;
    m_reply = nullptr;
    m_repairing.clear();
    r->disconnect(this);
    r->abort();
    m_error = QStringLiteral("已取消");
    emit changed();
}

void Checkup::onFinished() {
    QNetworkReply *reply = m_reply;
    if (!reply) return;
    m_reply = nullptr;
    const bool wasRepair = !m_repairing.isEmpty();
    m_repairing.clear();
    const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
    const QByteArray body = reply->readAll();
    if (status == 200) {
        const QJsonObject o = QJsonDocument::fromJson(body).object();
        // a repair answers {action, ok, error, report}: the fresh chain, plus why the repair failed if it did
        m_report = parse(wasRepair ? o.value("report").toObject() : o);
        m_error = wasRepair && !o.value("ok").toBool() ? QStringLiteral("修复没有成功: ") + o.value("error").toString() : QString();
    } else {
        QString code, message;
        api::Reply::parseError(body, &code, &message);
        if (status == 0) code = QStringLiteral("network");
        if (code.isEmpty()) code = QStringLiteral("http_%1").arg(status);
        m_error = errtext::forCode(code, message.isEmpty() ? reply->errorString() : message);
    }
    emit changed();
}

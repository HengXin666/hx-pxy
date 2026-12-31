#include "core/ip_audit.h"

#include <QDateTime>
#include <QJsonArray>
#include <QJsonDocument>
#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <QUrlQuery>

#include "api/api_client.h"
#include "core/error_text.h"

namespace {
constexpr int kPollMs = 1500;
constexpr int kRequestTimeoutMs = 15000;
const char *const kAxes[] = {"live", "reputation", "type", "asn", "ai", "stream"};

QString localTime(const QString &iso) {
    const QDateTime at = QDateTime::fromString(iso, Qt::ISODateWithMs);
    return at.isValid() ? at.toLocalTime().toString(QStringLiteral("MM-dd HH:mm")) : QString();
}

QVariantList reasons(const QJsonArray &array) {
    QVariantList out;
    for (const auto &v : array) out << v.toObject().value("text").toString();
    return out;
}
}  // namespace

/*
 * IP 验货: 在后台轮询守护进程的验货结果, 页面只读缓存
 * .agents/notes/implemented/feature/2026-12-29-ip-quality.md
 */
IpAudit::IpAudit(api::ApiClient *api, QObject *parent) : QObject(parent), m_api(api) {
    m_poll.setInterval(kPollMs);
    connect(&m_poll, &QTimer::timeout, this, &IpAudit::poll);
}

IpAudit::~IpAudit() {
    if (m_runReply) m_runReply->abort();
    if (m_reportReply) m_reportReply->abort();
}

QString IpAudit::typeLabel(const QString &type) {
    if (type == QLatin1String("datacenter")) return QStringLiteral("机房");
    if (type == QLatin1String("pseudo-residential")) return QStringLiteral("伪家宽");
    if (type == QLatin1String("residential")) return QStringLiteral("住宅");
    if (type == QLatin1String("mobile")) return QStringLiteral("移动");
    return QStringLiteral("未知");
}

QString IpAudit::originLabel(const QString &origin) {
    if (origin == QLatin1String("native")) return QStringLiteral("原生");
    if (origin == QLatin1String("broadcast")) return QStringLiteral("广播");
    return QStringLiteral("原生 / 广播 未知");
}

QString IpAudit::confidenceLabel(const QString &confidence) {
    if (confidence == QLatin1String("high")) return QStringLiteral("把握高");
    if (confidence == QLatin1String("medium")) return QStringLiteral("把握中");
    if (confidence == QLatin1String("low")) return QStringLiteral("把握低");
    return {};
}

QString IpAudit::gradeTone(const QString &grade) {
    if (grade == QLatin1String("A") || grade == QLatin1String("B")) return QStringLiteral("success");
    if (grade == QLatin1String("C")) return QStringLiteral("info");
    if (grade == QLatin1String("D")) return QStringLiteral("warning");
    if (grade == QLatin1String("F")) return QStringLiteral("danger");
    return QStringLiteral("neutral");
}

QString IpAudit::axisLabel(const QString &axis) {
    if (axis == QLatin1String("live")) return QStringLiteral("游客实测");
    if (axis == QLatin1String("reputation")) return QStringLiteral("信誉");
    if (axis == QLatin1String("type")) return QStringLiteral("类型");
    if (axis == QLatin1String("asn")) return QStringLiteral("ASN");
    if (axis == QLatin1String("ai")) return QStringLiteral("AI");
    if (axis == QLatin1String("stream")) return QStringLiteral("流媒体");
    return axis;
}

QString IpAudit::skipLabel(const QString &reason) {
    if (reason == QLatin1String("no_key")) return QStringLiteral("未配置密钥");
    if (reason == QLatin1String("rate_limited")) return QStringLiteral("限流");
    return QStringLiteral("没查到");
}

QString IpAudit::accessLabel(const QString &access) {
    if (access == QLatin1String("yes")) return QStringLiteral("可用");
    if (access == QLatin1String("no")) return QStringLiteral("不可用");
    return QStringLiteral("未知");
}

QVariantMap IpAudit::reportView(const QJsonObject &o) {
    const QJsonObject type = o.value("type").toObject();
    const QJsonObject quality = o.value("quality").toObject();
    QString grade = quality.value("grade").toString();
    if (grade.isEmpty() || grade == QLatin1String("unknown")) grade = QStringLiteral("未知");
    QStringList where;
    for (const QString &part : {o.value("country").toString(), o.value("asn").toInt() > 0
                                    ? QStringLiteral("AS%1 %2").arg(o.value("asn").toInt()).arg(o.value("org").toString()).trimmed()
                                    : QString()})
        if (!part.isEmpty()) where << part;

    QVariantList ai;
    const QJsonObject aiObject = o.value("ai").toObject();
    for (const auto &[key, label] : {std::pair{"claude", "Claude"}, {"openai", "OpenAI"}, {"gemini", "Gemini"}}) {
        const QJsonObject entry = aiObject.value(key).toObject();
        const QString access = entry.value("access").toString();
        ai << QVariantMap{{"name", label}, {"access", access.isEmpty() ? QStringLiteral("unknown") : access},
                          {"label", accessLabel(access)}, {"region", entry.value("region").toString()}};
    }

    const QJsonArray findings = o.value("findings").toArray();
    QVariantList sections;
    for (const char *axis : kAxes) {
        QVariantList rows;
        for (const auto &v : findings) {
            const QJsonObject f = v.toObject();
            if (f.value("axis").toString() != QLatin1String(axis)) continue;
            rows << QVariantMap{{"source", f.value("source").toString()}, {"note", f.value("note").toString()},
                                {"signal", f.value("signal").toString()}, {"penalty", f.value("penalty").toInt()},
                                {"url", f.value("url").toString()}, {"at", localTime(f.value("at").toString())}};
        }
        if (!rows.isEmpty()) sections << QVariantMap{{"axis", QString::fromLatin1(axis)}, {"label", axisLabel(axis)}, {"rows", rows}};
    }
    QVariantList skipped;
    for (const auto &v : o.value("skipped").toArray()) {
        const QJsonObject s = v.toObject();
        skipped << QVariantMap{{"source", s.value("source").toString()}, {"label", skipLabel(s.value("reason").toString())},
                               {"detail", s.value("detail").toString()}};
    }
    QStringList tags;
    for (const auto &v : o.value("tags").toArray()) tags << v.toString();

    return QVariantMap{
        {"ip", o.value("ip").toString()},
        {"where", where.join(QStringLiteral(" · "))},
        {"checkedAt", localTime(o.value("checkedAt").toString())},
        {"type", type.value("type").toString()},
        {"typeLabel", typeLabel(type.value("type").toString())},
        {"originLabel", originLabel(type.value("origin").toString())},
        {"confidenceLabel", confidenceLabel(type.value("confidence").toString())},
        {"typeReasons", reasons(type.value("reasons").toArray())},
        {"grade", grade},
        {"gradeTone", gradeTone(grade)},
        {"score", quality.value("score").toInt(-1)},
        {"qualityReasons", reasons(quality.value("reasons").toArray())},
        {"ai", ai},
        {"sections", sections},
        {"skipped", skipped},
        {"tags", tags},
        {"otherExits", o.value("otherExits").toVariant()},
    };
}

QVariantList IpAudit::runNodes(const QJsonArray &nodes) {
    QVariantList out;
    for (const auto &v : nodes) {
        const QJsonObject n = v.toObject();
        const QString state = n.value("state").toString();
        const QString stateLabel = state == QLatin1String("done") ? QString()
                                   : state == QLatin1String("running") ? QStringLiteral("验货中")
                                   : state == QLatin1String("failed") ? QStringLiteral("失败")
                                                                      : QStringLiteral("排队");
        QString grade = n.value("grade").toString();
        if (grade == QLatin1String("unknown")) grade = QStringLiteral("未知");
        out << QVariantMap{{"node", n.value("node").toString()}, {"state", state}, {"stateLabel", stateLabel},
                           {"typeLabel", state == QLatin1String("done") ? typeLabel(n.value("type").toString()) : QString()},
                           {"grade", grade}, {"gradeTone", gradeTone(grade)}, {"error", n.value("error").toString()}};
    }
    return out;
}

void IpAudit::applyRun(const QJsonObject &run) {
    m_runId = run.value("id").toString();
    m_runState = run.value("state").toString();
    m_total = run.value("total").toInt();
    m_done = run.value("done").toInt();
    m_nodes = runNodes(run.value("nodes").toArray());
    if (running()) {
        if (!m_poll.isActive()) m_poll.start();
    } else {
        m_poll.stop();
    }
    emit runChanged();
    if (!m_follow.isEmpty()) {
        for (const auto &v : m_nodes) {
            const QVariantMap n = v.toMap();
            if (n.value("node").toString() == m_follow && n.value("state").toString() != QLatin1String("pending")
                && n.value("state").toString() != QLatin1String("running")) {
                const QString node = m_follow;
                m_follow.clear();
                showReport(node);
            }
        }
    }
}

void IpAudit::applyReport(const QString &node, const QJsonObject &report) {
    m_reportNode = node;
    m_report = report.isEmpty() ? QVariantMap{} : reportView(report);
    emit reportChanged();
}

void IpAudit::setError(const QString &message) {
    if (m_error == message) return;
    m_error = message;
    emit errorChanged();
}

QString IpAudit::errorFrom(QNetworkReply *reply, const QByteArray &body) const {
    const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
    QString code, message;
    api::Reply::parseError(body, &code, &message);
    if (status == 0) code = QStringLiteral("network");
    if (code == QLatin1String("ip_audit_busy")) return QStringLiteral("已有一批验货在跑, 等它跑完或先停止");
    if (code.isEmpty()) code = QStringLiteral("http_%1").arg(status);
    return errtext::forCode(code, message.isEmpty() ? reply->errorString() : message);
}

void IpAudit::auditGroup(const QString &group) { start(QJsonObject{{"group", group}}, QString()); }

void IpAudit::auditNode(const QString &node, bool fresh) {
    start(QJsonObject{{"proxies", QJsonArray{node}}, {"fresh", fresh}}, node);
}

void IpAudit::start(const QJsonObject &body, const QString &show) {
    if (m_runReply) return;
    setError({});
    m_follow = show;
    QNetworkRequest req = m_api->request(QStringLiteral("/ip-audit/runs"));
    req.setHeader(QNetworkRequest::ContentTypeHeader, QByteArrayLiteral("application/json"));
    req.setTransferTimeout(kRequestTimeoutMs);
    m_runReply = m_api->network()->post(req, QJsonDocument(body).toJson(QJsonDocument::Compact));
    QNetworkReply *reply = m_runReply;
    connect(reply, &QNetworkReply::finished, this, [this, reply] {
        reply->deleteLater();
        m_runReply = nullptr;
        const QByteArray body = reply->readAll();
        if (reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt() == 202) {
            applyRun(QJsonDocument::fromJson(body).object());
        } else {
            m_follow.clear();
            setError(errorFrom(reply, body));
        }
    });
}

void IpAudit::poll() {
    if (m_runReply || m_runId.isEmpty()) return;
    QNetworkRequest req = m_api->request(QStringLiteral("/ip-audit/runs/") + m_runId);
    req.setTransferTimeout(kRequestTimeoutMs);
    m_runReply = m_api->network()->get(req);
    QNetworkReply *reply = m_runReply;
    connect(reply, &QNetworkReply::finished, this, [this, reply] {
        reply->deleteLater();
        m_runReply = nullptr;
        if (reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt() == 200)
            applyRun(QJsonDocument::fromJson(reply->readAll()).object());
    });
}

void IpAudit::cancel() {
    if (m_runId.isEmpty() || !running()) return;
    QNetworkRequest req = m_api->request(QStringLiteral("/ip-audit/runs/") + m_runId);
    req.setTransferTimeout(kRequestTimeoutMs);
    QNetworkReply *reply = m_api->network()->deleteResource(req);
    connect(reply, &QNetworkReply::finished, this, [this, reply] {
        reply->deleteLater();
        if (reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt() == 200)
            applyRun(QJsonDocument::fromJson(reply->readAll()).object());
    });
}

void IpAudit::showReport(const QString &node) {
    if (m_reportReply) m_reportReply->abort();
    QUrlQuery query;
    query.addQueryItem(QStringLiteral("node"), node);
    QNetworkRequest req = m_api->request(QStringLiteral("/ip-audit/report?") + query.toString(QUrl::FullyEncoded));
    req.setTransferTimeout(kRequestTimeoutMs);
    m_reportReply = m_api->network()->get(req);
    QNetworkReply *reply = m_reportReply;
    m_reportNode = node;
    emit reportChanged();
    connect(reply, &QNetworkReply::finished, this, [this, reply, node] {
        reply->deleteLater();
        if (m_reportReply == reply) m_reportReply = nullptr;
        const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
        if (reply->error() == QNetworkReply::OperationCanceledError) return;
        if (status == 200) {
            applyReport(node, QJsonDocument::fromJson(reply->readAll()).object());
        } else {
            applyReport(node, {});
            if (status != 404) setError(errorFrom(reply, reply->readAll()));
        }
    });
}

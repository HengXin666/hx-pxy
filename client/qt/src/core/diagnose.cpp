#include "core/diagnose.h"

#include <QJsonArray>
#include <QJsonDocument>
#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <algorithm>

#include "api/api_client.h"
#include "core/error_text.h"

namespace {
// the daemon answers within its own 20 s budget; leave room for the first diagnosis applying its listener
constexpr int kDiagnoseTimeoutMs = 35000;
}  // namespace

// Why: .agents/notes/implemented/feature/2026-12-20-client-diagnose.md
Diagnose::Diagnose(api::ApiClient *api, QObject *parent) : QObject(parent), m_api(api) {}

Diagnose::~Diagnose() {
    if (m_reply) m_reply->abort();
}

QString Diagnose::labelForStage(const QString &name) {
    if (name == QLatin1String("controller")) return QStringLiteral("控制器");
    if (name == QLatin1String("dns")) return QStringLiteral("DNS 解析");
    if (name == QLatin1String("local")) return QStringLiteral("本机端口");
    if (name == QLatin1String("connect")) return QStringLiteral("CONNECT");
    if (name == QLatin1String("tls")) return QStringLiteral("TLS 握手");
    if (name == QLatin1String("first_byte")) return QStringLiteral("首字节");
    if (name == QLatin1String("request")) return QStringLiteral("整个请求");
    if (name == QLatin1String("node_204")) return QStringLiteral("节点 → 204");
    if (name == QLatin1String("node_target")) return QStringLiteral("节点 → 目标");
    if (name == QLatin1String("direct")) return QStringLiteral("直连 → 目标");
    return name;
}

QString Diagnose::labelForVerdict(const QString &verdict) {
    if (verdict == QLatin1String("ok")) return QStringLiteral("正常");
    if (verdict == QLatin1String("dns_slow")) return QStringLiteral("DNS 慢");
    if (verdict == QLatin1String("local_slow")) return QStringLiteral("hx-pxy 本机慢");
    if (verdict == QLatin1String("node_slow")) return QStringLiteral("节点慢");
    if (verdict == QLatin1String("node_down")) return QStringLiteral("节点不可用");
    if (verdict == QLatin1String("target_slow")) return QStringLiteral("目标网站慢");
    if (verdict == QLatin1String("blocked_by_rule")) return QStringLiteral("被规则拒绝");
    return verdict;
}

Diagnose::Result Diagnose::parse(const QJsonObject &o) {
    Result r;
    r.url = o.value("url").toString();
    r.host = o.value("host").toString();
    r.verdict = o.value("verdict").toString();
    r.summary = o.value("summary").toString();
    r.rule = o.value("rule").toString();
    r.rulePayload = o.value("rulePayload").toString();
    r.node = o.value("node").toString();
    r.status = o.value("status").toInt();
    for (const auto &v : o.value("chains").toArray()) r.chains << v.toString();
    for (const auto &v : o.value("stages").toArray()) {
        const QJsonObject s = v.toObject();
        Stage st;
        st.name = s.value("name").toString();
        st.label = labelForStage(st.name);
        st.detail = s.value("detail").toString();
        st.ms = s.value("ms").toInt();
        st.ok = s.value("ok").toBool();
        st.skipped = s.value("skipped").toBool();
        r.stages << st;
    }
    return r;
}

QString Diagnose::routeText(const Result &r) {
    if (r.chains.isEmpty()) return {};
    QStringList route = r.chains;
    std::reverse(route.begin(), route.end());
    QString rule = r.rule;
    if (!r.rulePayload.isEmpty()) rule += QLatin1Char(',') + r.rulePayload;
    if (!rule.isEmpty()) route.prepend(rule);
    return route.join(QStringLiteral(" → "));
}

QVariantList Diagnose::stages() const {
    QVariantList out;
    for (const auto &s : m_result.stages)
        out << QVariantMap{{"name", s.name}, {"label", s.label}, {"ms", s.ms}, {"ok", s.ok}, {"skipped", s.skipped}, {"detail", s.detail}};
    return out;
}

void Diagnose::reset() {
    if (running()) return;
    m_result = {};
    m_error.clear();
    emit changed();
}

void Diagnose::apply(const Result &r) {
    m_result = r;
    m_error.clear();
    emit changed();
}

void Diagnose::start(const QString &url) {
    if (running()) return;
    m_result = {};
    m_result.url = url.trimmed();
    m_error.clear();
    QNetworkRequest req = m_api->request(QStringLiteral("/diagnose"));
    req.setHeader(QNetworkRequest::ContentTypeHeader, QByteArrayLiteral("application/json"));
    req.setTransferTimeout(kDiagnoseTimeoutMs);
    const QByteArray body = QJsonDocument(QJsonObject{{"url", m_result.url}}).toJson(QJsonDocument::Compact);
    m_reply = m_api->network()->post(req, body);
    connect(m_reply, &QNetworkReply::finished, this, &Diagnose::onFinished);
    emit changed();
}

void Diagnose::cancel() {
    if (!m_reply) return;
    QNetworkReply *r = m_reply;
    m_reply = nullptr;
    r->disconnect(this);
    r->abort();
    m_error = QStringLiteral("已取消");
    emit changed();
}

void Diagnose::onFinished() {
    QNetworkReply *reply = m_reply;
    if (!reply) return;
    m_reply = nullptr;
    const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
    const QByteArray body = reply->readAll();
    if (status == 200) {
        m_result = parse(QJsonDocument::fromJson(body).object());
        m_error.clear();
    } else {
        QString code, message;
        api::Reply::parseError(body, &code, &message);
        if (status == 0) code = QStringLiteral("network");
        if (code.isEmpty()) code = QStringLiteral("http_%1").arg(status);
        m_error = errtext::forCode(code, message.isEmpty() ? reply->errorString() : message);
    }
    emit changed();
}

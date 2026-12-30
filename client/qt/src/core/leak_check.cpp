#include "core/leak_check.h"

#include <QJsonArray>
#include <QJsonDocument>
#include <QNetworkAccessManager>
#include <QNetworkReply>
#include <QTimer>
#include <algorithm>

#include "api/api_client.h"
#include "core/backend.h"
#include "core/error_text.h"
#include "core/leak_view.h"

namespace {
// the daemon answers within its own 12 s budget
constexpr int kLeakCheckTimeoutMs = 20000;
// any URL opens the diagnosis listener; Cloudflare's trace is small and answers everywhere
constexpr auto kOpenDiagnoseURL = "https://www.cloudflare.com/cdn-cgi/trace";
// after 打开 TUN: the daemon applies the config, Mihomo brings the device up
constexpr int kTunSettleMs = 2500;

int rank(const QString &severity) {
    if (severity == QLatin1String("leak")) return 0;
    if (severity == QLatin1String("warn")) return 1;
    return 2;
}
}  // namespace

/*
泄露检测页: 只读检查与严格模式开关
.agents/notes/implemented/feature/2026-12-29-client-leak-check-strict-mode.md
*/
LeakCheck::LeakCheck(QObject *parent) : QObject(parent) {}

LeakCheck::~LeakCheck() {
    if (m_reply) m_reply->abort();
}

void LeakCheck::setBackend(QObject *backend) {
    if (m_backend == backend) return;
    m_backend = backend;
    auto *b = qobject_cast<Backend *>(backend);
    m_api = b ? b->apiClient() : nullptr;
    emit changed();
}

QString LeakCheck::hopLabel(const QString &hop) {
    if (hop == QLatin1String("app")) return QStringLiteral("程序");
    if (hop == QLatin1String("tun")) return QStringLiteral("TUN");
    if (hop == QLatin1String("rule")) return QStringLiteral("规则");
    if (hop == QLatin1String("group")) return QStringLiteral("代理组");
    if (hop == QLatin1String("node")) return QStringLiteral("节点");
    if (hop == QLatin1String("exit")) return QStringLiteral("出口");
    if (hop == QLatin1String("dns")) return QStringLiteral("DNS");
    return hop;
}

LeakCheck::Result LeakCheck::parse(const QJsonObject &o) {
    Result r;
    r.valid = true;
    r.leaking = o.value("leaking").toBool();
    r.tunOwner = o.value("tunOwner").toString();
    r.strictActive = o.value("strictActive").toBool();
    const QJsonObject strict = o.value("strictMode").toObject();
    r.strictEnabled = strict.value("enabled").toBool();
    r.strictIpv6 = strict.value("ipv6").toString(QStringLiteral("block"));
    for (const auto &v : o.value("foreignTun").toArray()) r.foreignTun << v.toString();
    for (const auto &v : o.value("path").toArray()) {
        const QJsonObject h = v.toObject();
        r.path << Hop{h.value("hop").toString(), h.value("label").toString(), h.value("severity").toString()};
    }
    for (const auto &v : o.value("findings").toArray()) {
        const QJsonObject f = v.toObject();
        r.findings << Finding{f.value("id").toString(), f.value("hop").toString(), f.value("severity").toString(),
                              f.value("title").toString(), f.value("detail").toString()};
    }
    // leaks first, then warnings; the daemon's order within each
    std::stable_sort(r.findings.begin(), r.findings.end(),
                     [](const Finding &a, const Finding &b) { return rank(a.severity) < rank(b.severity); });
    for (const auto &v : o.value("protocols").toArray()) {
        const QJsonObject p = v.toObject();
        Protocol row{p.value("id").toString(),   p.value("name").toString(),     p.value("rule").toString(),
                     p.value("exit").toString(), p.value("severity").toString(), p.value("detail").toString()};
        for (const auto &c : p.value("chain").toArray()) row.chain << c.toString();
        if (p.value("nodeUdp").isBool()) row.nodeUdp = p.value("nodeUdp").toBool() ? 1 : 0;
        r.protocols << row;
    }
    const QJsonObject exits = o.value("exits").toObject();
    const auto exit = [&exits](const char *key) {
        const QJsonObject e = exits.value(QLatin1String(key)).toObject();
        return Exit{e.value("ip").toString(), e.value("location").toString(), e.value("error").toString(),
                    e.value("ok").toBool(), e.value("skipped").toBool()};
    };
    r.self = exit("self");
    r.selfIpv6 = exit("selfIpv6");
    r.selfUdp = exit("selfUdp");
    r.proxy = exit("proxy");
    r.proxyUdp = exit("proxyUdp");
    r.dnsResolver = exits.value("dnsResolver").toString();
    r.proxySkipped = r.proxy.skipped;
    const QJsonObject locale = o.value("locale").toObject();
    r.timeZone = locale.value("timeZone").toString();
    r.country = locale.value("country").toString();
    r.language = locale.value("language").toString();
    for (const auto &v : o.value("routes").toArray()) {
        const QJsonObject route = v.toObject();
        r.routes << Route{route.value("target").toString(), route.value("interface").toString()};
    }
    for (const auto &v : o.value("processes").toArray()) {
        const QJsonObject p = v.toObject();
        r.processes << Process{p.value("process").toString(), p.value("connections").toInt(), p.value("direct").toInt(),
                               p.value("udpFallback").toInt()};
    }
    return r;
}

QString LeakCheck::ownerLine(const Result &r) {
    if (!r.valid) return QStringLiteral("检查 DNS, UDP (WebRTC / QUIC), IPv6 与时区是否绕开代理; 只读, 不改任何设置");
    if (r.tunOwner == QLatin1String("hx-pxy"))
        return r.strictActive ? QStringLiteral("hx-pxy 的 TUN · 严格模式生效中") : QStringLiteral("hx-pxy 的 TUN");
    if (r.tunOwner == QLatin1String("foreign"))
        return QStringLiteral("TUN 由 %1 管理 · 只读报告它的路径, hx-pxy 不改动它").arg(r.foreignTun.join(QStringLiteral(", ")));
    return QStringLiteral("没有 TUN · 只有认系统代理的程序走代理");
}

QVariantList LeakCheck::path() const {
    QVariantList out;
    for (const auto &h : m_result.path)
        out << QVariantMap{{"hop", h.hop}, {"name", hopLabel(h.hop)}, {"label", h.label}, {"severity", h.severity}};
    return out;
}

QVariantList LeakCheck::findings() const {
    QVariantList out;
    for (const auto &f : m_result.findings)
        out << QVariantMap{{"id", f.id}, {"hop", f.hop}, {"hopName", hopLabel(f.hop)}, {"severity", f.severity},
                           {"title", f.title}, {"detail", f.detail}};
    return out;
}

QVariantList LeakCheck::processes() const {
    QVariantList out;
    for (const auto &p : m_result.processes)
        out << QVariantMap{{"process", p.name}, {"connections", p.connections}, {"direct", p.direct}, {"udpFallback", p.udpFallback}};
    return out;
}

QVariantList LeakCheck::protocols() const {
    QVariantList out;
    for (const auto &p : m_result.protocols)
        out << QVariantMap{{"id", p.id},         {"name", p.name},         {"rule", p.rule},
                           {"chain", p.chain},   {"nodeUdp", p.nodeUdp},   {"exit", p.exit},
                           {"severity", p.severity}, {"detail", p.detail}};
    return out;
}

QVariantList LeakCheck::checks() const { return leakview::toVariant(leakview::checks(m_result)); }

QVariantList LeakCheck::chains() const { return leakview::toVariant(leakview::chains(m_result)); }

QVariantMap LeakCheck::fix() const { return leakview::toVariant(leakview::fix(m_result, m_strictEnabled)); }

void LeakCheck::applyFix() {
    const QString kind = leakview::fix(m_result, m_strictEnabled).kind;
    if (kind == QLatin1String("strict")) {
        setStrict(true, m_strictIpv6);
    } else if (kind == QLatin1String("proxy")) {
        startWithProxy();
    } else if (kind == QLatin1String("tun")) {
        auto *b = qobject_cast<Backend *>(m_backend.data());
        if (!b) return;
        b->setTun(true);
        // the TUN comes up with the next config apply; check once it had time to
        QTimer::singleShot(kTunSettleMs, this, &LeakCheck::start);
    }
}

int LeakCheck::count(const QString &severity) const {
    return int(std::count_if(m_result.findings.begin(), m_result.findings.end(),
                             [&](const Finding &f) { return f.severity == severity; }));
}

void LeakCheck::apply(const Result &r) {
    m_result = r;
    m_strictEnabled = r.strictEnabled;
    m_strictIpv6 = r.strictIpv6.isEmpty() ? QStringLiteral("block") : r.strictIpv6;
    m_error.clear();
    emit changed();
}

void LeakCheck::start() {
    if (running() || !m_api) return;
    m_error.clear();
    QNetworkRequest req = m_api->request(QStringLiteral("/leak-check"));
    req.setHeader(QNetworkRequest::ContentTypeHeader, QByteArrayLiteral("application/json"));
    req.setTransferTimeout(kLeakCheckTimeoutMs);
    m_reply = m_api->network()->post(req, QByteArrayLiteral("{}"));
    connect(m_reply, &QNetworkReply::finished, this, &LeakCheck::onFinished);
    emit changed();
}

void LeakCheck::startWithProxy() {
    if (running() || !m_api) return;
    m_error.clear();
    m_preparing = true;
    emit changed();
    const QJsonObject body{{"url", QString::fromLatin1(kOpenDiagnoseURL)}};
    m_api->sendJson("POST", QStringLiteral("/diagnose"), QJsonDocument(body), this, [this](const api::Reply &r) {
        m_preparing = false;
        if (!r.ok() && r.code != QLatin1String("diagnose_busy")) {
            m_error = errtext::forCode(r.code, r.message);
            emit changed();
            return;
        }
        start();
    });
}

void LeakCheck::onFinished() {
    QNetworkReply *reply = m_reply;
    if (!reply) return;
    m_reply = nullptr;
    reply->deleteLater();
    const int status = reply->attribute(QNetworkRequest::HttpStatusCodeAttribute).toInt();
    const QByteArray body = reply->readAll();
    if (status == 200) {
        apply(parse(QJsonDocument::fromJson(body).object()));
        return;
    }
    QString code, message;
    api::Reply::parseError(body, &code, &message);
    if (status == 0) code = QStringLiteral("network");
    if (code.isEmpty()) code = QStringLiteral("http_%1").arg(status);
    m_error = errtext::forCode(code, message.isEmpty() ? reply->errorString() : message);
    emit changed();
}

void LeakCheck::readStrict(const QJsonObject &status) {
    const QJsonObject strict = status.value("strictMode").toObject();
    m_strictEnabled = strict.value("enabled").toBool();
    m_strictIpv6 = strict.value("ipv6").toString(QStringLiteral("block"));
    if (m_strictIpv6.isEmpty()) m_strictIpv6 = QStringLiteral("block");
}

void LeakCheck::loadStrict() {
    if (!m_api) return;
    m_api->get(QStringLiteral("/status"), this, [this](const api::Reply &r) {
        if (!r.ok()) return;
        readStrict(r.json().object());
        emit changed();
    });
}

void LeakCheck::setStrict(bool enabled, const QString &ipv6) {
    if (!m_api || m_strictBusy) return;
    m_strictBusy = true;
    m_error.clear();
    emit changed();
    const QJsonObject body{{"enabled", enabled}, {"ipv6", ipv6.isEmpty() ? QStringLiteral("block") : ipv6}};
    m_api->sendJson("PUT", QStringLiteral("/strict-mode"), QJsonDocument(body), this, [this](const api::Reply &r) {
        m_strictBusy = false;
        if (r.ok()) {
            readStrict(r.json().object());
            if (QNetworkReply *old = m_reply) {  // a check started before the change would show the old paths
                m_reply = nullptr;
                old->disconnect(this);
                old->abort();
                old->deleteLater();
            }
            emit changed();
            start();
            return;
        }
        m_error = errtext::forCode(r.code, r.message);
        emit changed();
    });
}

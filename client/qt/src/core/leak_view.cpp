#include "core/leak_view.h"

#include <QStringList>
#include <algorithm>
#include <initializer_list>

namespace leakview {
namespace {

int rank(const QString &severity) {
    if (severity == QLatin1String("leak")) return 2;
    if (severity == QLatin1String("warn")) return 1;
    return 0;
}

// the worst finding among ids (the first on a tie), or null when none of them came back
const LeakCheck::Finding *worst(const LeakCheck::Result &r, std::initializer_list<const char *> ids) {
    const LeakCheck::Finding *out = nullptr;
    for (const char *id : ids)
        for (const auto &f : r.findings)
            if (f.id == QLatin1String(id) && (!out || rank(f.severity) > rank(out->severity))) out = &f;
    return out;
}

const LeakCheck::Protocol *protocol(const LeakCheck::Result &r, const char *id) {
    for (const auto &p : r.protocols)
        if (p.id == QLatin1String(id)) return &p;
    return nullptr;
}

QString statusText(const QString &severity) {
    if (severity == QLatin1String("leak")) return QStringLiteral("泄露");
    if (severity == QLatin1String("warn")) return QStringLiteral("留意");
    return QStringLiteral("通过");
}

// one card: the worst of its findings (plus an extra severity, the QUIC row) names its tone and detail
Check card(const LeakCheck::Result &r, const char *id, const QString &title, const char *icon,
           std::initializer_list<const char *> ids, QList<Fact> facts, const QString &extraSeverity = {},
           const QString &extraDetail = {}) {
    Check c{QString::fromLatin1(id), title, QString::fromLatin1(icon), QStringLiteral("neutral"), QStringLiteral("未测"), {}, std::move(facts)};
    const LeakCheck::Finding *f = worst(r, ids);
    QString severity;
    if (f) {
        severity = f->severity;
        c.detail = f->severity == QLatin1String("ok") ? f->detail : f->title + QStringLiteral(": ") + f->detail;
    }
    if (!extraSeverity.isEmpty() && (!f || rank(extraSeverity) > rank(severity))) {
        severity = extraSeverity;
        c.detail = extraDetail;
    }
    if (!severity.isEmpty()) {
        c.tone = toneOf(severity);
        c.status = statusText(severity);
    }
    return c;
}

QString headline(const QString &detail) {
    const int colon = detail.indexOf(QLatin1Char(':'));
    return colon > 0 ? detail.left(colon) : detail;
}

bool isOutbound(const QString &name) {
    return name == QLatin1String("DIRECT") || name == QLatin1String("REJECT") || name == QLatin1String("REJECT-DROP");
}

QString hopName(const QString &hop) {
    return hop == QLatin1String("tun") ? QStringLiteral("入口") : LeakCheck::hopLabel(hop);
}

QString hopIcon(const QString &hop) {
    if (hop == QLatin1String("app")) return QStringLiteral("monitor");
    if (hop == QLatin1String("tun")) return QStringLiteral("plug");
    if (hop == QLatin1String("rule")) return QStringLiteral("list");
    if (hop == QLatin1String("group")) return QStringLiteral("layers");
    if (hop == QLatin1String("node")) return QStringLiteral("server");
    if (hop == QLatin1String("exit")) return QStringLiteral("globe");
    return {};
}

QString shortName(const LeakCheck::Protocol &p) {
    if (p.id == QLatin1String("tcp")) return QStringLiteral("TCP");
    if (p.id == QLatin1String("udp")) return QStringLiteral("UDP · WebRTC");
    if (p.id == QLatin1String("quic")) return QStringLiteral("QUIC");
    if (p.id == QLatin1String("dns")) return QStringLiteral("DNS");
    if (p.id == QLatin1String("doh")) return QStringLiteral("DoH");
    if (p.id == QLatin1String("ipv6")) return QStringLiteral("IPv6");
    return p.name;
}

Chain overall(const LeakCheck::Result &r) {
    Chain c{QStringLiteral("path"), QStringLiteral("总览"), QStringLiteral("success"), {}};
    int worstRank = 0;
    for (const auto &h : r.path) {
        Hop hop{hopName(h.hop), h.label, toneOf(h.severity), hopIcon(h.hop), {}};
        // the hop's worst finding names it; DNS findings sit on the rule hop, as the daemon counts them
        const LeakCheck::Finding *note = nullptr;
        for (const auto &f : r.findings) {
            const QString on = f.hop == QLatin1String("dns") ? QStringLiteral("rule") : f.hop;
            if (on == h.hop && f.severity != QLatin1String("ok") && (!note || rank(f.severity) > rank(note->severity))) note = &f;
        }
        if (note) hop.note = note->title;
        worstRank = qMax(worstRank, rank(h.severity));
        c.hops << hop;
    }
    c.tone = toneOf(worstRank == 2 ? QStringLiteral("leak") : worstRank == 1 ? QStringLiteral("warn") : QStringLiteral("ok"));
    return c;
}

Chain forProtocol(const LeakCheck::Result &r, const LeakCheck::Protocol &p) {
    Chain c{p.id, shortName(p), toneOf(p.severity), {}};
    const bool udpLike = p.id == QLatin1String("udp") || p.id == QLatin1String("quic");
    const QString app = r.path.isEmpty() ? QStringLiteral("程序") : r.path.first().label;
    const QString inbound = r.path.size() > 1 ? r.path.at(1).label : QStringLiteral("—");
    c.hops << Hop{QStringLiteral("程序"), app, QStringLiteral("success"), hopIcon("app"), {}};
    c.hops << Hop{QStringLiteral("入口"), inbound, QStringLiteral("success"), hopIcon("tun"), {}};
    int outbound = -1;  // the hop where the traffic leaves the proxy: DIRECT / REJECT, or the rule when there is none
    if (!p.rule.isEmpty()) c.hops << Hop{QStringLiteral("规则"), p.rule, QStringLiteral("success"), hopIcon("rule"), {}};
    if (p.chain.size() == 1 && isOutbound(p.chain.first())) {
        outbound = int(c.hops.size());
        c.hops << Hop{QStringLiteral("出站"), p.chain.first(), QStringLiteral("success"), QStringLiteral("route"), {}};
    } else if (!p.chain.isEmpty()) {
        if (p.chain.size() > 1)
            c.hops << Hop{QStringLiteral("代理组"), p.chain.mid(0, p.chain.size() - 1).join(QStringLiteral(" → ")),
                          QStringLiteral("success"), hopIcon("group"), {}};
        Hop node{QStringLiteral("节点"), p.chain.last(), QStringLiteral("success"), hopIcon("node"), {}};
        if (udpLike && p.nodeUdp == 0) {
            node.tone = QStringLiteral("warning");
            node.note = QStringLiteral("不支持 UDP");
        }
        c.hops << node;
    }
    const int exitHop = int(c.hops.size());
    c.hops << Hop{QStringLiteral("出口"), p.exit.isEmpty() ? QStringLiteral("—") : p.exit, QStringLiteral("success"), hopIcon("exit"), {}};
    if (p.severity == QLatin1String("ok")) return c;
    // where the leak sits: UDP leaves at DIRECT (or the rule that sent it there), IPv6 skips the inbound, the rest
    // shows at the exit the other side sees
    QList<int> marked;
    if (udpLike && outbound >= 0) marked << outbound;
    if (p.id == QLatin1String("ipv6")) marked << 1;
    marked << exitHop;
    const QString tone = toneOf(p.severity);
    for (int i : marked) c.hops[i].tone = tone;
    c.hops[marked.first()].note = headline(p.detail);
    return c;
}

}  // namespace

QString toneOf(const QString &severity) {
    if (severity == QLatin1String("leak")) return QStringLiteral("danger");
    if (severity == QLatin1String("warn")) return QStringLiteral("warning");
    if (severity == QLatin1String("ok")) return QStringLiteral("success");
    return QStringLiteral("neutral");
}

QString describe(const LeakCheck::Exit &exit) {
    if (exit.skipped) return QStringLiteral("未测");
    if (!exit.ok) return exit.error.isEmpty() ? QStringLiteral("—") : exit.error;
    return exit.location.isEmpty() ? exit.ip : exit.ip + QStringLiteral(" · ") + exit.location;
}

QList<Check> checks(const LeakCheck::Result &r) {
    if (!r.valid) return {};
    const auto danger = [](bool bad) { return bad ? QStringLiteral("danger") : QString(); };
    const bool sameAsDirect = r.proxy.ok && r.self.ok && r.proxy.ip == r.self.ip;
    const bool udpDirect = r.proxyUdp.ok && r.self.ok && r.proxyUdp.ip == r.self.ip;
    const LeakCheck::Finding *resolver = worst(r, {"dns_resolver"});
    const LeakCheck::Finding *v6 = worst(r, {"route_v6", "ipv6_bypass"});
    const LeakCheck::Finding *tz = worst(r, {"timezone"});
    QString v6Route = QStringLiteral("—");
    for (const auto &route : r.routes)
        if (route.target.startsWith(QLatin1Char('['))) v6Route = route.interface.isEmpty() ? QStringLiteral("—") : route.interface;
    const LeakCheck::Protocol *udp = protocol(r, "udp");
    const LeakCheck::Protocol *quic = protocol(r, "quic");
    const LeakCheck::Protocol *doh = protocol(r, "doh");
    int fallback = 0;
    for (const auto &p : r.processes) fallback += p.udpFallback;
    const QString nodeUdp = !udp || udp->nodeUdp < 0 ? QStringLiteral("未知") : udp->nodeUdp ? QStringLiteral("支持") : QStringLiteral("不支持");
    QString language = r.language.section(QLatin1Char('.'), 0, 0);

    return {
        card(r, "exit", QStringLiteral("出口 IP"), "globe", {"proxy_exit", "route_v4", "tun_off"},
             {{QStringLiteral("经代理"), describe(r.proxy), danger(sameAsDirect)}, {QStringLiteral("直连"), describe(r.self), {}}}),
        card(r, "dns", QStringLiteral("DNS 解析器"), "server", {"dns_resolver", "dns_upstream_direct", "dns_tcp_unhijacked", "dns_system"},
             {{QStringLiteral("解析器"), r.dnsResolver.isEmpty() ? QStringLiteral("—") : r.dnsResolver,
               danger(resolver && resolver->severity == QLatin1String("leak"))},
              {QStringLiteral("出口"), r.proxy.location.isEmpty() ? QStringLiteral("—") : r.proxy.location, {}}}),
        card(r, "webrtc", QStringLiteral("WebRTC / STUN"), "radar", {"proxy_udp", "udp_exit"},
             {{QStringLiteral("经代理"), describe(r.proxyUdp), danger(udpDirect)},
              {QStringLiteral("真实 IP"), describe(r.selfUdp.ok ? r.selfUdp : r.self), {}}}),
        card(r, "ipv6", QStringLiteral("IPv6"), "network", {"route_v6", "ipv6_bypass"},
             {{QStringLiteral("本机"), r.selfIpv6.ok ? describe(r.selfIpv6) : QStringLiteral("没有 IPv6"), {}},
              {QStringLiteral("路由"), v6Route, danger(v6 && v6->severity == QLatin1String("leak"))}}),
        card(r, "quic", QStringLiteral("QUIC / UDP"), "zap", {"udp_fallback_direct", "process_udp_direct"},
             {{QStringLiteral("节点 UDP"), nodeUdp, udp && udp->nodeUdp == 0 ? QStringLiteral("warning") : QString()},
              {QStringLiteral("兜底直连"), QStringLiteral("%1 条").arg(fallback), danger(fallback > 0)}},
             quic ? quic->severity : QString(), quic ? quic->detail : QString()),
        card(r, "timezone", QStringLiteral("时区 / 语言"), "clock", {"timezone"},
             {{QStringLiteral("系统"), r.timeZone.isEmpty() ? QStringLiteral("—") : r.timeZone + (language.isEmpty() ? QString() : QStringLiteral(" · ") + language), {}},
              {QStringLiteral("出口"), r.proxy.location.isEmpty() ? QStringLiteral("—") : r.proxy.location,
               tz && tz->severity == QLatin1String("warn") ? QStringLiteral("warning") : QString()}}),
        card(r, "doh", QStringLiteral("DoH / DoT"), "lock", {"doh_route"},
             {{QStringLiteral("路径"), doh ? (doh->rule.isEmpty() ? doh->exit : doh->rule + QStringLiteral(" → ") + doh->exit) : QStringLiteral("—"), {}}}),
    };
}

QList<Chain> chains(const LeakCheck::Result &r) {
    if (!r.valid || r.path.isEmpty()) return {};
    QList<Chain> out{overall(r)};
    for (const auto &p : r.protocols) out << forProtocol(r, p);
    return out;
}

Fix fix(const LeakCheck::Result &r, bool strictEnabled) {
    if (!r.valid) return {QStringLiteral("none"), {}, {}, {}};
    const bool leak = std::any_of(r.findings.begin(), r.findings.end(), [](const auto &f) { return f.severity == QLatin1String("leak"); });
    if (leak && r.tunOwner == QLatin1String("hx-pxy") && !strictEnabled)
        return {QStringLiteral("strict"), QStringLiteral("打开严格模式就能堵住"),
                QStringLiteral("节点带不了的 UDP 改为拒绝 (WebRTC, QUIC 不再直连), IPv6 进 TUN, DNS 全劫持并按规则查询; 关掉即恢复原样"),
                QStringLiteral("一键修复")};
    if (leak && r.tunOwner == QLatin1String("hx-pxy") && !r.strictActive)
        return {QStringLiteral("advice"), QStringLiteral("严格模式已打开, 还没生效"), QStringLiteral("配置应用完成后重新检测"), {}};
    if (leak && r.tunOwner == QLatin1String("none"))
        return {QStringLiteral("tun"), QStringLiteral("打开 TUN"),
                QStringLiteral("没有 TUN 时只有认系统代理的程序走代理, WebRTC, QUIC 与 DNS 直连; 打开 TUN 后再开严格模式"),
                QStringLiteral("打开 TUN")};
    if (leak && r.tunOwner == QLatin1String("foreign"))
        return {QStringLiteral("advice"), QStringLiteral("TUN 由 %1 管理").arg(r.foreignTun.join(QStringLiteral(", "))),
                QStringLiteral("在它的设置里打开 strict-route 与 DNS 劫持, 或让 hx-pxy 当桌面代理后打开严格模式"), {}};
    if (r.proxySkipped)
        return {QStringLiteral("proxy"), QStringLiteral("经代理的出口还没测"),
                QStringLiteral("诊断入口没开; 打开它会应用一次配置, 之后检测都能测到 TCP 与 UDP 的代理出口"),
                QStringLiteral("打开诊断入口并检测")};
    const LeakCheck::Finding *tz = worst(r, {"timezone"});
    if (tz && tz->severity == QLatin1String("warn"))
        return {QStringLiteral("advice"), QStringLiteral("时区与出口地区不符"),
                QStringLiteral("网站能从浏览器读到时区: 把系统时区改成出口 %1 的时区, 或在浏览器里覆盖").arg(r.proxy.location), {}};
    return {QStringLiteral("none"), {}, {}, {}};
}

QVariantList toVariant(const QList<Check> &checks) {
    QVariantList out;
    for (const auto &c : checks) {
        QVariantList facts;
        for (const auto &f : c.facts) facts << QVariantMap{{"label", f.label}, {"value", f.value}, {"tone", f.tone}};
        out << QVariantMap{{"id", c.id},         {"title", c.title},   {"iconName", c.icon}, {"tone", c.tone},
                           {"status", c.status}, {"detail", c.detail}, {"facts", facts}};
    }
    return out;
}

QVariantList toVariant(const QList<Chain> &chains) {
    QVariantList out;
    for (const auto &c : chains) {
        QVariantList hops;
        for (const auto &h : c.hops)
            hops << QVariantMap{{"name", h.name}, {"label", h.label}, {"tone", h.tone}, {"iconName", h.icon}, {"note", h.note}};
        out << QVariantMap{{"id", c.id}, {"name", c.name}, {"tone", c.tone}, {"hops", hops}};
    }
    return out;
}

QVariantMap toVariant(const Fix &fix) {
    return {{"kind", fix.kind}, {"title", fix.title}, {"text", fix.text}, {"action", fix.action}};
}

}  // namespace leakview

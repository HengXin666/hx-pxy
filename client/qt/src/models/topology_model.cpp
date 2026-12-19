#include "models/topology_model.h"

#include <QAbstractItemModel>

#include "core/client_status.h"
#include "models/connection_model.h"
#include "models/group_model.h"

namespace {
constexpr int kTickMs = 1000;

/**
 * 客户端拓扑页在 C++ 里按 1 Hz 聚合连接, 入口取 Mihomo 的入站元数据
 * .agents/notes/implemented/feature/2026-12-19-client-topology.md
 */
QString protoName(const QString &type) {
    static const QHash<QString, QString> names{
        {"vless", "VLESS"},   {"vmess", "VMess"},         {"trojan", "Trojan"}, {"ss", "SS"},
        {"ssr", "SSR"},       {"hysteria", "Hysteria"},   {"hysteria2", "Hy2"}, {"tuic", "TUIC"},
        {"wireguard", "WG"},  {"http", "HTTP"},           {"socks5", "SOCKS5"}, {"anytls", "AnyTLS"},
        {"ssh", "SSH"},       {"snell", "Snell"},
    };
    return names.value(type.toLower(), type);
}

QString groupType(const QString &type) {
    static const QHash<QString, QString> names{
        {"select", "手动"}, {"url-test", "自动"}, {"fallback", "故障转移"}, {"load-balance", "负载均衡"}, {"relay", "链式"},
    };
    return names.value(type.toLower(), type);
}

struct NodeOut {
    QString label, sublabel, icon, tone;
    int column = 0;
};
}  // namespace

TopologyModel::TopologyModel(QObject *parent) : QObject(parent) {
    m_timer.setInterval(kTickMs);
    connect(&m_timer, &QTimer::timeout, this, &TopologyModel::tick);
}

void TopologyModel::watch(QObject *obj) {
    auto *model = qobject_cast<QAbstractItemModel *>(obj);
    if (!model) return;
    const bool isSource = obj == m_source.data();
    auto dirty = [this, isSource] { isSource ? markDirty() : markContextDirty(); };
    connect(model, &QAbstractItemModel::dataChanged, this, dirty);
    connect(model, &QAbstractItemModel::rowsInserted, this, dirty);
    connect(model, &QAbstractItemModel::rowsRemoved, this, dirty);
    connect(model, &QAbstractItemModel::modelReset, this, dirty);
}

void TopologyModel::setSource(ConnectionModel *m) {
    if (m_source == m) return;
    if (m_source) disconnect(m_source, nullptr, this, nullptr);
    m_source = m;
    watch(m);
    markDirty();
    emit sourceChanged();
}

void TopologyModel::setGroups(GroupModel *m) {
    if (m_groups == m) return;
    if (m_groups) disconnect(m_groups, nullptr, this, nullptr);
    m_groups = m;
    watch(m);
    markContextDirty();
    emit sourceChanged();
}

void TopologyModel::setStatus(ClientStatus *s) {
    if (m_status == s) return;
    if (m_status) disconnect(m_status, nullptr, this, nullptr);
    m_status = s;
    if (s) connect(s, &ClientStatus::changed, this, &TopologyModel::markContextDirty);
    markContextDirty();
    emit sourceChanged();
}

QString TopologyModel::metric() const {
    return m_metric == Metric::Count ? QStringLiteral("count") : m_metric == Metric::Total ? QStringLiteral("total")
                                                                                            : QStringLiteral("rate");
}

void TopologyModel::setMetric(const QString &m) {
    const Metric next = m == QLatin1String("count") ? Metric::Count : m == QLatin1String("total") ? Metric::Total : Metric::Rate;
    if (next == m_metric) return;
    m_metric = next;
    emit metricChanged();
    markDirty();
    if (m_active) rebuild();  // a switch shows at once, not on the next tick
}

void TopologyModel::setActive(bool on) {
    if (m_active == on) return;
    m_active = on;
    if (on) {
        if (m_dirty) rebuild();
        m_timer.start();
    } else {
        m_timer.stop();
    }
    emit activeChanged();
}

void TopologyModel::markDirty() { m_dirty = true; }

void TopologyModel::markContextDirty() {
    m_contextDirty = true;
    m_dirty = true;
}

void TopologyModel::tick() {
    if (m_dirty) rebuild();
}

TopologyModel::Context TopologyModel::context() {
    if (!m_contextDirty) return m_ctx;
    m_contextDirty = false;
    Context ctx;
    if (m_status) {
        const auto &s = m_status->value();
        ctx.ports = {s.mixedPort, s.socksPort, s.httpPort, s.sharedInboundPort, s.entryPort, s.systemProxyEnabled};
    }
    if (m_groups) {
        for (const auto &g : m_groups->all()) {
            ctx.groups.insert(g.name, {g.type, g.now});
            for (const auto &n : g.all) ctx.nodeTypes.insert(n.name, n.type);
        }
    }
    m_ctx = ctx;
    return m_ctx;
}

void TopologyModel::rebuild() {
    m_dirty = false;
    Graph next = m_source ? aggregate(*m_source, context(), m_metric) : Graph{};
    if (next.nodes == m_graph.nodes && next.links == m_graph.links) return;
    m_graph = std::move(next);
    emit graphChanged();
}

QString TopologyModel::ruleType(const QString &type) {
    static const QHash<QString, QString> names{
        {"RuleSet", "RULE-SET"},          {"DomainSuffix", "DOMAIN-SUFFIX"}, {"Domain", "DOMAIN"},
        {"DomainKeyword", "DOMAIN-KEYWORD"}, {"DomainRegex", "DOMAIN-REGEX"}, {"GeoIP", "GEOIP"},
        {"GeoSite", "GEOSITE"},           {"IPCIDR", "IP-CIDR"},           {"IPCIDR6", "IP-CIDR6"},
        {"SrcIPCIDR", "SRC-IP-CIDR"},     {"IPASN", "IP-ASN"},             {"SrcIPASN", "SRC-IP-ASN"},
        {"ProcessName", "PROCESS-NAME"},  {"ProcessPath", "PROCESS-PATH"}, {"DstPort", "DST-PORT"},
        {"SrcPort", "SRC-PORT"},          {"InPort", "IN-PORT"},           {"InType", "IN-TYPE"},
        {"InName", "IN-NAME"},            {"Network", "NETWORK"},          {"Match", "MATCH"},
        {"Logic", "LOGIC"},               {"And", "AND"},                  {"Or", "OR"},
        {"Not", "NOT"},                   {"SubRules", "SUB-RULE"},
    };
    if (type.isEmpty()) return QStringLiteral("MATCH");
    return names.value(type, type.toUpper());
}

TopologyModel::Inbound TopologyModel::inboundOf(const api::Connection &c, const Ports &p) {
    const QString raw = !c.inbound.isEmpty() ? c.inbound : c.inboundType;
    if (c.inboundType.compare(QLatin1String("Tun"), Qt::CaseInsensitive) == 0 ||
        c.inbound.contains(QLatin1String("TUN"), Qt::CaseInsensitive))
        return {QStringLiteral("tun"), QStringLiteral("TUN"), QString(), QStringLiteral("network"), QStringLiteral("info"), raw};
    const int port = c.inboundPort;
    const QString at = QStringLiteral(":%1").arg(port);
    if (port > 0 && port == p.mixed) {
        // the system proxy points at the mixed port, so with it on that is where desktop traffic comes from
        if (p.systemProxy)
            return {QStringLiteral("mixed"), QStringLiteral("系统代理"), at,
                    QStringLiteral("monitor"), QStringLiteral("brand"), raw};
        return {QStringLiteral("mixed"), QStringLiteral("混合端口"), at, QStringLiteral("plug"), QStringLiteral("brand"), raw};
    }
    if (port > 0 && port == p.socks)
        return {QStringLiteral("socks"), QStringLiteral("SOCKS5"), at, QStringLiteral("plug"), QStringLiteral("warning"), raw};
    if (port > 0 && port == p.http)
        return {QStringLiteral("http"), QStringLiteral("HTTP"), at, QStringLiteral("plug"), QStringLiteral("warning"), raw};
    if (port > 0 && port == p.shared)
        return {QStringLiteral("shared"), QStringLiteral("共享入口"), at, QStringLiteral("users"), QStringLiteral("success"), raw};
    if (port > 0 && port == p.entry)
        return {QStringLiteral("entry"), QStringLiteral("统一入口"), at, QStringLiteral("inbox"), QStringLiteral("success"), raw};
    if (!raw.isEmpty())
        return {QStringLiteral("in:") + raw, raw, port > 0 ? at : c.inboundType, QStringLiteral("plug"), QString(), raw};
    // an older daemon sends no inbound: the process is the next best answer to "where from"
    if (!c.process.isEmpty())
        return {QStringLiteral("proc:") + c.process, c.process, QStringLiteral("进程"), QStringLiteral("terminal"), QString(),
                c.process};
    return {QStringLiteral("unknown"), QStringLiteral("未知来源"), QString(), QStringLiteral("circle-question-mark"),
            QStringLiteral("neutral"), QString()};
}

TopologyModel::Graph TopologyModel::aggregate(const ConnectionModel &rows, const Context &ctx, Metric metric) {
    Graph g;
    QHash<QString, NodeOut> nodes;
    QStringList order;  // first-seen order, so equal input gives equal output
    QHash<QString, double> links;
    QStringList linkOrder;
    auto node = [&](const QString &id, NodeOut n, const QString &filter) {
        if (nodes.contains(id)) return;
        nodes.insert(id, std::move(n));
        order << id;
        if (!filter.isEmpty()) g.filters.insert(id, filter);
    };
    auto link = [&](const QString &s, const QString &t, double v) {
        const QString k = s + QLatin1Char('\n') + t;  // ids never hold a newline
        auto it = links.find(k);
        if (it == links.end()) {
            links.insert(k, v);
            linkOrder << k;
        } else {
            *it += v;
        }
    };

    for (int i = 0, n = rows.count(); i < n; ++i) {
        const auto &c = rows.at(i);
        const double v = metric == Metric::Rate    ? double(c.upSpeed + c.downSpeed)
                         : metric == Metric::Count ? 1.0
                                                   : double(c.upload + c.download);
        if (v <= 0) continue;  // idle at this rate: no ribbon to draw
        g.total += v;
        ++g.connections;

        const Inbound in = inboundOf(c, ctx.ports);
        const QString inId = QStringLiteral("in:") + in.key;
        node(inId, {in.label, in.sublabel, in.icon, in.tone, 0}, in.filter);

        const QString type = ruleType(c.rule);
        const QString ruleId = QStringLiteral("rule:") + type + QLatin1Char(' ') + c.rulePayload;
        // the payload names it ("openai", "google.com"); a short geo code reads better with its type ("GEOIP CN")
        const bool match = type == QLatin1String("MATCH");
        const bool geo = type.startsWith(QLatin1String("GEO")) && c.rulePayload.size() <= 8;
        const QString ruleLabel = c.rulePayload.isEmpty() || geo ? (type + QLatin1Char(' ') + c.rulePayload).trimmed() : c.rulePayload;
        const QString ruleSub = match ? QStringLiteral("兜底") : geo || c.rulePayload.isEmpty() ? QString() : type;
        node(ruleId,
             {ruleLabel, ruleSub,
              match ? QStringLiteral("funnel") : geo ? QStringLiteral("globe") : QStringLiteral("list"), QString(), 1},
             c.rulePayload.isEmpty() ? (match ? QString() : type) : c.rulePayload);
        link(inId, ruleId, v);

        // chains: final hop first, the policy the rule named last
        const QString exit = c.chains.isEmpty() ? QStringLiteral("DIRECT") : c.chains.first();
        const QString cls = ConnectionModel::chainClass(c.chains);
        const QString outId = QStringLiteral("out:") + exit;
        if (cls == QLatin1String("direct"))
            node(outId, {exit, QStringLiteral("直连"), QStringLiteral("arrow-up-right"), QStringLiteral("success"), 3}, exit);
        else if (cls == QLatin1String("reject"))
            node(outId, {exit, QStringLiteral("拦截"), QStringLiteral("circle-x"), QStringLiteral("danger"), 3}, exit);
        else
            node(outId, {exit, protoName(ctx.nodeTypes.value(exit)), QString(), QString(), 3}, exit);

        if (c.chains.size() > 1) {
            const QString group = c.chains.last();
            const QString groupId = QStringLiteral("grp:") + group;
            const auto info = ctx.groups.value(group);
            const QString sub = info.type.isEmpty() ? QString()
                                : info.now.isEmpty() ? groupType(info.type)
                                                     : groupType(info.type) + QStringLiteral(" · ") + info.now;
            node(groupId, {group, sub, QStringLiteral("layers"), QString(), 2}, group);
            link(ruleId, groupId, v);
            link(groupId, outId, v);
        } else {
            link(ruleId, outId, v);
        }
    }

    g.nodes.reserve(order.size());
    for (const auto &id : order) {
        const auto &n = nodes[id];
        QVariantMap m{{"id", id}, {"column", n.column}, {"label", n.label}};
        if (!n.sublabel.isEmpty()) m.insert(QStringLiteral("sublabel"), n.sublabel);
        if (!n.icon.isEmpty()) m.insert(QStringLiteral("icon"), n.icon);
        if (!n.tone.isEmpty()) m.insert(QStringLiteral("tone"), n.tone);
        g.nodes << m;
    }
    g.links.reserve(linkOrder.size());
    for (const auto &k : linkOrder) {
        const int sep = k.indexOf(QLatin1Char('\n'));
        g.links << QVariantMap{{"source", k.left(sep)}, {"target", k.mid(sep + 1)}, {"value", links.value(k)}};
    }
    return g;
}

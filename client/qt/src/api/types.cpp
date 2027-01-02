#include "api/types.h"

#include <QJsonArray>
#include <QJsonDocument>

namespace api {

namespace {

QStringList strings(const QJsonValue &v) {
    QStringList out;
    const auto arr = v.toArray();
    out.reserve(arr.size());
    for (const auto &e : arr) out << e.toString();
    return out;
}

QDateTime parseTime(const QJsonValue &v) {
    const QString s = v.toString();
    if (s.isEmpty()) return {};
    return QDateTime::fromString(s, Qt::ISODateWithMs);
}

qint64 i64(const QJsonValue &v) { return static_cast<qint64>(v.toDouble()); }

}  // namespace

Status Status::fromJson(const QJsonObject &o) {
    Status s;
    s.revision = static_cast<quint64>(o.value("revision").toDouble());
    s.mode = o.value("mode").toString();
    const auto tun = o.value("tun").toObject();
    s.tunEnabled = tun.value("enabled").toBool();
    s.tunAvailable = tun.value("available").toBool();
    s.tunReason = tun.value("reason").toString();
    s.tunBypassReason = tun.value("bypassReason").toString();  // absent on older daemons
    // older daemons send neither fact: read the switch as the fact, as they did
    s.tunActive = tun.value("active").toBool(s.tunEnabled);
    s.tunActiveReason = tun.value("activeReason").toString();
    const auto sp = o.value("systemProxy").toObject();
    s.systemProxyEnabled = sp.value("enabled").toBool();
    s.systemProxyApplied = sp.value("applied").toBool(s.systemProxyEnabled);
    s.desktop = sp.value("desktop").toString();
    s.bypass = strings(sp.value("bypass"));
    const auto ports = o.value("ports").toObject();
    s.mixedPort = ports.value("mixed").toInt();
    s.socksPort = ports.value("socks").toInt();
    s.httpPort = ports.value("http").toInt();
    s.sharedInboundPort = ports.value("sharedInbound").toInt();
    s.entryPort = ports.value("entry").toInt();
    s.activeProfile = o.value("activeProfile").toString();
    const auto dp = o.value("dataplane").toObject();
    s.dataplaneRunning = dp.value("running").toBool();
    s.dataplaneVersion = dp.value("version").toString();
    s.lastApplyError = dp.value("lastApplyError").toString();
    s.foreignTun = strings(o.value("foreignTun"));
    s.closeOnSwitch = o.value("closeOnSwitch").toBool(true);  // older daemons always kept them
    s.switchClose = o.value("switchClose").toString();
    s.switchCloseModes = !s.switchClose.isEmpty();
    if (!s.switchCloseModes) s.switchClose = s.closeOnSwitch ? QStringLiteral("smart") : QStringLiteral("off");
    s.blockPCDN = o.value("blockPCDN").toBool(false);         // older daemons had no block
    const auto role = o.value("role").toObject();
    s.role = role.value("current").toString();
    s.roleSummary = role.value("summary").toString();
    s.roleTakeover = strings(role.value("takeover"));
    s.modeNotice = o.value("modeNotice").toString();
    s.valid = o.contains("mode");
    return s;
}

QJsonObject Status::switchCloseBody(const QString &mode) const {
    if (switchCloseModes) return QJsonObject{{"mode", mode}};
    return QJsonObject{{"enabled", mode != QLatin1String("off")}};
}

DaemonInfo DaemonInfo::fromJson(const QJsonObject &o) {
    DaemonInfo d;
    d.version = o.value("version").toString();
    d.apiLevel = qMax(1, o.value("api_level").toInt(1));
    d.features = strings(o.value("features"));
    d.capabilities = strings(o.value("capabilities"));
    const auto schema = o.value("schema").toObject();
    d.schemaNewer = o.value("schema_newer").toBool() ||
                    (schema.value("supported").toInt() > 0 && schema.value("version").toInt() > schema.value("supported").toInt());
    d.valid = o.contains("application") || o.contains("version");
    return d;
}

Profile Profile::fromJson(const QJsonObject &o) {
    Profile p;
    p.id = o.value("id").toString();
    p.name = o.value("name").toString();
    p.type = o.value("type").toString();
    p.urlMasked = o.value("urlMasked").toString();
    p.lastError = o.value("lastError").toString();
    p.updatedAt = parseTime(o.value("updatedAt"));
    p.autoUpdateMinutes = o.value("autoUpdateMinutes").toInt();
    if (o.value("usage").isObject()) {
        const auto u = o.value("usage").toObject();
        p.usage.present = true;
        p.usage.upload = i64(u.value("upload"));
        p.usage.download = i64(u.value("download"));
        p.usage.total = i64(u.value("total"));
        p.usage.expire = parseTime(u.value("expire"));
    }
    return p;
}

ProfileList ProfileList::fromJson(const QJsonObject &o) {
    ProfileList l;
    l.active = o.value("active").toString();
    for (const auto &v : o.value("items").toArray()) l.items << Profile::fromJson(v.toObject());
    return l;
}

ProxyNode ProxyNode::fromJson(const QJsonObject &o) {
    ProxyNode n;
    n.name = o.value("name").toString();
    n.type = o.value("type").toString();
    n.udp = o.value("udp").toBool();
    n.delay = o.value("delay").toInt();
    n.alive = o.value("alive").toBool();
    n.origin = o.value("origin").toString();
    n.region = o.value("region").toString();
    n.placeholder = o.value("placeholder").toBool();
    return n;
}

Group Group::fromJson(const QJsonObject &o) {
    Group g;
    g.name = o.value("name").toString();
    g.type = o.value("type").toString();
    g.now = o.value("now").toString();
    g.icon = o.value("icon").toString();
    g.hidden = o.value("hidden").toBool();
    g.userHidden = o.value("userHidden").toBool();
    const auto all = o.value("all").toArray();
    g.all.reserve(all.size());
    for (const auto &v : all) g.all << ProxyNode::fromJson(v.toObject());
    return g;
}

QList<Group> groupsFromJson(const QJsonArray &a) {
    QList<Group> out;
    out.reserve(a.size());
    for (const auto &v : a) out << Group::fromJson(v.toObject());
    return out;
}

Connection Connection::fromJson(const QJsonObject &o) {
    Connection c;
    c.id = o.value("id").toString();
    c.host = o.value("host").toString();
    c.destination = o.value("destination").toString();
    c.network = o.value("network").toString();
    c.process = o.value("process").toString();
    c.rule = o.value("rule").toString();
    c.rulePayload = o.value("rulePayload").toString();
    c.chains = strings(o.value("chains"));
    c.inbound = o.value("inbound").toString();
    c.inboundType = o.value("inboundType").toString();
    c.inboundPort = o.value("inboundPort").toInt();
    c.source = o.value("source").toString();
    c.upload = i64(o.value("upload"));
    c.download = i64(o.value("download"));
    c.upSpeed = i64(o.value("upSpeed"));
    c.downSpeed = i64(o.value("downSpeed"));
    c.start = parseTime(o.value("start"));
    return c;
}

ConnectionsSnapshot ConnectionsSnapshot::fromJson(const QJsonObject &o) {
    ConnectionsSnapshot s;
    s.uploadTotal = i64(o.value("uploadTotal"));
    s.downloadTotal = i64(o.value("downloadTotal"));
    const auto items = o.value("items").toArray();
    s.items.reserve(items.size());
    for (const auto &v : items) s.items << Connection::fromJson(v.toObject());
    return s;
}

ConnectionsSnapshot parseConnections(const QByteArray &json) {
    const auto doc = QJsonDocument::fromJson(json);
    return ConnectionsSnapshot::fromJson(doc.object());
}

Rule Rule::fromJson(const QJsonObject &o) {
    return {o.value("type").toString(), o.value("payload").toString(), o.value("proxy").toString(),
            o.value("source").toString()};
}

QList<Rule> rulesFromJson(const QJsonArray &a) {
    QList<Rule> out;
    out.reserve(a.size());
    for (const auto &v : a) out << Rule::fromJson(v.toObject());
    return out;
}

LogEntry LogEntry::fromJson(const QJsonObject &o) {
    LogEntry e;
    e.time = parseTime(o.value("time"));
    if (!e.time.isValid()) e.time = QDateTime::currentDateTime();
    e.level = o.value("level").toString();
    e.source = o.value("source").toString();
    e.message = o.value("message").toString();
    return e;
}

Traffic Traffic::fromJson(const QJsonObject &o) {
    Traffic t;
    t.up = i64(o.value("up"));
    t.down = i64(o.value("down"));
    const auto rate = [](const QJsonValue &v) { return Rate{i64(v.toObject().value("up")), i64(v.toObject().value("down"))}; };
    t.hasSplit = o.contains("direct") && o.contains("proxy");
    t.direct = rate(o.value("direct"));
    t.proxy = rate(o.value("proxy"));
    t.reject = rate(o.value("reject"));
    for (const auto &v : o.value("top").toArray()) {
        const auto e = v.toObject();
        t.top << TrafficEntry{e.value("node").toString(), e.value("group").toString(), e.value("class").toString(),
                              i64(e.value("up")), i64(e.value("down"))};
    }
    return t;
}

ImportSummary ImportSummary::fromJson(const QJsonObject &o) {
    ImportSummary s;
    s.profiles = o.value("profiles").toInt();
    s.enhancements = o.value("enhancements").toInt();
    s.active = o.value("active").toString();
    s.skipped = strings(o.value("skipped"));
    return s;
}

QHash<QString, int> delaysFromJson(const QJsonObject &o) {
    QHash<QString, int> out;
    for (auto it = o.begin(); it != o.end(); ++it) out.insert(it.key(), it.value().toInt());
    return out;
}

}  // namespace api

// Typed views of the hx-pxy client API payloads (docs/CLIENT_API.md §3, §4).
// Parsing lives here and nowhere else: QML never sees raw JSON.
#pragma once

#include <QDateTime>
#include <QHash>
#include <QJsonArray>
#include <QJsonObject>
#include <QList>
#include <QString>
#include <QStringList>

namespace api {

struct Status {
    quint64 revision = 0;
    QString mode;  // rule | global | direct
    bool tunEnabled = false;
    bool tunAvailable = false;
    QString tunReason;  // no_capability | foreign_tun
    QString tunBypassReason;  // no_capability: hx-pxyd lacks CAP_NET_ADMIN, the bypass ip rules are not in place
    // tun.active / tun.activeReason: the TUN device is really up (dataplane_not_running | withheld | device_down)
    bool tunActive = false;
    QString tunActiveReason;
    bool systemProxyEnabled = false;
    bool systemProxyApplied = false;  // systemProxy.applied: the desktop reads back our mixed port
    QString desktop;  // kde | gnome | env
    QStringList bypass;
    int mixedPort = 0, socksPort = 0, httpPort = 0, sharedInboundPort = 0, entryPort = 0;
    QString activeProfile;
    bool dataplaneRunning = false;
    QString dataplaneVersion;
    QString lastApplyError;
    QStringList foreignTun;
    bool closeOnSwitch = true;  // switching a group's member closes its old connections (CLIENT_API §3.1)
    // smart | all | off (CLIENT_API §3.1, #261); a daemon before the modes sends only closeOnSwitch, read as smart / off
    QString switchClose = QStringLiteral("smart");
    bool switchCloseModes = false;  // the daemon reported switchClose, so PUT /close-on-switch takes {"mode"}
    bool blockPCDN = true;      // the built-in PCDN / P2P list is rejected (CLIENT_API §3.1)
    // service | desktop (CLIENT.md §18); empty from a daemon before roles, which is the desktop proxy
    QString role, roleSummary;
    QStringList roleTakeover;  // what a switch to the desktop proxy takes over (verge_gui, tun, ...)
    QString modeNotice;  // left_global: hx-pxyd moved a global mode nobody chose back to rule (CLIENT_API §3.1)
    bool valid = false;

    static Status fromJson(const QJsonObject &o);
    // the body of PUT /close-on-switch for a mode: {"mode"}, or {"enabled"} to a daemon before the modes
    QJsonObject switchCloseBody(const QString &mode) const;
    bool operator==(const Status &) const = default;
};

struct Usage {
    qint64 upload = 0, download = 0, total = 0;
    QDateTime expire;
    bool present = false;
    bool operator==(const Usage &) const = default;
};

struct Profile {
    QString id, name, type, urlMasked, lastError;
    QDateTime updatedAt;
    int autoUpdateMinutes = 0;
    Usage usage;

    static Profile fromJson(const QJsonObject &o);
    bool operator==(const Profile &) const = default;
};

struct ProfileList {
    QString active;
    QList<Profile> items;
    static ProfileList fromJson(const QJsonObject &o);
};

struct ProxyNode {
    QString name, type;
    bool udp = false;
    int delay = 0;  // ms; 0 = timeout or untested
    bool alive = false;
    // builtin | group | egress | proxy, the ISO region the name reads as, and a subscription's info entry
    // (CLIENT_API §3.3); empty / false from an older daemon
    QString origin, region;
    bool placeholder = false;

    static ProxyNode fromJson(const QJsonObject &o);
    bool operator==(const ProxyNode &) const = default;
};

struct Group {
    QString name, type, now, icon;
    bool hidden = false;      // the config's own `hidden: true`
    bool userHidden = false;  // hidden on the 代理 page for this profile (CLIENT_API §3.3.1)
    QList<ProxyNode> all;

    static Group fromJson(const QJsonObject &o);
    bool operator==(const Group &) const = default;
};

QList<Group> groupsFromJson(const QJsonArray &a);

struct Connection {
    QString id, host, destination, network, process, rule, rulePayload;
    QStringList chains;
    // where it entered Mihomo (CLIENT_API §3.4): listener name ("DEFAULT-MIXED"), Mihomo's inbound type ("Tun",
    // "HTTP", "Socks5") and port; empty / 0 from an older daemon
    QString inbound, inboundType;
    int inboundPort = 0;
    QString source;  // host:port the connection came from, empty when unknown
    qint64 upload = 0, download = 0, upSpeed = 0, downSpeed = 0;
    QDateTime start;

    static Connection fromJson(const QJsonObject &o);
    bool operator==(const Connection &) const = default;
};

struct ConnectionsSnapshot {
    qint64 uploadTotal = 0, downloadTotal = 0;
    QList<Connection> items;
    static ConnectionsSnapshot fromJson(const QJsonObject &o);
};

// Parses a whole `connections` payload (event data or GET body); returns an empty snapshot on bad JSON.
ConnectionsSnapshot parseConnections(const QByteArray &json);

struct Rule {
    QString type, payload, proxy, source;
    static Rule fromJson(const QJsonObject &o);
};

QList<Rule> rulesFromJson(const QJsonArray &a);

struct LogEntry {
    QDateTime time;
    QString level, source, message;
    static LogEntry fromJson(const QJsonObject &o);
};

// GET /traffic and the `traffic` event (CLIENT_API §3.4.1): totals plus the split by final hop.
struct Rate {
    qint64 up = 0, down = 0;
    qint64 sum() const { return up + down; }
};
struct TrafficEntry {
    QString node, group, cls;  // cls: direct | proxy | reject
    qint64 up = 0, down = 0;
};
struct Traffic {
    qint64 up = 0, down = 0;
    Rate direct, proxy, reject;
    bool hasSplit = false;  // older daemons send only up/down
    QList<TrafficEntry> top;
    static Traffic fromJson(const QJsonObject &o);
};

struct ImportSummary {
    int profiles = 0, enhancements = 0;
    QString active;
    QStringList skipped;
    static ImportSummary fromJson(const QJsonObject &o);
};

// GET /api/v1/system/info (CLIENT_API §1.1): what the daemon is, for the 设置 page and the version banners.
struct DaemonInfo {
    QString version;       // as the daemon says it ("client-v0.3.16", "dev")
    int apiLevel = 1;      // 1: a daemon from before api_level
    QStringList features, capabilities;
    bool schemaNewer = false; // its database is newer than it: writes answer schema_newer (read-only)
    bool valid = false;
    static DaemonInfo fromJson(const QJsonObject &o);
    bool operator==(const DaemonInfo &) const = default;
};

// Result of POST /groups/{name}/delay: node name -> ms (0 = timeout).
QHash<QString, int> delaysFromJson(const QJsonObject &o);

}  // namespace api

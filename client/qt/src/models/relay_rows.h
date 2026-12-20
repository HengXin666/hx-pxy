// 中转 / 入口 page rows (docs/CLIENT_UNIFY.md §7): proxy services (/api/v1/listeners), the shared inbound of
// /api/v1/settings, and the unified entry's tenants and slots (/api/v1/entry/*) -> the QVariantMap rows
// KeyedRowModel shows, plus the request bodies and the copied strings. Pure functions, testable without a daemon.
#pragma once

#include <QHash>
#include <QJsonArray>
#include <QJsonObject>
#include <QUrl>
#include <QVariantMap>

namespace relayrows {

using Names = QHash<QString, QString>;  // id -> display name

bool isLoopback(const QString &address);
// "host:port" with an IPv6 host bracketed
QString hostPort(const QString &host, int port);

// GET /api/v1/listeners item -> id, name, kind, kindText, target (group or pinned node), address, lan, lanNote
// (why the LAN switch is locked, empty when it is not), auth, shared, dockerFor, hasShare, enabled.
// `groups` and `nodes` map ids to names; `sharedBind` is shared_inbound.mixed_bind_address (members bind there).
QVariantMap serviceRow(const QJsonObject &l, const Names &groups, const Names &nodes, const QString &sharedBind);
// Rows the page lists: every listener but the shared-inbound carrier (it holds no credential and no group).
bool listed(const QJsonObject &l);

// Why `lan` cannot be set on this listener, or empty when the PUT may go out.
QString lanRefusal(const QJsonObject &l, bool lan);
// The PUT /api/v1/listeners/{id} body that only moves the bind address (0.0.0.0 or 127.0.0.1). Auth is omitted, so
// the daemon keeps the stored credential; the node pin and the shared-inbound membership are carried through.
QJsonObject bindBody(const QJsonObject &l, bool lan);
// The risk line the confirm dialog shows before opening `address` to the LAN.
QString lanRisk(const QString &address, bool auth);

// The first line of a /sub/<token>?format=uri export whose scheme fits `kind` (http / socks), or an empty URL.
QUrl shareUri(const QString &exportText, const QString &kind);
// `export http_proxy=... https_proxy=... all_proxy=...` for a service dialled at `address` with the credentials of
// `uri` (may be empty for a service without auth). A SOCKS-only service gets all_proxy alone.
QString exportCommand(const QString &kind, const QString &address, const QUrl &uri);
// The local address to dial: a loopback or wildcard bind is reached on 127.0.0.1.
QString dialAddress(const QJsonObject &l, const QString &sharedBind, int sharedPort);

// GET /api/v1/listeners/{id}/docker-access -> the proxy URL a container uses (socks5h for SOCKS, else http), with
// the credentials of `uri`. Empty when the assessment is not ready.
QString dockerUrl(const QJsonObject &assessment, const QUrl &uri);
// What the page says about an assessment that is not ready: the plan to create an entry, or why it is blocked.
QString dockerText(const QJsonObject &assessment);

// shared_inbound of GET /api/v1/settings -> on, address, lan, wsPort
QVariantMap sharedState(const QJsonObject &settings);
// The whole settings document with only shared_inbound.mixed_bind_address changed: PUT /api/v1/settings takes the
// full document, so every other field goes back as it was read.
QJsonObject sharedBindBody(const QJsonObject &settings, bool lan);

// GET /api/v1/entry/tenants item -> id, name, poolsText, usageText, totalText, enabled, note
QVariantMap tenantRow(const QJsonObject &t);
// GET /api/v1/entry/slots nodes[] / residential[] item -> id (tenant/slot), tenant, tenantName, slot, node,
// rebinds, expires
QVariantMap slotRow(const QJsonObject &s, const Names &tenants);
// Connection strings shown once after a tenant's secret is created or rotated.
QStringList tenantExamples(const QString &tenant, const QString &secret, const QString &listen, const QJsonArray &pools);

// The 新建 / 编辑租户 form of GET /api/v1/entry/tenants item `t` (empty: a new tenant on sub + subresi): id, version,
// name, note, quota (GB, empty = unlimited), pools (of resi / subresi / sub / direct), groups ("a, b" or "*").
// The secret is never part of it: the daemon returns it once on create and on rotate.
QVariantMap tenantForm(const QJsonObject &t = {});
// Why the form cannot be sent (the Web console's name pattern and pool rule), or empty.
QString tenantProblem(const QVariantMap &form);
// POST body for a new tenant; PUT body (version, pools, note, quota; the name is fixed) for an edit.
QJsonObject tenantBody(const QVariantMap &form);

}  // namespace relayrows

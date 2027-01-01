// 出口 page rows (docs/CLIENT_UNIFY.md §7 出口): server JSON -> the QVariantMap rows KeyedRowModel shows, and the
// request bodies the page sends. Pure functions, so the page's text and the bodies are testable without a daemon.
#pragma once

#include <QHash>
#include <QJsonArray>
#include <QJsonObject>
#include <QVariantMap>

#include "models/relay_usage.h"

namespace exitrows {

using Names = QHash<QString, QString>;  // id -> display name

// GET /api/v1/proxy-groups item -> id, name, type, typeText, strategy, strategyText, enabled, selectable,
// sourceText (what it draws from), chainText (串联: dialled through another group), parallelText (并联: member
// groups), checkText (how it tests members). Members are filled later by membersPatch().
QVariantMap groupRow(const QJsonObject &g, const Names &subscriptions, const Names &groups);
// GET /api/v1/proxy-groups/{id}/members -> members [{name, label}], memberCount, now, nowLabel. Members are Mihomo
// proxy names (hx-node-<fingerprint prefix>); `labels` maps them to node display names.
QVariantMap membersPatch(const QJsonObject &view, const Names &labels);
// GET /api/v1/nodes items -> hx-node-<fingerprint[:16]> -> display_name
Names nodeLabels(const QJsonArray &nodes);

QString strategyText(const QString &strategy);
QString typeText(const QString &type);
QStringList strategies();  // in the order the create dialog offers them

// The create form (name, strategy, subscriptionIds, groupIds, dialerId) -> POST /api/v1/proxy-groups body.
QJsonObject createBody(const QVariantMap &form);
// A listed group -> the PUT body that only changes `enabled`.
QJsonObject enabledBody(const QJsonObject &g, bool enabled);

// GET /api/v1/routing-rules rule_sets item -> id, name, enabled, priority, ruleCount, matchText, usedBy
QVariantMap aliasRow(const QJsonObject &set, const Names &groups);

// GET /api/v1/system/network/inspect interface -> id (name), name, kind, kindText, up, addresses, bound
QVariantMap interfaceRow(const QJsonObject &iface, const QString &bound);

// The 谁在用 line under a group (#245): the proxy services (listeners) pointing at `groupId`, shared-inbound
// aggregate rows skipped, and the programs the daemon saw dialing each since it started, "谁在用: curl · python3
// (经 claude 入口)". `usageKnown` false (a remote server, an older daemon) lists the entrances only.
// -> usersText, userCount (distinct programs over all its entrances, for the collapsed header)
QVariantMap usersPatch(const QString &groupId, const QJsonArray &listeners, const relayusage::Entries &usage, bool usageKnown);
// How a consumer reads: its executable name, else the path's file name, else "局域网 <ip>".
QString consumerLabel(const relayusage::Consumer &c);

// The name the page warns about before saving: a group or proxy of the active profile with this name.
// `profileNames` are every group and member name the data plane runs, `ownNames` the hx-pxy groups' own names.
bool clashesWithProfile(const QString &name, const QStringList &profileNames, const QStringList &ownNames);

}  // namespace exitrows

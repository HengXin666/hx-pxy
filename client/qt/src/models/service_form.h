// 中转 page, the proxy-service dialog (create and edit), as the Web console's 新建代理服务 / 动态编辑 forms: the
// service's shape (which knobs it has: web/src/lib/service-shape.ts), the node estimate of a rule source, the local
// checks, and the bodies of POST /api/v1/proxy-services and PUT /api/v1/proxy-services/{group_id}. Credentials are
// write-only: an edit form starts without them, and only "设置新凭据" sends a new pair (clear_auth drops it).
// Pure functions over QVariantMap forms, testable without a daemon.
#pragma once

#include <QHash>
#include <QJsonArray>
#include <QJsonObject>
#include <QStringList>
#include <QVariantMap>

namespace serviceform {

using Classes = QHash<QString, QString>;  // subscription id -> source_class (pool / subscription / residential)

// direct | pinned | manual | pool | residential | subscription | mixed (Web shapeForSelection)
QString shapeFor(const QStringList &subscriptionIds, const QStringList &nodeIds, bool direct, const Classes &classes);
// shape, label, detail, limit, regions, maxLatency (bool knobs) and strategies (the allowed ones, in order)
QVariantMap shapeInfo(const QString &shape);
// The shape of a form: pinned and residential sources by their mode, the rest by their selection.
QString formShape(const QVariantMap &form, const Classes &classes);
QString strategyText(const QString &strategy);
// Does a node's display name match a region (jp, hk, tw, sg, us, kr and their aliases)?
bool matchesRegion(const QString &name, const QString &region);
// How many nodes the form's source resolves to now (Web `estimated`): rule sources filter GET /nodes items by
// subscription, latency and region as far as the shape has those knobs, then cap at the limit.
int estimate(const QVariantMap &form, const QJsonArray &nodes, const Classes &classes);

// The create form. `shared` is settings.shared_inbound; username and password are fresh random values.
// Keys: id (empty), name, sourceMode (direct|rule|manual|pinned|residential), subscriptionIds, nodeIds, pinnedNode,
// channelGroupId, regions, limit, maxLatency, strategy, kind, bindAddress, authEnabled, username, password,
// publicHost, publicTls, wsPath, shared, sharedBind, mixedPort, wsPort, mixedPublicPort, wsPublicPort.
QVariantMap newForm(const QJsonObject &shared);
// The edit form of a listener and its group (no credentials). Adds: listenerVersion, groupVersion, pinned, pin,
// currentPin, listenerPort, publicPort, authConfigured, replaceAuth, clearAuth, enabled, groupNodeIds.
QVariantMap editForm(const QJsonObject &listener, const QJsonObject &group, const QJsonObject &shared);

bool isAdvanced(const QString &kind);  // vless / vmess / trojan: WebSocket behind the reverse proxy
int port(const QVariantMap &form);
int publicPort(const QVariantMap &form);
// The bind address the request carries (an edit derives it like the Web form does).
QString boundAddress(const QVariantMap &form);

// Why the form cannot be sent, or empty. `estimated` is estimate() (only a rule source uses it).
QString problem(const QVariantMap &form, const Classes &classes, int estimated);
QJsonObject createBody(const QVariantMap &form, const Classes &classes);
// `group` is the GET /proxy-groups item the form was opened from: fields the form does not edit go back as read.
QJsonObject updateBody(const QVariantMap &form, const QJsonObject &group, const Classes &classes);

}  // namespace serviceform

// 节点 · 住宅 tab rows: GET /api/v1/residential/{providers,channels} items -> QVariantMap rows for KeyedRowModel,
// with the same labels the Web console's 住宅代理 page uses.
#pragma once

#include <QHash>
#include <QJsonObject>
#include <QVariantMap>

namespace residential {

// id, name, vendor, protocol, rotationText, regionText, gatewayText, upstreamText, sessionText, enabled, version
QVariantMap providerRow(const QJsonObject &p, const QHash<QString, QString> &groupNames);
// id, name, providerText, modeText, regionText, endpointText, endpointWarn, sessionText, exitIp, rotateCount, version
QVariantMap channelRow(const QJsonObject &c);
// POST .../providers/{id}/test -> one line: 出口 IP and latency, or the error
QString testText(const QJsonObject &result);
// POST .../channels/{id}/rotate -> one line
QString rotateText(const QJsonObject &result);

QString rotationText(const QString &mode);

}  // namespace residential

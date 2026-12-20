// 节点 · 住宅 tab forms: the residential provider and channel dialogs (create and edit) as QVariantMap forms, the
// local checks the Web console's 住宅代理 page makes before it sends, and the POST / PUT bodies of
// /api/v1/residential/{providers,channels}. Secrets (gateway password, extraction / Worker / control-plane URLs, API
// proxy) are write-only: an edit form starts them empty and an empty field is left out, so the daemon keeps them.
// Pure functions, testable without a daemon.
#pragma once

#include <QJsonArray>
#include <QJsonObject>
#include <QStringList>
#include <QVariantMap>

namespace resform {

// "US, jp gb" -> ["US", "jp", "gb"]: split on commas and blanks, drop empties and repeats (Web parseRegionList)
QStringList regionList(const QString &text);

// The provider form: an empty `p` gives the new-provider defaults, else the edit form of GET .../providers item `p`
// (its secrets empty, with *Configured flags so the dialog can say "已配置, 留空保留").
// Keys: id, version, name, vendor, protocol, rotationMode, gatewayHost, gatewayPort, upstreamGroupId, apiProxyUrl,
// apiUrl, workerUrl, username, password, usernameTemplate, sessionTtl, maxSessions, expiryPolicy, regionMode,
// region, randomRegions, enabled, apiUrlConfigured, workerUrlConfigured, apiProxyConfigured, credentialsConfigured.
QVariantMap providerForm(const QJsonObject &p = {});
// The form after picking a preset of GET /residential/presets (vendor "custom" only changes the vendor).
QVariantMap applyPreset(const QVariantMap &form, const QJsonObject &preset, const QString &vendor);
// api-list, cf-worker and hx-cf-wspxy are fetched by the control plane: no gateway, no login, no template.
bool fetchMode(const QString &rotationMode);
// The protocols a provider of this rotation mode may use (cf-worker: the daemon's worker_protocols).
QStringList protocolChoices(const QString &rotationMode, const QStringList &workerProtocols);
// Why the form cannot be sent, or empty.
QString providerProblem(const QVariantMap &form);
// POST body when form.id is empty, else the PUT body (with version).
QJsonObject providerBody(const QVariantMap &form);

// The channel form: edit form of GET .../channels item `c`, or, with `c` empty, the new-channel defaults taking
// region defaults from `provider`. Keys: id, version, name, providerId, providerName, providerIds, mode, protocol,
// regionMode, region, randomRegions, publicHost, sessionCount, idleRelease, preallocate, enabled, wsKind.
QVariantMap channelForm(const QJsonObject &c, const QJsonObject &provider = {});
// The form after choosing another provider: its region defaults replace the form's (Web selectProvider).
QVariantMap withProvider(const QVariantMap &form, const QJsonObject &provider);
QString channelProblem(const QVariantMap &form);
QJsonObject channelBody(const QVariantMap &form);

}  // namespace resform

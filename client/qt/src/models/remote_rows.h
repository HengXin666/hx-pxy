// 服务器 page rows (docs/CLIENT_UNIFY.md §6.3, §7): GET /api/v1/remotes items -> the QVariantMap rows KeyedRowModel
// shows, the POST body of the add dialog, and the Chinese text of a test result. Pure functions, testable without a
// daemon. The API key only passes through createBody; no row carries it (the daemon returns api_key_masked).
#pragma once

#include <QJsonObject>
#include <QString>
#include <QStringList>
#include <QVariantMap>

namespace remoterows {

// GET /api/v1/remotes item -> id, name, transport, transportText, address, keyMasked, status (unknown | ok | error),
// statusText, version, dataplaneText, todayText, testedText, current, features (QStringList), publicBase.
QVariantMap row(const QJsonObject &remote, const QString &currentId);

// A test result ({ok, code, message, latency_ms, ...}) -> status and statusText.
QString status(const QJsonObject &test);
QString statusText(const QJsonObject &test);
// Failure code of a test (unreachable, unauthorized, version_skew, tls_error) -> what to do about it.
QString codeText(const QString &code, const QString &message);

// Where /sub/<token> of a remote is fetched without the daemon: its https URL, or empty for the ssh transport.
QString publicBase(const QJsonObject &remote);

// The add dialog's fields: name, transport (https | ssh), url, apiKey, host, port, user, identityFile, remotePort.
// Why the form cannot be sent, or empty.
QString formError(const QVariantMap &form);
// POST /api/v1/remotes body; empty optional fields are left out so the daemon applies its defaults.
QJsonObject createBody(const QVariantMap &form);

}  // namespace remoterows

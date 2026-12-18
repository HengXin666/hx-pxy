// Where the local bearer token lives (docs/CLIENT_API.md §1):
// HX_PXY_CLIENT_TOKEN_FILE > the file chosen in 设置 > ~/.local/share/hx-pxy/client-token > $HX_PXY_DATA_DIR/client-token
#pragma once

#include <QByteArray>
#include <QString>
#include <QStringList>

namespace api {

// Candidate paths in lookup order; empty entries are skipped.
QStringList tokenCandidates(const QString &settingsOverride);

// First candidate that exists, or the first candidate when none does (so the UI can say where it looked).
QString resolveTokenFile(const QString &settingsOverride);

// File content trimmed of whitespace; empty when unreadable.
QByteArray readToken(const QString &path);

// Base URL: HX_PXY_URL > settings > http://127.0.0.1:19090.
QString resolveBaseUrl(const QString &settingsOverride);

}  // namespace api

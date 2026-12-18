#include "api/token_source.h"

#include <QDir>
#include <QFile>
#include <QFileInfo>

namespace api {

QStringList tokenCandidates(const QString &settingsOverride) {
    QStringList out;
    const QString env = qEnvironmentVariable("HX_PXY_CLIENT_TOKEN_FILE");
    if (!env.isEmpty()) out << env;
    if (!settingsOverride.isEmpty()) out << settingsOverride;
    out << QDir::homePath() + "/.local/share/hx-pxy/client-token";
    const QString data = qEnvironmentVariable("HX_PXY_DATA_DIR");
    if (!data.isEmpty()) out << QDir(data).filePath("client-token");
    return out;
}

QString resolveTokenFile(const QString &settingsOverride) {
    const QStringList c = tokenCandidates(settingsOverride);
    for (const QString &p : c)
        if (QFileInfo(p).isReadable()) return p;
    return c.value(0);
}

QByteArray readToken(const QString &path) {
    QFile f(path);
    if (!f.open(QIODevice::ReadOnly)) return {};
    return f.read(4096).trimmed();
}

QString resolveBaseUrl(const QString &settingsOverride) {
    QString url = qEnvironmentVariable("HX_PXY_URL");
    if (url.isEmpty()) url = settingsOverride;
    if (url.isEmpty()) url = QStringLiteral("http://127.0.0.1:19090");
    while (url.endsWith('/')) url.chop(1);
    return url;
}

}  // namespace api

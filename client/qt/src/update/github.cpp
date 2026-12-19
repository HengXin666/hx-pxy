#include "update/github.h"

namespace hxpxy::update {

namespace {

const QString kLatest = QStringLiteral("/releases/latest");

} // namespace

bool isRateLimited(int httpStatus) {
    return httpStatus == 403 || httpStatus == 429;
}

QUrl webReleaseUrl(const QUrl &apiUrl) {
    QString path = apiUrl.path();
    // 本仓库查的是 Release 列表 (/releases), 网页上对应 releases/latest
    if (path.endsWith(QStringLiteral("/releases")))
        path += QStringLiteral("/latest");
    if (!path.startsWith(QStringLiteral("/repos/")) || !path.endsWith(kLatest))
        return {};
    QUrl web(apiUrl);
    web.setQuery(QString());
    web.setPath(path.mid(6));
    if (apiUrl.host() == QStringLiteral("api.github.com"))
        web.setHost(QStringLiteral("github.com"));
    return web;
}

QString tagFromReleaseUrl(const QUrl &url) {
    const QString path = url.path();
    const QString marker = QStringLiteral("/releases/tag/");
    const qsizetype at = path.lastIndexOf(marker);
    if (at < 0)
        return {};
    return path.mid(at + marker.size()).section(QLatin1Char('/'), 0, 0);
}

QUrl assetDownloadUrl(const QUrl &webUrl, const QString &tag, const QString &name) {
    QUrl url(webUrl);
    const QString path = webUrl.path();
    url.setPath(path.left(path.size() - kLatest.size()) + QStringLiteral("/releases/download/") + tag +
                QLatin1Char('/') + name);
    return url;
}

QByteArray githubToken() {
    const QByteArray token = qgetenv("GITHUB_TOKEN");
    return token.isEmpty() ? qgetenv("GH_TOKEN") : token;
}

} // namespace hxpxy::update

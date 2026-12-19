// GitHub Release 的地址换算: API 限流时改走网页地址; TO BE MOVED to HX-UI-Qt (copied from HXLoLi-Studio)
#pragma once

#include <QByteArray>
#include <QString>
#include <QUrl>

namespace hxpxy::update {

// 未带 token 的 API 每小时 60 次, 超了回 403 或 429
bool isRateLimited(int httpStatus);
// api.github.com/repos/<o>/<r>/releases[/latest] -> github.com/<o>/<r>/releases/latest; 其他主机只去掉 /repos; 不是
// /repos/ 开头返回空
QUrl webReleaseUrl(const QUrl &apiUrl);
// releases/latest 跳转后的 .../releases/tag/<tag> 里取 tag, 没有返回空
QString tagFromReleaseUrl(const QUrl &url);
// webReleaseUrl 的结果换成 .../releases/download/<tag>/<name>
QUrl assetDownloadUrl(const QUrl &webUrl, const QString &tag, const QString &name);
// 环境变量 GITHUB_TOKEN, 没有再看 GH_TOKEN
QByteArray githubToken();

} // namespace hxpxy::update

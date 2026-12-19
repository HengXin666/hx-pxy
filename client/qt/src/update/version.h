// Release 版本号与资产名; TO BE MOVED to HX-UI-Qt (shared updater), keep in sync with HXLoLi-Studio's copy.
#pragma once

#include <QByteArray>
#include <QHash>
#include <QString>
#include <QStringList>
#include <optional>

namespace hxpxy::update {

// 本仓库同时发服务端与客户端, 客户端的 Release 标签是 client-v<semver>
inline constexpr char kTagPrefix[] = "client-v";

struct Version {
    int major = 0, minor = 0, patch = 0;
    QStringList pre; // 1.2.3-rc.1 -> {"rc", "1"}
};

// "0.1.0", "client-v0.1.0", "v0.1.0" (后两者去掉前缀); 看不懂返回空
std::optional<Version> parseVersion(const QString &text);
// 只认 client-v 开头的标签; 别的 (服务端的 v1.2.3) 返回空
std::optional<Version> parseClientTag(const QString &tag);
QString versionString(const Version &v);
// semver 比较: a 比 b 新返回 true; 任一看不懂返回 false
bool isNewer(const QString &a, const QString &b);
// HX-Pxy-<version>-x86_64.AppImage
QString appImageAssetName(const QString &version);
// "<sha256>  <name>" 或 "<sha256> *<name>" 每行一条 -> name: 小写 hex
QHash<QString, QByteArray> parseSha256Sums(const QByteArray &text);

} // namespace hxpxy::update

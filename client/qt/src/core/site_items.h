// 测试 page items: what a site tile tests (name, URL, optional brand slug) and the built-in list.
// The list is stored as JSON in AppSettings (tests/items); no stored list means the defaults.
#pragma once

#include <QByteArray>
#include <QList>
#include <QString>

struct SiteItem {
    QString id;     // stable: the default's slug, or "c" + random for a custom item
    QString name;
    QString url;
    QString brand;  // HxBrands slug; empty = match from the name / host in QML
    bool operator==(const SiteItem &o) const = default;
};

namespace siteitems {
// Google, YouTube, GitHub, ChatGPT, Claude, Gemini, Netflix, Telegram, X, Cloudflare, Bilibili, Baidu, Apple,
// Microsoft, Steam, Spotify: small pages or generate_204-style endpoints where the site has one.
QList<SiteItem> defaults();
QByteArray toJson(const QList<SiteItem> &items);
// Items with an empty name or a URL that is not http(s) are dropped; ok is false when the JSON is not an array.
QList<SiteItem> fromJson(const QByteArray &json, bool *ok = nullptr);
bool validUrl(const QString &url);
QString newId();
}  // namespace siteitems

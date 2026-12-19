#include "core/site_items.h"

#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>
#include <QUrl>
#include <QUuid>

namespace siteitems {

QList<SiteItem> defaults() {
    return {
        {"google", "Google", "https://www.google.com/generate_204", "google"},
        {"youtube", "YouTube", "https://www.youtube.com/generate_204", "youtube"},
        {"github", "GitHub", "https://github.com", "github"},
        {"chatgpt", "ChatGPT", "https://chatgpt.com", "openai"},
        {"claude", "Claude", "https://claude.ai", "claude"},
        {"gemini", "Gemini", "https://gemini.google.com", "googlegemini"},
        {"netflix", "Netflix", "https://www.netflix.com/title/80018499", "netflix"},
        {"telegram", "Telegram", "https://web.telegram.org", "telegram"},
        {"x", "X", "https://x.com", "x"},
        {"cloudflare", "Cloudflare", "https://www.cloudflare.com/cdn-cgi/trace", "cloudflare"},
        {"bilibili", "Bilibili", "https://www.bilibili.com", "bilibili"},
        {"baidu", "百度", "https://www.baidu.com", "baidu"},
        {"apple", "Apple", "https://www.apple.com/library/test/success.html", "apple"},
        {"microsoft", "Microsoft", "https://www.microsoft.com", "microsoft"},
        {"steam", "Steam", "https://store.steampowered.com", "steam"},
        {"spotify", "Spotify", "https://open.spotify.com", "spotify"},
    };
}

QByteArray toJson(const QList<SiteItem> &items) {
    QJsonArray a;
    for (const auto &it : items) {
        QJsonObject o{{"id", it.id}, {"name", it.name}, {"url", it.url}};
        if (!it.brand.isEmpty()) o.insert("brand", it.brand);
        a.append(o);
    }
    return QJsonDocument(a).toJson(QJsonDocument::Compact);
}

QList<SiteItem> fromJson(const QByteArray &json, bool *ok) {
    const QJsonDocument doc = QJsonDocument::fromJson(json);
    if (ok) *ok = doc.isArray();
    QList<SiteItem> out;
    for (const auto &v : doc.array()) {
        const QJsonObject o = v.toObject();
        SiteItem it{o.value("id").toString(), o.value("name").toString().trimmed(), o.value("url").toString().trimmed(),
                    o.value("brand").toString()};
        if (it.name.isEmpty() || !validUrl(it.url)) continue;
        if (it.id.isEmpty()) it.id = newId();
        out.append(it);
    }
    return out;
}

bool validUrl(const QString &url) {
    const QUrl u(url.trimmed(), QUrl::StrictMode);
    return u.isValid() && (u.scheme() == QLatin1String("http") || u.scheme() == QLatin1String("https")) &&
           !u.host().isEmpty();
}

QString newId() { return QLatin1Char('c') + QUuid::createUuid().toString(QUuid::Id128).left(10); }

}  // namespace siteitems

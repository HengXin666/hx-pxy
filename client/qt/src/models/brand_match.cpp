#include "models/brand_match.h"

#include <QHash>
#include <QHostAddress>
#include <QStringList>

namespace brand {
namespace {

// Long-running sessions see many hosts; a full cache starts over instead of growing without bound.
constexpr int kCacheCap = 8192;

struct State {
    Resolver resolver;
    QHash<QString, QString> names, hosts;
    int calls = 0;
};

/**
 * 代理 / 规则 / 连接页的品牌图标在 C++ 里按名称和主机匹配一次并缓存, 节点过滤改成可解析的语法, 测速并发全局封顶
 * .agents/notes/implemented/feature/2026-12-19-client-c4-proxies-rules-connections.md
 */
State &state() {
    static State s;
    return s;
}

QString resolve(const QString &text) {
    State &s = state();
    if (!s.resolver || text.isEmpty()) return {};
    ++s.calls;
    return s.resolver(text);
}

QString cached(QHash<QString, QString> &cache, const QString &key, const std::function<QString()> &compute) {
    const auto it = cache.constFind(key);
    if (it != cache.cend()) return it.value();
    if (cache.size() >= kCacheCap) cache.clear();
    const QString v = compute();
    cache.insert(key, v);
    return v;
}

bool isRegional(char32_t c) { return c >= 0x1F1E6 && c <= 0x1F1FF; }

// Length in UTF-16 units of a leading flag (two regional indicators, 4 units), after leading spaces; 0 when none.
int flagEnd(const QString &name, int *start) {
    int i = 0;
    while (i < name.size() && name.at(i).isSpace()) ++i;
    *start = i;
    if (name.size() - i < 4 || !name.at(i).isHighSurrogate() || !name.at(i + 2).isHighSurrogate()) return 0;
    const char32_t a = QChar::surrogateToUcs4(name.at(i), name.at(i + 1));
    const char32_t b = QChar::surrogateToUcs4(name.at(i + 2), name.at(i + 3));
    return isRegional(a) && isRegional(b) ? i + 4 : 0;
}

}  // namespace

void setResolver(Resolver r) {
    State &s = state();
    s.resolver = std::move(r);
    s.names.clear();
    s.hosts.clear();
    s.calls = 0;
}

int resolverCalls() { return state().calls; }

QString forName(const QString &name) {
    if (name.trimmed().isEmpty()) return {};
    return cached(state().names, name, [&name] { return resolve(name); });
}

QString hostKey(const QString &host) {
    QString h = host.trimmed().toLower();
    if (h.startsWith(QLatin1Char('['))) return {};  // [v6]:port
    if (const int colon = int(h.lastIndexOf(QLatin1Char(':'))); colon > 0 && h.count(QLatin1Char(':')) == 1) h.truncate(colon);
    while (h.endsWith(QLatin1Char('.'))) h.chop(1);
    if (h.isEmpty() || !QHostAddress(h).isNull()) return {};
    const QStringList parts = h.split(QLatin1Char('.'), Qt::SkipEmptyParts);
    if (parts.size() < 2) return {};
    // two-label public suffixes under a country code: co.uk, com.cn, com.hk, ne.jp, ...
    static const QStringList second{"co", "com", "net", "org", "gov", "edu", "ac", "ne", "or", "go"};
    int label = int(parts.size()) - 2;
    if (parts.size() >= 3 && parts.last().size() == 2 && second.contains(parts.at(label))) --label;
    return parts.at(label);
}

QString forHost(const QString &host) {
    if (host.isEmpty()) return {};
    return cached(state().hosts, host, [&host] {
        const QString key = hostKey(host);
        if (key.isEmpty()) return QString();
        QString slug = resolve(key);
        if (slug.isEmpty()) slug = resolve(QString(host).replace(QLatin1Char('.'), QLatin1Char(' ')));
        return slug;
    });
}

QString forRule(const QString &type, const QString &payload) {
    const QString t = type.toUpper().remove(QLatin1Char('-')).remove(QLatin1Char('_'));
    if (t == QLatin1String("DOMAIN") || t == QLatin1String("DOMAINSUFFIX") || t == QLatin1String("DOMAINWILDCARD")) {
        QString p = payload;
        while (p.startsWith(QLatin1Char('*')) || p.startsWith(QLatin1Char('+')) || p.startsWith(QLatin1Char('.'))) p.remove(0, 1);
        return forHost(p);
    }
    if (t == QLatin1String("RULESET") || t == QLatin1String("GEOSITE") || t == QLatin1String("DOMAINKEYWORD") ||
        t == QLatin1String("PROCESSNAME"))
        return forName(payload);
    return {};
}

QString flagOf(const QString &name) {
    int start = 0;
    const int end = flagEnd(name, &start);
    return end > 0 ? name.mid(start, end - start) : QString();
}

QString withoutFlag(const QString &name) {
    int start = 0;
    const int end = flagEnd(name, &start);
    return end > 0 ? name.mid(end).trimmed() : name;
}

}  // namespace brand

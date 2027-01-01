#include "models/route_summary.h"

#include <QSet>

namespace routes {

namespace {

struct LayerDef {
    const char *key, *label;
};
constexpr LayerDef kLayers[] = {
    {"inbound", "出口组入口"}, {"builtin", "内置"}, {"global", "全局增强"}, {"enhancement", "订阅增强"}, {"profile", "订阅"}};

bool isMatch(const api::Rule &r) { return r.type.compare(QLatin1String("match"), Qt::CaseInsensitive) == 0; }

}  // namespace

QString layerOf(const api::Rule &rule) {
    if (rule.source == QLatin1String("client"))
        return rule.payload.contains(QLatin1String("IN-NAME")) || rule.payload.contains(QLatin1String("IN-USER"))
                   ? QStringLiteral("inbound")
                   : QStringLiteral("builtin");
    if (rule.source.startsWith(QLatin1String("global:"))) return QStringLiteral("global");
    if (rule.source.startsWith(QLatin1String("enhancement:"))) return QStringLiteral("enhancement");
    return QStringLiteral("profile");
}

/**
 * 代理页路由总览: 兜底链, 规则分层计数, 每组一行角色, 从 /rules 和 /groups 在客户端算
 * .agents/notes/implemented/feature/2027-01-01-proxies-intent-and-routes.md
 */
Summary summarize(const QList<api::Rule> &rules, const QList<api::Group> &groups, const QString &mode) {
    Summary s;
    s.mode = mode.isEmpty() ? QStringLiteral("rule") : mode;
    s.total = int(rules.size());
    QHash<QString, int> perLayer;
    QString match;
    for (const auto &r : rules) {
        ++perLayer[layerOf(r)];
        ++s.ruleCount[r.proxy];
        if (isMatch(r) && match.isEmpty()) match = r.proxy;
    }
    for (const auto &def : kLayers)
        if (const int n = perLayer.value(QLatin1String(def.key)); n > 0)
            s.layers << Layer{QLatin1String(def.key), QString::fromUtf8(def.label), n};

    QHash<QString, const api::Group *> byName;
    for (const auto &g : groups) byName.insert(g.name, &g);
    s.entry = s.mode == QLatin1String("global") ? QStringLiteral("GLOBAL")
            : s.mode == QLatin1String("direct") ? QString() : match;
    QSet<QString> seen;
    for (QString cur = s.entry; !cur.isEmpty() && !seen.contains(cur) && s.chain.size() < 8;) {
        seen.insert(cur);
        s.chain << cur;
        const auto *g = byName.value(cur);
        cur = g ? g->now : QString();
    }

    // groups that list another group as a member (GLOBAL lists every group and says nothing)
    QHash<QString, QString> usedBy;
    for (const auto &g : groups) {
        if (g.name == QLatin1String("GLOBAL")) continue;
        for (const auto &m : g.all)
            if (byName.contains(m.name) && !usedBy.contains(m.name)) usedBy.insert(m.name, g.name);
    }
    const QSet<QString> onChain(s.chain.cbegin(), s.chain.cend());
    for (const auto &g : groups) {
        const int n = s.ruleCount.value(g.name);
        QString line;
        if (s.mode == QLatin1String("direct")) {
            line = QStringLiteral("直连模式: 选择不生效");
        } else if (g.name == QLatin1String("GLOBAL")) {
            line = s.mode == QLatin1String("global") ? QStringLiteral("全局模式: 所有流量走这里") : QStringLiteral("只在全局模式生效");
        } else if (s.mode == QLatin1String("global")) {
            line = onChain.contains(g.name) ? QStringLiteral("全局模式经过这里") : QStringLiteral("全局模式下规则不生效");
        } else if (g.name == match) {
            line = QStringLiteral("兜底: 没命中规则的流量都走这里");
            if (n > 1) line += QStringLiteral(" · 另有 %1 条规则").arg(n - 1);
        } else if (n > 0) {
            line = QStringLiteral("被 %1 条规则使用").arg(n);
        } else if (usedBy.contains(g.name)) {
            line = QStringLiteral("经「%1」使用").arg(usedBy.value(g.name));
        } else {
            line = QStringLiteral("没有规则使用");
        }
        s.role.insert(g.name, line);
    }
    return s;
}

}  // namespace routes

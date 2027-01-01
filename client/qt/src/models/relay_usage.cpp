#include "models/relay_usage.h"

#include <QJsonArray>
#include <QJsonDocument>
#include <QJsonObject>

#include "core/format.h"

namespace relayusage {

/*
中转页「最近使用」: 记账起点之后没连接才叫从未, 筛选规则与守护进程复核同一条
.agents/notes/implemented/feature/2027-01-01-listener-used-by.md
*/
Entries parse(const QByteArray &body) {
    Entries out;
    for (const auto &v : QJsonDocument::fromJson(body).object().value("items").toArray()) {
        const QJsonObject o = v.toObject();
        const QString id = o.value("listener_id").toString();
        if (id.isEmpty()) continue;
        Entry e;
        e.lastUsed = QDateTime::fromString(o.value("last_used_at").toString(), Qt::ISODateWithMs);
        e.tracked = QDateTime::fromString(o.value("tracked_since").toString(), Qt::ISODateWithMs);
        e.up = o.value("upload_bytes").toInteger();
        e.down = o.value("download_bytes").toInteger();
        e.connections = o.value("connections").toInteger();
        e.active = o.value("active_connections").toInteger();
        for (const auto &c : o.value("consumers").toArray()) {
            const QJsonObject co = c.toObject();
            e.consumers << Consumer{co.value("process").toString(), co.value("process_path").toString(),
                                    co.value("source_ip").toString(), co.value("connections").toInteger(),
                                    co.value("active").toInteger(),
                                    QDateTime::fromString(co.value("last_seen").toString(), Qt::ISODateWithMs)};
        }
        out.insert(id, e);
    }
    return out;
}

int idleDays(Filter f) { return f == Filter::Idle30 ? 30 : 0; }

Filter filterOf(const QString &name) {
    if (name == QLatin1String("never")) return Filter::Never;
    if (name == QLatin1String("idle30")) return Filter::Idle30;
    return Filter::All;
}

bool matches(const Entry &e, Filter f, const QDateTime &now) {
    if (f == Filter::All) return true;
    if (e.active > 0 || !e.tracked.isValid()) return false;
    const QDateTime cutoff = now.addDays(-idleDays(f));
    if (e.tracked > cutoff) return false;
    return !e.lastUsed.isValid() || (f == Filter::Idle30 && e.lastUsed < cutoff);
}

QString ago(const QDateTime &at, const QDateTime &now) {
    const qint64 s = qMax<qint64>(0, at.secsTo(now));
    if (s < 120) return QStringLiteral("刚刚");
    if (s < 3600) return QStringLiteral("%1 分钟前").arg(s / 60);
    if (s < 86400) return QStringLiteral("%1 小时前").arg(s / 3600);
    if (s < 86400 * 60) return QStringLiteral("%1 天前").arg(s / 86400);
    return QStringLiteral("%1 个月前").arg(s / (86400 * 30));
}

QVariantMap fields(const Entry &e, const QDateTime &now) {
    const qint64 trackedDays = e.tracked.isValid() ? qMax<qint64>(0, e.tracked.secsTo(now) / 86400) : 0;
    const QString since = e.tracked.isValid() ? e.tracked.toLocalTime().toString(QStringLiteral("yyyy-MM-dd")) : QString();
    QString text, tone, tip;
    qint64 sort = 0;
    if (e.active > 0) {
        text = QStringLiteral("使用中");
        tone = QStringLiteral("success");
        tip = QStringLiteral("此刻 %1 个连接").arg(e.active);
    } else if (e.lastUsed.isValid()) {
        text = ago(e.lastUsed, now);
        tone = QStringLiteral("neutral");
        tip = QStringLiteral("最近一次连接 %1").arg(e.lastUsed.toLocalTime().toString(QStringLiteral("yyyy-MM-dd HH:mm")));
        sort = e.lastUsed.secsTo(now);
    } else {
        text = QStringLiteral("从未");
        tone = QStringLiteral("muted");
        tip = QStringLiteral("记账 %1 天里没有连接").arg(trackedDays);
        sort = trackedDays * 86400 + 365LL * 86400;
    }
    if (e.connections > 0 || e.up + e.down > 0)
        tip += QStringLiteral("\n累计 ↑%1 ↓%2 · %3 次连接").arg(fmt::bytes(e.up), fmt::bytes(e.down)).arg(e.connections);
    if (!since.isEmpty()) tip += QStringLiteral("\n自 %1 起记账").arg(since);
    return {{"lastUsed", text}, {"lastUsedTone", tone}, {"lastUsedTip", tip}, {"usageKnown", true}, {"lastUsedSort", sort},
            {"neverUsed", e.active == 0 && !e.lastUsed.isValid()}, {"trackedDays", trackedDays}};
}

QVariantMap unknownFields() {
    return {{"lastUsed", QString()}, {"lastUsedTone", QStringLiteral("muted")}, {"lastUsedTip", QString()},
            {"usageKnown", false}, {"lastUsedSort", qint64(-1)}, {"neverUsed", false}, {"trackedDays", 0}};
}

QString confirmText(Filter f, const QStringList &names, const QStringList &young) {
    QString text = f == Filter::Idle30 ? QStringLiteral("这 %1 个代理服务 30 天里没有任何连接, 删除后端口与订阅链接立即失效:\n")
                                       : QStringLiteral("这 %1 个代理服务自记账起从没有连接, 删除后端口与订阅链接立即失效:\n");
    text = text.arg(names.size());
    const int shown = qMin<int>(names.size(), 12);
    text += names.mid(0, shown).join(QStringLiteral("、"));
    if (names.size() > shown) text += QStringLiteral(" 等");
    if (!young.isEmpty())
        text += QStringLiteral("\n\n其中 %1 个记账还不满 7 天 (%2), 更早的用量没有记录, 确认它们真的没人用再删")
                    .arg(young.size())
                    .arg(young.mid(0, 6).join(QStringLiteral("、")) + (young.size() > 6 ? QStringLiteral(" 等") : QString()));
    return text;
}

}  // namespace relayusage

// 中转页「最近使用」(CLIENT_API §3.10.2): GET /api/v1/client/listeners/usage -> per listener its counters, the last
// minute a connection was seen and since when it is counted; the row fields the page shows, the idle filters and
// the confirm text before deleting. Pure functions over the reply and a clock, testable without a daemon.
#pragma once

#include <QDateTime>
#include <QHash>
#include <QList>
#include <QString>
#include <QStringList>
#include <QVariantMap>

namespace relayusage {

// One program that dialed a listener since the daemon started (`consumers`, CLIENT_API §3.10.2).
struct Consumer {
    QString process;      // executable name, empty for a LAN device
    QString processPath;
    QString sourceIp;     // set when no process is known
    qint64 connections = 0;
    qint64 active = 0;
    QDateTime lastSeen;
};

struct Entry {
    QDateTime lastUsed;  // invalid: no connection since `tracked`
    QDateTime tracked;
    qint64 up = 0;
    qint64 down = 0;
    qint64 connections = 0;
    qint64 active = 0;
    QList<Consumer> consumers;  // most recently seen first; empty from a daemon before #245
};

using Entries = QHash<QString, Entry>;  // listener id -> usage

Entries parse(const QByteArray &body);

// The page's filters; `idleDays` of what the delete request carries (0 = never used since counting began).
enum class Filter { All, Never, Idle30 };
int idleDays(Filter f);
Filter filterOf(const QString &name);  // "never" | "idle30" | anything else = All

// The daemon's own rule (listener.Usage.unused): no open connection, counted for the whole window, no use in it.
bool matches(const Entry &e, Filter f, const QDateTime &now);

// Row fields: lastUsed ("使用中" / "3 天前" / "从未"), lastUsedTone (success / neutral / muted), lastUsedTip (the
// counters and since when), usageKnown, lastUsedSort (seconds since the last use, or since counting began plus a
// year so a never-used row sorts as the oldest).
QVariantMap fields(const Entry &e, const QDateTime &now);
QVariantMap unknownFields();

// "3 天前", "5 小时前", "刚刚" for an instant before now.
QString ago(const QDateTime &at, const QDateTime &now);

// The confirm text before deleting `names` matched by `f`; `young` names were counted for under 7 days.
QString confirmText(Filter f, const QStringList &names, const QStringList &young);

}  // namespace relayusage

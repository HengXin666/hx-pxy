// 泄露检测的画法: folds a parsed POST /leak-check answer (LeakCheck::Result) into what LeakPage.qml draws: seven
// check cards (出口 IP, DNS, WebRTC, IPv6, QUIC/UDP, 时区, DoH), the path app → 入口 → 规则 → 代理组 → 节点 → 出口
// once overall and once per protocol with the hops a leak sits on marked, and the one fix that helps most. Pure
// functions; tests/test_leak_check.cpp covers them.
#pragma once

#include <QList>
#include <QString>
#include <QVariantList>
#include <QVariantMap>

#include "core/leak_check.h"

namespace leakview {

// tones are HX-UI-Qt's (Badge, CheckCard, ChainFlow): success | warning | danger | neutral
struct Fact {
    QString label, value, tone;
};
struct Check {
    QString id, title, icon, tone, status, detail;
    QList<Fact> facts;
};
struct Hop {
    QString name, label, tone, icon, note;
};
struct Chain {
    QString id, name, tone;
    QList<Hop> hops;
};
// kind: strict (turn strict mode on) | proxy (open the diagnosis listener and check) | tun (turn the TUN on) |
// advice (text only) | none
struct Fix {
    QString kind, title, text, action;
};

QString toneOf(const QString &severity);
QString describe(const LeakCheck::Exit &exit);
QList<Check> checks(const LeakCheck::Result &r);
// chains()[0] is the overall path, then one per protocol row in the daemon's order
QList<Chain> chains(const LeakCheck::Result &r);
Fix fix(const LeakCheck::Result &r, bool strictEnabled);

QVariantList toVariant(const QList<Check> &checks);
QVariantList toVariant(const QList<Chain> &chains);
QVariantMap toVariant(const Fix &fix);

}  // namespace leakview

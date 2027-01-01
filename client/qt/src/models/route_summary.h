// What the 代理 page says about routing before anyone switches: the mode, where traffic that no rule matches
// ends up (MATCH, or GLOBAL in global mode) and the chain of selections down to a node, how many rules each
// layer adds, and one line per group saying what it is used for. Pure, so it is tested without a daemon.
#pragma once

#include <QHash>
#include <QList>
#include <QString>
#include <QStringList>

#include "api/types.h"

namespace routes {

struct Layer {
    QString key, label;
    int count = 0;
    bool operator==(const Layer &) const = default;
};

struct Summary {
    QString mode;              // rule | global | direct
    QString entry;             // the MATCH target under rule, GLOBAL under global, "" under direct
    QStringList chain;         // entry, its selection, that one's selection ... down to a node
    QList<Layer> layers;       // rule counts in match order: 出口组入口 · 内置 · 全局增强 · 订阅增强 · 订阅
    int total = 0;             // every rule
    QHash<QString, int> ruleCount;   // group -> rules that send traffic to it
    QHash<QString, QString> role;    // group -> what it is used for, one line
};

// The layer a rule comes from, by its source (CLIENT_API §3.4) and, for hx-pxy's own rules, whether it only
// routes a shared inbound's users (egress groups' consumers, not this machine's traffic).
QString layerOf(const api::Rule &rule);

Summary summarize(const QList<api::Rule> &rules, const QList<api::Group> &groups, const QString &mode);

}  // namespace routes

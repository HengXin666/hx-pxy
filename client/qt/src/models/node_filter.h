// The 代理 page's node filter, parsed once per keystroke and applied per node (Clash Verge Rev syntax):
//   香港            name or protocol contains it (case-insensitive)
//   香港|日本        any of the alternatives
//   /^HK\d+$/       a regular expression (case-insensitive) over the name
//   delay<200       measured delay (<, <=, >, >=, =, !=); untested and timed-out nodes never match a bound
//   delay=timeout   timed-out nodes (delay=untested: not measured yet)
//   type=vless      protocol (= or : ; != excludes), udp / !udp by UDP support
//   !香港            negates any term
// Terms separated by spaces must all match. A term that does not parse (bad regex) matches everything.
#pragma once

#include <QList>
#include <QRegularExpression>
#include <QString>
#include <QStringList>

#include "api/types.h"

class NodeFilter {
public:
    NodeFilter() = default;
    static NodeFilter parse(const QString &text);

    bool isEmpty() const { return m_terms.isEmpty(); }
    bool accepts(const api::ProxyNode &n) const;

private:
    enum class Kind { Text, Regex, Delay, DelayState, Type, Udp };
    enum class Op { Lt, Le, Gt, Ge, Eq, Ne };
    struct Term {
        Kind kind = Kind::Text;
        bool negate = false;
        QStringList alternatives;  // Text, Type
        QRegularExpression re;     // Regex
        Op op = Op::Eq;            // Delay, Type (Eq / Ne)
        int value = 0;             // Delay; DelayState: 0 untested, 1 timeout
    };
    static bool parseTerm(QString token, Term *out);
    static bool matches(const Term &t, const api::ProxyNode &n);

    QList<Term> m_terms;
};

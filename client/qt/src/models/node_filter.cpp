#include "models/node_filter.h"

namespace {

bool isPlain(const api::ProxyNode &n) {
    return n.type == QLatin1String("direct") || n.type == QLatin1String("reject");
}

}  // namespace

NodeFilter NodeFilter::parse(const QString &text) {
    NodeFilter f;
    // a /regex/ may contain spaces: take it whole before splitting the rest
    QString rest = text.trimmed();
    // "delay < 200" reads as one term
    static const QRegularExpression spacedOp(QStringLiteral("(delay|延迟|type|协议)\\s*(<=|>=|!=|<|>|=|:)\\s*"),
                                             QRegularExpression::CaseInsensitiveOption);
    rest.replace(spacedOp, QStringLiteral("\\1\\2"));
    while (!rest.isEmpty()) {
        QString token;
        const int lead = rest.startsWith(QLatin1Char('!')) ? 1 : 0;
        if (rest.mid(lead).startsWith(QLatin1Char('/'))) {
            const int close = int(rest.indexOf(QLatin1Char('/'), lead + 1));
            if (close > lead + 1) {
                token = rest.left(close + 1);
                rest = rest.mid(close + 1).trimmed();
            }
        }
        if (token.isEmpty()) {
            const int sp = int(rest.indexOf(QLatin1Char(' ')));
            token = sp < 0 ? rest : rest.left(sp);
            rest = sp < 0 ? QString() : rest.mid(sp + 1).trimmed();
        }
        Term t;
        if (parseTerm(token, &t)) f.m_terms << t;
    }
    return f;
}

bool NodeFilter::parseTerm(QString token, Term *out) {
    if (token.startsWith(QLatin1Char('!')) && token.size() > 1) {
        out->negate = true;
        token.remove(0, 1);
    }
    if (token.isEmpty() || token == QLatin1String("!")) return false;
    if (token.size() > 2 && token.startsWith(QLatin1Char('/')) && token.endsWith(QLatin1Char('/'))) {
        out->kind = Kind::Regex;
        out->re = QRegularExpression(token.mid(1, token.size() - 2), QRegularExpression::CaseInsensitiveOption);
        return out->re.isValid();
    }
    const QString lower = token.toLower();
    if (lower == QLatin1String("udp")) {
        out->kind = Kind::Udp;
        return true;
    }
    static const QRegularExpression delayRe(QStringLiteral("^(?:delay|延迟)\\s*(<=|>=|!=|<|>|=|:)\\s*(\\w+)$"),
                                            QRegularExpression::CaseInsensitiveOption);
    if (const auto m = delayRe.match(token); m.hasMatch()) {
        const QString op = m.captured(1), v = m.captured(2).toLower();
        if (v == QLatin1String("timeout") || v == QLatin1String("超时") || v == QLatin1String("untested")) {
            if (op != QLatin1String("=") && op != QLatin1String(":") && op != QLatin1String("!=")) return false;
            out->kind = Kind::DelayState;
            out->value = v == QLatin1String("untested") ? 0 : 1;
            if (op == QLatin1String("!=")) out->negate = !out->negate;
            return true;
        }
        bool ok = false;
        out->value = v.toInt(&ok);
        if (!ok) return false;
        out->kind = Kind::Delay;
        out->op = op == "<" ? Op::Lt : op == "<=" ? Op::Le : op == ">" ? Op::Gt : op == ">=" ? Op::Ge : op == "!=" ? Op::Ne : Op::Eq;
        return true;
    }
    // "delay<" while typing: no term yet rather than a text search for the operator
    static const QRegularExpression partial(QStringLiteral("^(?:delay|延迟|type|协议)\\s*[<>=!:]"), QRegularExpression::CaseInsensitiveOption);
    static const QRegularExpression typeRe(QStringLiteral("^(?:type|协议)\\s*(!=|=|:)\\s*(.+)$"), QRegularExpression::CaseInsensitiveOption);
    if (const auto m = typeRe.match(token); m.hasMatch()) {
        out->kind = Kind::Type;
        out->alternatives = m.captured(2).toLower().split(QLatin1Char('|'), Qt::SkipEmptyParts);
        if (m.captured(1) == QLatin1String("!=")) out->negate = !out->negate;
        return !out->alternatives.isEmpty();
    }
    if (partial.match(token).hasMatch()) return false;
    out->kind = Kind::Text;
    out->alternatives = token.split(QLatin1Char('|'), Qt::SkipEmptyParts);
    return !out->alternatives.isEmpty();
}

bool NodeFilter::matches(const Term &t, const api::ProxyNode &n) {
    switch (t.kind) {
    case Kind::Text:
        for (const QString &a : t.alternatives)
            if (n.name.contains(a, Qt::CaseInsensitive) || n.type.contains(a, Qt::CaseInsensitive)) return true;
        return false;
    case Kind::Regex: return t.re.match(n.name).hasMatch();
    case Kind::Udp: return n.udp && !isPlain(n);
    case Kind::Type:
        for (const QString &a : t.alternatives)
            if (n.type.compare(a, Qt::CaseInsensitive) == 0) return true;
        return false;
    case Kind::DelayState:
        if (isPlain(n)) return false;
        return t.value == 1 ? !n.alive : (n.alive && n.delay <= 0);
    case Kind::Delay: {
        if (isPlain(n) || n.delay <= 0) return false;  // untested / timeout have no number to compare
        const int d = n.delay;
        switch (t.op) {
        case Op::Lt: return d < t.value;
        case Op::Le: return d <= t.value;
        case Op::Gt: return d > t.value;
        case Op::Ge: return d >= t.value;
        case Op::Eq: return d == t.value;
        case Op::Ne: return d != t.value;
        }
    }
    }
    return true;
}

bool NodeFilter::accepts(const api::ProxyNode &n) const {
    for (const Term &t : m_terms)
        if (matches(t, n) == t.negate) return false;
    return true;
}

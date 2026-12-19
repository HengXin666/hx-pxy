#include "update/version.h"

#include <QRegularExpression>

namespace hxpxy::update {

std::optional<Version> parseVersion(const QString &text) {
    QString s = text.trimmed();
    if (s.startsWith(QLatin1String(kTagPrefix)))
        s = s.mid(int(qstrlen(kTagPrefix)));
    else if (s.startsWith(QLatin1Char('v')))
        s = s.mid(1);
    static const QRegularExpression re(QStringLiteral(R"(^(\d+)\.(\d+)\.(\d+)(?:-([0-9A-Za-z.-]+))?(?:\+[0-9A-Za-z.-]+)?$)"));
    const auto m = re.match(s);
    if (!m.hasMatch())
        return std::nullopt;
    Version v;
    v.major = m.captured(1).toInt();
    v.minor = m.captured(2).toInt();
    v.patch = m.captured(3).toInt();
    if (m.hasCaptured(4))
        v.pre = m.captured(4).split(QLatin1Char('.'));
    return v;
}

std::optional<Version> parseClientTag(const QString &tag) {
    if (!tag.startsWith(QLatin1String(kTagPrefix)))
        return std::nullopt;
    return parseVersion(tag);
}

QString versionString(const Version &v) {
    QString s = QStringLiteral("%1.%2.%3").arg(v.major).arg(v.minor).arg(v.patch);
    if (!v.pre.isEmpty())
        s += QLatin1Char('-') + v.pre.join(QLatin1Char('.'));
    return s;
}

namespace {

// semver §11: 数字段按数值, 数字段低于字母段, 段多的更新; 没有预发布的高于有预发布的
int comparePre(const QStringList &a, const QStringList &b) {
    if (a.isEmpty() || b.isEmpty())
        return a.isEmpty() == b.isEmpty() ? 0 : (a.isEmpty() ? 1 : -1);
    for (qsizetype i = 0; i < qMin(a.size(), b.size()); ++i) {
        bool an = false, bn = false;
        const qlonglong x = a[i].toLongLong(&an), y = b[i].toLongLong(&bn);
        if (an && bn) {
            if (x != y)
                return x < y ? -1 : 1;
        } else if (an != bn) {
            return an ? -1 : 1;
        } else if (const int c = a[i].compare(b[i]); c != 0) {
            return c < 0 ? -1 : 1;
        }
    }
    return a.size() == b.size() ? 0 : (a.size() < b.size() ? -1 : 1);
}

} // namespace

bool isNewer(const QString &a, const QString &b) {
    const auto x = parseVersion(a), y = parseVersion(b);
    if (!x || !y)
        return false;
    if (x->major != y->major)
        return x->major > y->major;
    if (x->minor != y->minor)
        return x->minor > y->minor;
    if (x->patch != y->patch)
        return x->patch > y->patch;
    return comparePre(x->pre, y->pre) > 0;
}

QString appImageAssetName(const QString &version) {
    return QStringLiteral("HX-Pxy-%1-x86_64.AppImage").arg(version);
}

QHash<QString, QByteArray> parseSha256Sums(const QByteArray &text) {
    QHash<QString, QByteArray> out;
    static const QRegularExpression re(QStringLiteral(R"(^([0-9a-fA-F]{64}) [ *](.+)$)"));
    for (const QByteArray &raw : text.split('\n')) {
        const auto m = re.match(QString::fromUtf8(raw.trimmed()));
        if (m.hasMatch())
            out.insert(m.captured(2).trimmed(), m.captured(1).toLower().toLatin1());
    }
    return out;
}

} // namespace hxpxy::update

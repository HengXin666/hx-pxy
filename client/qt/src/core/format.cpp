#include "core/format.h"

#include <array>

namespace fmt {

QString bytes(qint64 n) {
    static constexpr std::array<const char *, 5> units{"B", "KB", "MB", "GB", "TB"};
    if (n < 1024) return QStringLiteral("%1 B").arg(qMax<qint64>(n, 0));
    double v = double(n);
    size_t u = 0;
    while (v >= 1024.0 && u + 1 < units.size()) {
        v /= 1024.0;
        ++u;
    }
    const int prec = v < 10 ? 2 : v < 100 ? 1 : 0;
    return QStringLiteral("%1 %2").arg(v, 0, 'f', prec).arg(QLatin1String(units[u]));
}

QString speed(qint64 perSecond) { return bytes(perSecond) + QStringLiteral("/s"); }

QString compactSpeed(qint64 n) {
    if (n <= 0) return QStringLiteral("0");
    if (n < 1000) return QString::number(n) + 'B';
    static constexpr std::array<char, 4> units{'K', 'M', 'G', 'T'};
    double v = double(n) / 1024.0;
    size_t u = 0;
    while (v >= 999.5 && u + 1 < units.size()) {
        v /= 1024.0;
        ++u;
    }
    if (v < 9.95) return QString::number(v, 'f', 1) + units[u];
    return QString::number(qRound(v)) + units[u];
}

QString tinySpeed(qint64 n) {
    if (n <= 0) return QStringLiteral("0");
    if (n < 1024) return QStringLiteral("<1K");
    static constexpr std::array<char, 4> units{'K', 'M', 'G', 'T'};
    double v = double(n) / 1024.0;
    size_t u = 0;
    while (v >= 999.5 && u + 1 < units.size()) {
        v /= 1024.0;
        ++u;
    }
    return QString::number(qRound(v)) + units[u];
}

QString duration(qint64 s) {
    if (s < 0) s = 0;
    if (s < 60) return QStringLiteral("%1s").arg(s);
    if (s < 3600) return QStringLiteral("%1m").arg(s / 60);
    if (s < 86400) return QStringLiteral("%1h%2m").arg(s / 3600).arg((s % 3600) / 60, 2, 10, QLatin1Char('0'));
    return QStringLiteral("%1d").arg(s / 86400);
}

}  // namespace fmt

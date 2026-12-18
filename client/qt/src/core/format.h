// Human formatting of byte counts and rates, shared by models, tray and QML (via Backend).
#pragma once

#include <QString>

namespace fmt {

QString bytes(qint64 n);          // "0 B", "512 B", "1.2 KB", "34.5 MB", "1.03 GB"
QString speed(qint64 perSecond);  // bytes() + "/s"
QString compactSpeed(qint64 perSecond);  // at most 4 visible chars for the tray: "0", "999B", "12K", "1.2M", "38M", "1.1G"
// For 16-24 px tray icons: no decimals, so the font can be bigger: "0", "<1K", "12K", "1M", "37M", "512K"
QString tinySpeed(qint64 perSecond);
QString duration(qint64 seconds);        // "12s", "3m", "1h05m", "2d"

}  // namespace fmt

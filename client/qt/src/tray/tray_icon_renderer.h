// Draws the tray icon: two lines, up and down rate, with a coloured arrow each. Text is fitted to the square
// so it stays readable at 22/24/32 px, and gets a soft contrasting halo so it reads on light and dark panels.
#pragma once

#include <QColor>
#include <QIcon>
#include <QImage>

namespace tray {

struct IconStyle {
    bool darkPanel = true;  // panel background is dark -> light text
    bool connected = true;
};

// Upload amber and download teal, darker on a light panel: the tray, the indicator and the speed bar.
QColor upColor(bool darkPanel);
QColor downColor(bool darkPanel);

QImage renderSpeedIcon(qint64 up, qint64 down, int size, const IconStyle &style, qreal dpr = 1.0);

// All standard tray sizes in one QIcon, so the shell picks the crisp one.
QIcon speedIcon(qint64 up, qint64 down, const IconStyle &style);
// The app icon (assets/icons, compiled into the executable as :/icons): window icon, and the tray icon
// while there is no speed to draw (not connected). Empty when the resources are not linked (unit tests).
QIcon appIcon();

inline constexpr int kSizes[] = {16, 22, 24, 32, 48, 64};

}  // namespace tray

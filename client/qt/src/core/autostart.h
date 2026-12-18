// XDG autostart entry: ~/.config/autostart/hx-pxy-client.desktop (starts hidden in the tray).
#pragma once

#include <QString>

namespace autostart {

QString desktopFilePath();
bool enabled();
bool setEnabled(bool on, QString *error);
// The .desktop text for this executable; separate for tests.
QString desktopEntry(const QString &exec);

}  // namespace autostart

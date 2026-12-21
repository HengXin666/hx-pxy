// What closing the main window does (issue #87): with a tray it only hides the window, and the first time it
// says so once (persisted in AppSettings); without a tray there is no way back, so closing is 退出.
#pragma once

#include <QString>

namespace tray {

enum class CloseAction {
    Hide,          // back to the tray, nothing said
    HideFirstTime, // back to the tray, with the one-time notification
    Quit,          // no tray: stop the managed daemon, restore the network, quit
};

CloseAction onWindowClosed(bool trayAvailable, bool hintShown);
// The one-time tray notification
QString hiddenHintTitle();
QString hiddenHintText();

}  // namespace tray

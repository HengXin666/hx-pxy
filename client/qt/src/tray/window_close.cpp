#include "tray/window_close.h"

namespace tray {

/**
 * 客户端是唯一入口: 关窗进托盘, 托盘「退出」才停代理并恢复网络 (issue #87)
 * docs/CLIENT.md「客户端托管守护进程」
 */
CloseAction onWindowClosed(bool trayAvailable, bool hintShown) {
    if (!trayAvailable) return CloseAction::Quit;
    return hintShown ? CloseAction::Hide : CloseAction::HideFirstTime;
}

QString hiddenHintTitle() { return QStringLiteral("HX-Pxy"); }

QString hiddenHintText() { return QStringLiteral("HX-Pxy 仍在托盘运行, 右键「退出」可停止代理并恢复网络"); }

}  // namespace tray

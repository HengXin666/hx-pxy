// 设置 · 网络: the 修复环境 row (#163); the preview, apply and undo live in EnvFixDialog.
import QtQuick
import HxUi

SettingRow {
    iconName: "shield"
    divider: true
    title: "修复环境"
    text: "清理崩溃或切换客户端后留下的系统代理, 路由规则与残留进程; 先预览, 可撤销"
    Button {
        size: "sm"
        iconName: "search"
        text: "检测"
        enabled: backend.connected
        onClicked: dialog.openPreview()
    }
    EnvFixDialog { id: dialog }
}

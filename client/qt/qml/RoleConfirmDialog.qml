// Switching to the desktop proxy (CLIENT.md §18): lists what it takes over (status.role.takeover) and only then
// asks hx-pxyd with confirm. Opened by backend.roleConfirmRequested, from the overview card or the tray.
import QtQuick
import HxUi

ConfirmDialog {
    id: dlg
    readonly property var st: backend.status
    title: "切到桌面代理"
    text: "hx-pxy 将接管这台电脑的上网:\n" + st.roleTakeoverText.map(line => "· " + line).join("\n")
          + "\n\n之后随时可以切回服务角色; 切回不碰 Clash Verge。"
    confirmText: "接管"
    danger: true
    onAccepted: backend.setRole("desktop", true)

    Connections {
        target: backend
        function onRoleConfirmRequested() { dlg.open() }
    }
}

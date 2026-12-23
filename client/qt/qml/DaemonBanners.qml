// The daemon's transient and version states over every page (#109, #111): a restart or a launch under way is
// news, not an error, so it reads as info while the last values stay on screen, greyed.
import QtQuick
import QtQuick.Layouts
import HxUi

ColumnLayout {
    id: root
    spacing: 0
    // the launcher is still finding or starting hx-pxyd (no stream yet); the screenshot mode never runs it
    readonly property bool launching: !screenshotMode && daemon.state !== "ready"
    // shown instead of the 未连接 error
    readonly property bool soft: backend.restarting || (launching && !backend.connected)

    Banner {
        Layout.fillWidth: true
        Layout.leftMargin: Theme.space6
        Layout.rightMargin: Theme.space6
        Layout.topMargin: Theme.space3
        shown: root.soft
        tone: "info"
        title: backend.restarting ? backend.restartText : daemon.message
        text: "代理与连接不受影响, 马上回来…"
    }
    // Its database was written by a newer hx-pxy (#51 R8): writes answer schema_newer, so say it before they fail.
    Banner {
        Layout.fillWidth: true
        Layout.leftMargin: Theme.space6
        Layout.rightMargin: Theme.space6
        Layout.topMargin: Theme.space3
        shown: backend.connected && backend.schemaNewer
        tone: "warning"
        title: "数据库来自更新的版本, 管理操作只读"
        text: "后台 hx-pxyd " + backend.daemonVersion + " 读得懂但不能改它; 代理照常工作, 运行新版 HX-Pxy 即可恢复"
    }
    // Our daemon is a newer release than this client (an older AppImage started): it is kept, never downgraded.
    Banner {
        Layout.fillWidth: true
        Layout.leftMargin: Theme.space6
        Layout.rightMargin: Theme.space6
        Layout.topMargin: Theme.space3
        shown: backend.connected && backend.daemonNewer && !backend.schemaNewer
        tone: "info"
        title: "后台是更新的 " + backend.daemonVersion
        text: "客户端 v" + appVersion + " 较旧, 后台保持原样没有降级; 新功能要更新客户端才能用"
    }
}

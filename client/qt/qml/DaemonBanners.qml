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
}

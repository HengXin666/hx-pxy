// 设置页底部的一行: 版本, 自更新状态 (C++ updater), 内置守护进程状态 (C++ daemon) 与按状态给出的一个动作.
// 只用 QtQuick 基础类型, 不依赖组件库; 组件库重写时可整体换掉, 状态都在 updater / daemon 上.
import QtQuick
import QtQuick.Layouts

ColumnLayout {
    id: root
    spacing: 2

    readonly property string st: updater.state
    readonly property var action: st === "available" ? { t: "下载并安装", f: () => updater.install() }
        : st === "ready" ? { t: "立即重启", f: () => updater.restart() }
        : st === "error" && updater.latest !== "" ? { t: "重试", f: () => updater.install() }
        : st === "checking" || st === "downloading" || st === "unsupported" ? null
        : { t: "检查更新", f: () => updater.check() }

    RowLayout {
        spacing: 10
        Text {
            text: "HX-Pxy " + appVersion + " · Qt " + qtVersion
                  + (root.st === "downloading" ? " · 下载 " + Math.round(updater.progress * 100) + "%" : "")
            color: Theme.mutedForeground
            font.pixelSize: 11
        }
        Text {
            visible: root.action !== null
            text: root.action ? root.action.t : ""
            color: Theme.brand
            font.pixelSize: 11
            font.underline: actArea.containsMouse
            MouseArea { id: actArea; anchors.fill: parent; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: root.action.f() }
        }
        Text {
            visible: daemon.managed && backend.status.tunReason === "no_capability"
            text: daemon.tunBusy ? "正在授权…" : "启用 TUN 权限"
            color: Theme.brand
            font.pixelSize: 11
            font.underline: tunArea.containsMouse
            MouseArea { id: tunArea; anchors.fill: parent; hoverEnabled: true; enabled: !daemon.tunBusy; cursorShape: Qt.PointingHandCursor; onClicked: daemon.enableTun() }
        }
    }
    Text {
        Layout.fillWidth: true
        visible: text.length > 0
        text: updater.message
        wrapMode: Text.Wrap
        color: root.st === "error" ? Theme.destructive : Theme.mutedForeground
        font.pixelSize: 11
    }
    Text {
        Layout.fillWidth: true
        visible: text.length > 0
        text: daemon.message
        wrapMode: Text.Wrap
        color: Theme.mutedForeground
        font.pixelSize: 11
    }
}

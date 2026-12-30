// One SSH port forward on the 端口映射 page: status dot, name, 本机 address (with copy), 远端 address and the ssh
// host it goes through, then the status line (the last ssh error line when failed). Switch, restart, edit, 交还 (for a
// forward adopted from a systemd unit) and delete; the last three ask the page. Rows come from clientForwards.forwards.
import QtQuick
import QtQuick.Layouts
import HxUi

ColumnLayout {
    id: row
    required property string rowId
    required property string name
    required property string target
    required property string localAddress
    required property string remoteAddress
    required property bool enabled
    required property string adoptedUnit
    required property string note
    required property string status
    required property string stateText
    required property string detailText
    required property bool busy
    signal editAsked(string id)
    signal removeAsked(string id, string name)
    signal releaseAsked(string id, string name, string unit)

    readonly property color tone: status === "running" ? Theme.success : status === "failed" ? Theme.destructive
                                : status === "starting" ? Theme.warning : Theme.textFaint
    spacing: 2

    component Caption: Text { color: Theme.textFaint; font.pixelSize: Theme.fontCaption }
    component Mono: Text {
        Layout.fillWidth: true
        Layout.maximumWidth: implicitWidth
        elide: Text.ElideRight
        color: Theme.foreground
        font.family: Theme.fontMono
        font.pixelSize: Theme.fontSmall
    }

    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.space3

        Item {
            implicitWidth: 16
            implicitHeight: 16
            Spinner { anchors.centerIn: parent; size: 14; visible: row.busy; running: visible }
            Rectangle {
                id: dot
                anchors.centerIn: parent
                visible: !row.busy
                width: 10
                height: 10
                radius: height / 2
                color: row.tone
                // connecting: the dot breathes until the local port answers
                SequentialAnimation on opacity {
                    running: row.status === "starting" && dot.visible
                    loops: Animation.Infinite
                    onRunningChanged: if (!running) dot.opacity = 1
                    NumberAnimation { to: 0.35; duration: 600 }
                    NumberAnimation { to: 1; duration: 600 }
                }
            }
            Tooltip { shown: dotArea.containsMouse; text: row.stateText }
            MouseArea { id: dotArea; anchors.fill: parent; hoverEnabled: true }
        }
        ColumnLayout {
            Layout.fillWidth: true
            Layout.preferredWidth: 1
            Layout.minimumWidth: 140
            spacing: 2
            RowLayout {
                id: nameRow
                Layout.fillWidth: true
                spacing: Theme.space2
                Text {
                    // its own width up to what the badge leaves (a fillWidth text next to a filler elides early)
                    Layout.maximumWidth: Math.max(40, nameRow.width - stateBadge.implicitWidth - Theme.space2)
                    text: row.name
                    elide: Text.ElideRight
                    color: Theme.foreground
                    font.pixelSize: Theme.fontBody
                    font.weight: Font.Medium
                }
                Badge { id: stateBadge; text: row.stateText; tone: row.status === "running" ? "success" : row.status === "failed" ? "danger" : row.status === "starting" ? "warning" : "neutral" }
                Item { Layout.fillWidth: true }
            }
            Text {
                Layout.fillWidth: true
                visible: row.adoptedUnit.length > 0 || row.note.length > 0
                text: row.adoptedUnit.length > 0 ? "接管自 " + row.adoptedUnit : row.note
                elide: Text.ElideRight
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontCaption
            }
        }
        ColumnLayout {
            Layout.preferredWidth: 176
            Layout.minimumWidth: 176
            Layout.maximumWidth: 176
            spacing: 2
            Caption { text: "本机" }
            RowLayout {
                Layout.fillWidth: true
                spacing: 2
                Mono { text: row.localAddress; color: row.enabled ? Theme.foreground : Theme.mutedForeground }
                IconButton {
                    iconName: "copy"; size: 22; iconSize: 12; tip: "复制本机地址"
                    onClicked: backend.copyText(row.localAddress, "本机地址")
                }
                Item { Layout.fillWidth: true }
            }
        }
        ColumnLayout {
            Layout.preferredWidth: 140
            Layout.minimumWidth: 140
            Layout.maximumWidth: 140
            spacing: 2
            Caption { text: "远端" }
            Mono { text: row.remoteAddress }
        }
        ColumnLayout {
            Layout.preferredWidth: 150
            Layout.minimumWidth: 150
            Layout.maximumWidth: 150
            spacing: 2
            Caption { text: "经 SSH" }
            Mono { text: row.target }
        }
        ToggleSwitch {
            // the daemon's state drives it: a click asks, the row follows the answer
            checkable: false
            checked: row.enabled
            enabled: !row.busy
            onClicked: clientForwards.setEnabled(row.rowId, !row.enabled)
            Tooltip { shown: parent.hovered; text: row.enabled ? "关闭: 停止 ssh, 本机端口不再监听" : "打开: hx-pxyd 启动 ssh" }
        }
        IconButton {
            iconName: "refresh-cw"; size: 28; iconSize: 14; tip: "立即重启 ssh (跳过退避)"
            enabled: row.enabled && !row.busy
            onClicked: clientForwards.restart(row.rowId)
        }
        IconButton {
            iconName: "pencil"; size: 28; iconSize: 14; tip: "编辑"
            enabled: !row.busy
            onClicked: row.editAsked(row.rowId)
        }
        IconButton {
            visible: row.adoptedUnit.length > 0
            iconName: "rotate-ccw"; size: 28; iconSize: 14; tip: "交还给 systemd 单元 " + row.adoptedUnit
            enabled: !row.busy
            onClicked: row.releaseAsked(row.rowId, row.name, row.adoptedUnit)
        }
        IconButton {
            iconName: "trash-2"; size: 28; iconSize: 14; tip: "删除"
            enabled: !row.busy
            onClicked: row.removeAsked(row.rowId, row.name)
        }
    }
    Text {
        Layout.fillWidth: true
        Layout.leftMargin: 16 + Theme.space3
        text: row.detailText
        wrapMode: Text.Wrap
        maximumLineCount: 2
        elide: Text.ElideRight
        color: row.status === "failed" ? Theme.destructive : Theme.mutedForeground
        font.family: row.status === "failed" ? Theme.fontMono : Theme.fontSans
        font.pixelSize: Theme.fontSmall
    }
}

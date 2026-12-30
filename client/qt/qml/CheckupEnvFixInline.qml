// 一键体检 (#190): the 修复环境 preview right under the red link that asked for it, so 修复 is one dialog, not two.
// The same envFix as 设置 · 修复环境 (GET /envfix, docs/CLIENT_API.md §3.9): only the rows the daemon runs have a
// switch; what is the person's own or another program's shows its command to copy. 修复所选 runs the ticked ids,
// then `fixed` asks the checkup to run again. 撤销 and the backups stay in the full dialog (`openFull`).
import QtQuick
import QtQuick.Layouts
import HxUi

ColumnLayout {
    id: box
    readonly property var fx: envFix
    readonly property bool idle: fx.busy.length === 0
    property bool wasApplied: fx.applied
    signal fixed()
    signal openFull()

    spacing: Theme.space2

    Connections {
        target: box.fx
        function onChanged() {
            if (box.fx.applied && !box.wasApplied) box.fixed();
            box.wasApplied = box.fx.applied;
        }
    }

    component Command: RowLayout {
        property string command
        Layout.fillWidth: true
        visible: command.length > 0
        spacing: Theme.space1
        Text {
            Layout.fillWidth: true
            text: parent.command
            color: Theme.mutedForeground
            font.family: Theme.fontMono
            font.pixelSize: Theme.fontCaption
            elide: Text.ElideMiddle
        }
        IconButton { iconName: "copy"; size: 24; iconSize: 14; tip: "复制命令"; onClicked: backend.copyText(parent.command, "修复命令") }
    }

    RowLayout {
        visible: !box.idle
        spacing: Theme.space2
        Spinner { size: 14; running: parent.visible }
        Text {
            text: box.fx.busy === "apply" ? "正在修复…" : "正在找残留…"
            color: Theme.mutedForeground
            font.pixelSize: Theme.fontSmall
        }
    }

    Text {
        Layout.fillWidth: true
        visible: box.fx.previewed && box.idle && !box.fx.applied && box.fx.actions.length === 0
        text: "没有发现 hx-pxy 能清理的残留"
        color: Theme.mutedForeground
        font.pixelSize: Theme.fontSmall
    }

    Repeater {
        model: box.fx.applied ? box.fx.results : box.fx.actions
        delegate: RowLayout {
            id: row
            required property var modelData
            readonly property bool result: box.fx.applied
            Layout.fillWidth: true
            spacing: Theme.space2
            ToggleSwitch {
                Layout.alignment: Qt.AlignTop
                visible: !row.result && row.modelData.runnable
                checked: !row.result && row.modelData.checked
                enabled: box.idle
                onToggled: box.fx.setChecked(row.modelData.id, checked)
            }
            Badge {
                Layout.alignment: Qt.AlignTop
                visible: row.result || !row.modelData.runnable
                text: row.result ? row.modelData.statusLabel : row.modelData.privilegeLabel
                tone: row.result ? (row.modelData.status === "done" ? "success" : row.modelData.status === "failed" ? "danger" : "neutral") : "neutral"
            }
            ColumnLayout {
                Layout.fillWidth: true
                spacing: 2
                Text {
                    Layout.fillWidth: true
                    text: row.modelData.summary
                    color: row.result || row.modelData.runnable ? Theme.foreground : Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall
                    wrapMode: Text.Wrap
                }
                Text {
                    Layout.fillWidth: true
                    visible: row.result && row.modelData.error.length > 0
                    text: row.result ? row.modelData.error : ""
                    color: Theme.destructive
                    font.pixelSize: Theme.fontCaption
                    wrapMode: Text.Wrap
                }
                Command { command: row.result || !row.modelData.runnable ? row.modelData.manual : "" }
            }
        }
    }

    Text {
        Layout.fillWidth: true
        visible: box.fx.error.length > 0
        text: box.fx.error
        color: Theme.destructive
        font.pixelSize: Theme.fontSmall
        wrapMode: Text.Wrap
    }

    RowLayout {
        spacing: Theme.space2
        Button {
            visible: !box.fx.applied
            size: "sm"
            kind: "primary"
            iconName: "zap"
            text: box.fx.checkedCount > 0 ? "修复所选 (" + box.fx.checkedCount + ")" : "修复所选"
            loading: box.fx.busy === "apply"
            enabled: box.idle && box.fx.checkedCount > 0
            onClicked: box.fx.apply()
        }
        Button {
            size: "sm"
            kind: "ghost"
            iconName: "shield"
            text: "备份与撤销…"
            onClicked: box.openFull()
        }
    }
}

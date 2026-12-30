// 修复环境 (#163): what a crash or a switched client left behind, as hx-pxyd's preview lists it (GET /envfix). Only
// the rows the daemon runs itself have a switch; root rows and what belongs to another client (Clash Verge) are
// greyed with their manual command to copy. 执行 sends exactly the ticked ids, then the results and the backups,
// each with 撤销. Nothing here decides what is runnable: that is the daemon's `privilege` (docs/CLIENT_API.md §3.9).
//   EnvFixDialog { id: dlg }   dlg.openPreview()
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    readonly property var fx: envFix
    readonly property bool idle: fx.busy.length === 0

    function openPreview() {
        open();
        fx.preview();
    }
    function toneOf(status) {
        return status === "done" ? "success" : status === "gone" ? "neutral" : status === "failed" ? "danger" : "warning";
    }

    title: "修复环境"
    text: "清理 hx-pxy 自己在崩溃或切换客户端后留下的残留; 每项改动前先备份, 可撤销; Clash Verge 的端口, 路由与进程只报告, 不动"
    iconName: "shield"
    dialogWidth: 680

    // one command a person runs, greyed like its row, with a copy button that stays usable
    component ManualCommand: RowLayout {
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
        IconButton { iconName: "copy"; size: 24; iconSize: 14; tip: "复制命令"; onClicked: backend.copyText(parent.command, "手动命令") }
    }

    component SectionLabel: Text {
        Layout.fillWidth: true
        Layout.topMargin: Theme.space2
        color: Theme.foreground
        font.pixelSize: Theme.fontSmall
        font.weight: Font.DemiBold
    }

    Flickable {
        id: flick
        Layout.fillWidth: true
        Layout.preferredHeight: Math.min(body.implicitHeight, dlg.host ? dlg.host.height - 260 : 520)
        contentHeight: body.implicitHeight
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        B.ScrollBar.vertical: ScrollBar {}

        ColumnLayout {
            id: body
            width: flick.width - 14
            spacing: Theme.space2

            RowLayout {
                visible: dlg.fx.busy === "preview" || dlg.fx.busy === "apply"
                spacing: Theme.space2
                Spinner { size: 14; running: parent.visible }
                Text {
                    text: dlg.fx.busy === "apply" ? "正在执行…" : "正在检测…"
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall
                }
            }

            Text {
                Layout.fillWidth: true
                visible: dlg.fx.previewed && dlg.fx.actions.length === 0 && dlg.idle
                text: "没有发现残留"
                color: Theme.success
                font.pixelSize: Theme.fontBody
            }

            Repeater {
                model: dlg.fx.applied ? [] : dlg.fx.actions
                delegate: RowLayout {
                    id: row
                    required property var modelData
                    Layout.fillWidth: true
                    spacing: Theme.space3
                    ToggleSwitch {
                        Layout.alignment: Qt.AlignTop
                        visible: row.modelData.runnable
                        checked: row.modelData.checked
                        enabled: dlg.idle
                        onToggled: dlg.fx.setChecked(row.modelData.id, checked)
                    }
                    Item { visible: !row.modelData.runnable; implicitWidth: 38; implicitHeight: 22 }
                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 2
                        opacity: row.modelData.runnable ? 1 : 0.6
                        RowLayout {
                            spacing: Theme.space2
                            Badge { text: row.modelData.kindLabel; tone: "info" }
                            Badge { text: row.modelData.privilegeLabel; tone: row.modelData.runnable ? "brand" : "neutral" }
                            Badge { visible: row.modelData.runnable && !row.modelData.undoable; text: "不能撤销"; tone: "warning" }
                        }
                        Text {
                            Layout.fillWidth: true
                            text: row.modelData.summary
                            color: row.modelData.runnable ? Theme.foreground : Theme.mutedForeground
                            font.pixelSize: Theme.fontSmall
                            wrapMode: Text.Wrap
                        }
                        Text {
                            Layout.fillWidth: true
                            text: row.modelData.target
                            color: Theme.textFaint
                            font.family: Theme.fontMono
                            font.pixelSize: Theme.fontCaption
                            elide: Text.ElideMiddle
                        }
                        ManualCommand { command: row.modelData.runnable ? "" : row.modelData.manual }
                    }
                }
            }

            SectionLabel {
                visible: dlg.fx.applied
                text: dlg.fx.results.length === 0 ? "没有执行任何项" : "执行结果" + (dlg.fx.backupId.length > 0 ? " · 已备份为 " + dlg.fx.backupId : " · 没有改动, 未留备份")
            }
            Repeater {
                model: dlg.fx.applied ? dlg.fx.results : []
                delegate: RowLayout {
                    id: res
                    required property var modelData
                    Layout.fillWidth: true
                    spacing: Theme.space3
                    Badge { Layout.alignment: Qt.AlignTop; text: res.modelData.statusLabel; tone: dlg.toneOf(res.modelData.status) }
                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 2
                        Text {
                            Layout.fillWidth: true
                            text: res.modelData.summary
                            color: Theme.foreground
                            font.pixelSize: Theme.fontSmall
                            wrapMode: Text.Wrap
                        }
                        Text {
                            Layout.fillWidth: true
                            visible: res.modelData.error.length > 0
                            text: res.modelData.error
                            color: Theme.destructive
                            font.pixelSize: Theme.fontCaption
                            wrapMode: Text.Wrap
                        }
                        ManualCommand { command: res.modelData.manual }
                    }
                }
            }

            SectionLabel {
                visible: dlg.fx.backups.length > 0
                text: "备份"
            }
            Repeater {
                model: dlg.fx.backups
                delegate: RowLayout {
                    id: bk
                    required property var modelData
                    Layout.fillWidth: true
                    spacing: Theme.space3
                    ColumnLayout {
                        Layout.fillWidth: true
                        spacing: 2
                        Text {
                            text: bk.modelData.createdAt + " · " + bk.modelData.entries.length + " 项"
                            color: Theme.foreground
                            font.pixelSize: Theme.fontSmall
                        }
                        Text {
                            Layout.fillWidth: true
                            text: bk.modelData.entries.join("; ")
                            color: Theme.mutedForeground
                            font.pixelSize: Theme.fontCaption
                            elide: Text.ElideRight
                        }
                    }
                    Badge { visible: bk.modelData.undone; text: "已撤销 " + bk.modelData.undoneAt; tone: "neutral" }
                    Button {
                        visible: !bk.modelData.undone
                        size: "sm"
                        iconName: "rotate-ccw"
                        text: "撤销"
                        loading: dlg.fx.busy === "undo"
                        enabled: dlg.idle
                        onClicked: dlg.fx.undo(bk.modelData.id)
                    }
                }
            }
        }
    }

    Text {
        Layout.fillWidth: true
        visible: dlg.fx.notice.length > 0 || dlg.fx.error.length > 0
        text: dlg.fx.error.length > 0 ? dlg.fx.error : dlg.fx.notice
        color: dlg.fx.error.length > 0 ? Theme.destructive : Theme.success
        font.pixelSize: Theme.fontSmall
        wrapMode: Text.Wrap
    }

    buttons: [
        Button {
            iconName: "refresh-cw"
            text: "重新检测"
            enabled: dlg.idle && backend.connected
            onClicked: dlg.fx.preview()
        },
        Button {
            visible: !dlg.fx.applied
            kind: "primary"
            iconName: "zap"
            text: dlg.fx.checkedCount > 0 ? "修复所选 (" + dlg.fx.checkedCount + ")" : "修复所选"
            loading: dlg.fx.busy === "apply"
            enabled: dlg.idle && dlg.fx.checkedCount > 0
            onClicked: dlg.fx.apply()
        },
        Button { text: "关闭"; onClicked: dlg.close() }
    ]
}

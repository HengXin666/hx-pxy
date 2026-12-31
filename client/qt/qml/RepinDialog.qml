// 改钉预览 (docs/CLIENT_API.md §3.10.1): every enabled listener whose pinned node a subscription retired, the old node,
// and the live node of the same region it would move to. Rows with a replacement start ticked; 改钉所选 moves only
// the ticked ones (one apply, rolled back whole on failure). Rows with no replacement (a JP node after the last JP
// node left, a bare IP) say why and start unticked; ticking them and 删除所选 deletes those listeners after a confirm.
// Opened by the checkup's repin_listeners 修复 and the 中转 page banner. State lives in listenerRepin (C++).
//   RepinDialog { id: dlg }   dlg.openPreview()
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    readonly property var rp: listenerRepin
    readonly property bool idle: rp.busy.length === 0
    readonly property var repinRows: rp.rows.filter(r => r.repinnable)
    readonly property var strandedRows: rp.rows.filter(r => !r.repinnable)
    readonly property var blankRow: ({ id: "", name: "", checked: false, repinnable: false, region: "", oldNode: "", newNode: "", oldStateLabel: "", reasonLabel: "" })
    signal changedPins()

    function openPreview() {
        open();
        rp.refresh();
    }
    // screenshot overview-checkup-repin: tick the first stranded row too, so both buttons show a count
    function demoTickStranded() {
        for (const r of rp.rows)
            if (!r.repinnable) { rp.setChecked(r.id, true); return; }
    }
    // screenshot relay-repin: untick one row once the plan is in, so the section's select-all shows partial
    function demoUntickOne() { demoUntick.start(); }
    Timer { id: demoUntick; interval: 600; onTriggered: if (dlg.repinRows.length > 1) dlg.rp.setChecked(dlg.repinRows[1].id, false) }

    title: "重新钉监听器"
    text: "这些代理服务钉住的节点已被订阅下线或删掉, 编译时已摘除, 现在不承载流量。勾选要改钉的; 没有同地区替代的可以删掉"
    iconName: "route"
    dialogWidth: 720

    // a section's select-all: partial while only some of its rows are ticked; a click from partial ticks them all
    component Header: CheckBox {
        property string label
        property int count
        property int ticked
        signal toggleAll(bool on)
        Layout.topMargin: Theme.space2
        visible: count > 0
        enabled: dlg.idle
        text: label + " · " + count
        font.pixelSize: Theme.fontSmall
        font.weight: Font.DemiBold
        checkState: ticked === 0 ? Qt.Unchecked : ticked === count ? Qt.Checked : Qt.PartiallyChecked
        onToggled: toggleAll(checked)
    }

    // rows are looked up by index so a tick does not rebuild the delegates and the check mark can draw in
    component PinRow: RowLayout {
        id: row
        required property int index
        property var rows: []
        readonly property var modelData: rows[index] || dlg.blankRow
        Layout.fillWidth: true
        spacing: Theme.space3
        CheckBox {
            Layout.preferredWidth: 166
            text: row.modelData.name
            font.pixelSize: Theme.fontSmall
            font.weight: Font.DemiBold
            checked: row.modelData.checked
            enabled: dlg.idle
            onToggled: dlg.rp.setChecked(row.modelData.id, checked)
        }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 2
            RowLayout {
                Layout.fillWidth: true
                spacing: Theme.space1
                Text {
                    Layout.maximumWidth: 220
                    text: row.modelData.oldNode
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontCaption
                    font.strikeout: true
                    elide: Text.ElideRight
                }
                Badge { text: row.modelData.oldStateLabel; tone: "neutral" }
                Icon { name: "arrow-right"; size: 14; color: row.modelData.repinnable ? Theme.success : Theme.textFaint }
                Text {
                    Layout.fillWidth: true
                    text: row.modelData.repinnable ? row.modelData.newNode : "无替代"
                    color: row.modelData.repinnable ? Theme.foreground : Theme.warning
                    font.pixelSize: Theme.fontCaption
                    font.weight: row.modelData.repinnable ? Font.Normal : Font.DemiBold
                    elide: Text.ElideRight
                }
            }
            Text {
                Layout.fillWidth: true
                visible: !row.modelData.repinnable
                text: row.modelData.reasonLabel + (row.modelData.region.length > 0 ? " (" + row.modelData.region + ")" : "")
                      + " · 可以到「中转」手动换节点, 或勾选后删除"
                color: Theme.textFaint
                font.pixelSize: Theme.fontCaption
                wrapMode: Text.Wrap
            }
        }
        Badge { visible: row.modelData.region.length > 0 && row.modelData.repinnable; text: row.modelData.region; tone: "info" }
    }

    Flickable {
        id: flick
        Layout.fillWidth: true
        Layout.preferredHeight: Math.min(body.implicitHeight, dlg.host ? dlg.host.height - 280 : 480)
        contentHeight: body.implicitHeight
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        B.ScrollBar.vertical: ScrollBar {}

        ColumnLayout {
            id: body
            width: flick.width - 14
            spacing: Theme.space2

            RowLayout {
                visible: dlg.rp.busy === "load" && !dlg.rp.loaded
                spacing: Theme.space2
                Spinner { size: 14; running: parent.visible }
                Text { text: "正在读取…"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
            }
            Text {
                Layout.fillWidth: true
                visible: dlg.rp.loaded && dlg.rp.rows.length === 0
                text: "没有钉在已下线节点上的监听器"
                color: Theme.success
                font.pixelSize: Theme.fontBody
            }

            Header {
                label: "可改钉到同地区节点"
                count: dlg.rp.repinnableCount
                ticked: dlg.rp.checkedRepinCount
                onToggleAll: on => dlg.rp.checkAllRepinnable(on)
            }
            Repeater {
                model: dlg.repinRows.length
                delegate: PinRow { rows: dlg.repinRows }
            }
            Header {
                label: "没有替代"
                count: dlg.rp.strandedCount
                ticked: dlg.rp.checkedDeleteCount
                onToggleAll: on => dlg.rp.checkAllStranded(on)
            }
            Repeater {
                model: dlg.strandedRows.length
                delegate: PinRow { rows: dlg.strandedRows }
            }
        }
    }

    Text {
        Layout.fillWidth: true
        visible: dlg.rp.error.length > 0
        text: dlg.rp.error
        color: Theme.destructive
        font.pixelSize: Theme.fontSmall
        wrapMode: Text.Wrap
    }

    Connections {
        target: dlg.rp
        function onDone(message) { backend.toast(message, false); dlg.changedPins(); }
    }

    ConfirmDialog {
        id: confirmDelete
        title: "删除 " + dlg.rp.checkedDeleteCount + " 个监听器"
        text: "删除后端口不再监听, 分享链接失效, 不能撤销:\n" + dlg.rp.checkedDeleteNames.join(", ")
        confirmText: "删除"
        danger: true
        onAccepted: dlg.rp.deleteChecked()
    }

    buttons: [
        Button {
            visible: dlg.rp.strandedCount > 0
            kind: "secondary"
            iconName: "trash-2"
            text: dlg.rp.checkedDeleteCount > 0 ? "删除所选 (" + dlg.rp.checkedDeleteCount + ")" : "删除所选"
            loading: dlg.rp.busy === "delete"
            enabled: dlg.idle && dlg.rp.checkedDeleteCount > 0
            onClicked: confirmDelete.open()
        },
        Button {
            kind: "primary"
            iconName: "route"
            text: dlg.rp.checkedRepinCount > 0 ? "改钉所选 (" + dlg.rp.checkedRepinCount + ")" : "改钉所选"
            loading: dlg.rp.busy === "repin"
            enabled: dlg.idle && dlg.rp.checkedRepinCount > 0
            onClicked: dlg.rp.repinChecked()
        },
        Button { text: "关闭"; onClicked: dlg.close() }
    ]
}

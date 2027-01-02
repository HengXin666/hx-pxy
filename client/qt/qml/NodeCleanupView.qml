// 节点池 · 清理 (docs/CLIENT_API.md §3.3.2, docs/SUBSCRIPTIONS.md, #260): 生成清理计划 lists each dead node with its
// action, reason and origin; `remove` entries start ticked, held-back ones (referenced, recent traffic) cannot be ticked.
// 源头删除 is offered only where the source can delete (a fleet CF Worker, a WsPxy session) and is irreversible, so the
// confirm dialog names those separately. After the confirm every row shows what happened (local / source). 已删除 lists
// the tombstones with 恢复. State lives in nodeCleanup (C++).
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Item {
    id: view
    readonly property var nc: nodeCleanup
    readonly property var blank: ({ id: "", name: "", protocol: "", reasonText: "", action: "", actionText: "", removable: false,
                                    originText: "", sourceKindText: "", sourceDetail: "", sourceDeletable: false, detail: "",
                                    checked: false, sourceDelete: false, hasResult: false, localText: "", localTone: "neutral",
                                    sourceText: "", sourceTone: "neutral", error: "" })
    function closeOverlays() { confirmDlg.close(); }

    // screenshots: nodes-cleanup (plan in, one 源头删除 ticked), nodes-cleanup-confirm (the dialog),
    // nodes-cleanup-done (confirmed: per-entry results, the new tombstones)
    // nodes-cleanup-deleted: confirmed, scrolled down to 已删除
    property string demoStep: ""
    property bool demoScroll: false
    function demo(name) {
        demoStep = name;
        demoScroll = name === "nodes-cleanup-deleted";
        flick.contentY = 0;
        nc.clearPlan();
        nc.makePlan();
        nc.loadTombstones();
    }
    Connections {
        target: view.nc
        function onChanged() {
            if (view.demoStep.length === 0 || !view.nc.hasPlan || view.nc.confirmed) return;
            const step = view.demoStep;
            view.demoStep = "";
            for (const e of view.nc.entries) if (e.sourceDeletable) view.nc.setSourceDelete(e.id, true);
            if (step === "nodes-cleanup-confirm") confirmDlg.open();
            if (step === "nodes-cleanup-done" || step === "nodes-cleanup-deleted") view.nc.confirm();
        }
        function onTombstonesChanged() { if (view.demoScroll && view.nc.confirmed) demoScrollTimer.start(); }
    }
    Timer {
        id: demoScrollTimer
        interval: 300
        onTriggered: { view.demoScroll = false; flick.contentY = Math.max(0, flick.contentHeight - flick.height); }
    }

    onVisibleChanged: if (visible) nc.loadTombstones()

    Flickable {
        id: flick
        anchors.fill: parent
        contentHeight: body.implicitHeight
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        B.ScrollBar.vertical: ScrollBar {}

        ColumnLayout {
            id: body
            width: flick.width
            spacing: Theme.space4

            Text {
                Layout.fillWidth: true
                wrapMode: Text.WordWrap
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
                text: "失效节点 = 连续探测失败 5 次以上且出现超过 72 小时, 或退役超过 72 小时的节点。先生成清理计划 (只读, 10 分钟内有效), "
                      + "勾选后确认才删除; 删除的节点进「已删除」, 可以恢复, 订阅刷新也不会再把它加回来。被组或监听器引用, 近 7 天有流量的不清。"
            }

            RowLayout {
                Layout.fillWidth: true
                spacing: Theme.space2
                Button {
                    kind: view.nc.hasPlan ? "secondary" : "primary"; size: "sm"; iconName: "sparkles"
                    text: view.nc.hasPlan ? "重新生成" : "生成清理计划"
                    loading: view.nc.busy === "plan"
                    enabled: view.nc.busy.length === 0
                    onClicked: view.nc.makePlan()
                }
                Text {
                    Layout.fillWidth: true
                    text: view.nc.confirmed ? "已确认: " + view.nc.resultText : view.nc.planText
                    color: view.nc.confirmed ? Theme.success : Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall
                    font.weight: view.nc.confirmed ? Font.DemiBold : Font.Normal
                    elide: Text.ElideRight
                }
                Button {
                    visible: view.nc.hasPlan && !view.nc.confirmed
                    kind: "danger"; size: "sm"; iconName: "trash-2"
                    text: "清理所选 " + view.nc.checkedCount + " 个"
                    loading: view.nc.busy === "confirm"
                    enabled: view.nc.checkedCount > 0 && view.nc.busy.length === 0
                    onClicked: confirmDlg.open()
                }
                Button {
                    visible: view.nc.hasPlan
                    kind: "ghost"; size: "sm"; text: "收起"
                    onClicked: view.nc.clearPlan()
                }
            }

            Banner { Layout.fillWidth: true; shown: view.nc.error.length > 0; tone: "error"; text: view.nc.error }

            Card {
                Layout.fillWidth: true
                visible: view.nc.hasPlan && view.nc.entries.length > 0
                padding: Theme.space4
                title: "清理计划"
                subtitle: view.nc.removableCount + " 个可清理 · 源头删除只对能在源头删的条目给勾选, 且不可撤销"
                actions: [
                    CheckBox {
                        visible: !view.nc.confirmed && view.nc.removableCount > 0
                        text: "全选可清理"
                        font.pixelSize: Theme.fontSmall
                        checkState: view.nc.checkedCount === 0 ? Qt.Unchecked
                                  : view.nc.checkedCount === view.nc.removableCount ? Qt.Checked : Qt.PartiallyChecked
                        onToggled: view.nc.checkAll(checked)
                    }
                ]
                Repeater {
                    model: view.nc.entries.length
                    delegate: EntryRow {}
                }
            }

            Item {
                Layout.fillWidth: true
                implicitHeight: 180
                visible: view.nc.hasPlan && view.nc.entries.length === 0
                EmptyState {
                    anchors.centerIn: parent
                    iconName: "circle-check"
                    title: "没有失效节点"
                    text: "节点池里没有达到判死条件的节点"
                }
            }

            Card {
                Layout.fillWidth: true
                padding: Theme.space4
                title: "已删除"
                subtitle: view.nc.tombstones.length > 0
                          ? view.nc.tombstones.length + " 个 · 恢复后回到「待检测」重新探测; 源头已删的恢复后多半仍连不上"
                          : "清理确认后删除的节点在这里, 可以恢复"
                Repeater {
                    model: view.nc.tombstones
                    delegate: RowLayout {
                        id: tomb
                        required property var modelData
                        required property int index
                        Layout.fillWidth: true
                        spacing: Theme.space3
                        Text {
                            Layout.fillWidth: true
                            text: tomb.modelData.name
                            color: Theme.foreground
                            font.pixelSize: Theme.fontBody
                            elide: Text.ElideRight
                        }
                        Text { Layout.preferredWidth: 80; text: tomb.modelData.protocol; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall; font.family: Theme.fontMono }
                        Badge { text: tomb.modelData.reasonText }
                        Badge { visible: tomb.modelData.sourceText.length > 0; text: tomb.modelData.sourceText; tone: tomb.modelData.sourceGone ? "danger" : "neutral" }
                        Text { Layout.preferredWidth: 86; text: tomb.modelData.deletedText; color: Theme.textFaint; font.pixelSize: Theme.fontCaption; horizontalAlignment: Text.AlignRight }
                        Button {
                            size: "sm"; kind: "secondary"; iconName: "rotate-ccw"; text: "恢复"
                            tip: tomb.modelData.sourceGone ? "源头已删除, 恢复的只是本地记录" : "以原 id 恢复为待检测"
                            enabled: view.nc.busy.length === 0
                            onClicked: view.nc.restore(tomb.modelData.id)
                        }
                    }
                }
            }
            Item { Layout.preferredHeight: Theme.space2 }
        }
    }

    // one plan entry, looked up by index so a tick does not rebuild the delegates
    component EntryRow: ColumnLayout {
        id: row
        required property int index
        readonly property var e: view.nc.entries[index] || view.blank
        Layout.fillWidth: true
        spacing: Theme.space1

        Rectangle { Layout.fillWidth: true; implicitHeight: 1; color: Theme.border; visible: row.index > 0 }
        RowLayout {
            Layout.fillWidth: true
            Layout.topMargin: Theme.space1
            spacing: Theme.space3
            // after the confirm the row reads as a result, not as a disabled choice
            Text {
                Layout.preferredWidth: 230
                visible: view.nc.confirmed
                text: row.e.name
                color: Theme.foreground
                font.pixelSize: Theme.fontBody
                font.weight: Font.DemiBold
                elide: Text.ElideRight
            }
            CheckBox {
                Layout.preferredWidth: 230
                visible: !view.nc.confirmed
                text: row.e.name
                font.pixelSize: Theme.fontBody
                font.weight: Font.DemiBold
                checked: row.e.checked
                enabled: row.e.removable && !view.nc.confirmed && view.nc.busy.length === 0
                onToggled: view.nc.setChecked(row.e.id, checked)
            }
            Text { Layout.preferredWidth: 72; text: row.e.protocol; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall; font.family: Theme.fontMono }
            Badge { visible: !row.e.hasResult; text: row.e.actionText; tone: row.e.removable ? "warning" : "neutral" }
            Badge { text: row.e.reasonText; tone: "neutral" }
            Badge { text: row.e.originText; tone: "info" }
            Item { Layout.fillWidth: true }
            // before the confirm: the 源头删除 tick where the source can delete; after: what happened
            CheckBox {
                visible: row.e.sourceDeletable && !row.e.hasResult
                text: "源头删除"
                font.pixelSize: Theme.fontSmall
                checked: row.e.sourceDelete
                enabled: row.e.removable && !view.nc.confirmed && view.nc.busy.length === 0
                onToggled: view.nc.setSourceDelete(row.e.id, checked)
            }
            Badge { visible: row.e.hasResult; text: row.e.localText; tone: row.e.localTone; dot: true }
            Badge { visible: row.e.hasResult && row.e.sourceText.length > 0; text: row.e.sourceText; tone: row.e.sourceTone }
        }
        Text {
            Layout.fillWidth: true
            Layout.leftMargin: view.nc.confirmed ? 0 : 26
            text: row.e.detail + (row.e.detail.length > 0 ? " · " : "") + "源头: " + row.e.sourceKindText
                  + (row.e.sourceDetail.length > 0 ? " (" + row.e.sourceDetail + ")" : "")
            color: Theme.textFaint
            font.pixelSize: Theme.fontCaption
            elide: Text.ElideRight
        }
        Text {
            Layout.fillWidth: true
            Layout.leftMargin: view.nc.confirmed ? 0 : 26
            visible: row.e.error.length > 0
            text: "源头删除失败: " + row.e.error + " · 本地已删除"
            color: Theme.destructive
            font.pixelSize: Theme.fontCaption
            wrapMode: Text.Wrap
        }
    }

    ConfirmDialog {
        id: confirmDlg
        title: "确认清理"
        iconName: "trash-2"
        danger: true
        dialogWidth: 520
        confirmText: "删除 " + view.nc.checkedCount + " 个"
        text: {
            const names = view.nc.checkedNames, src = view.nc.sourceDeleteNames;
            const list = n => n.slice(0, 6).join(", ") + (n.length > 6 ? " 等 " + n.length + " 个" : "");
            let t = "从节点池删除 " + names.length + " 个节点: " + list(names) + "。\n本地删除会留下记录, 可在「已删除」里恢复。";
            if (src.length > 0)
                t += "\n\n其中 " + src.length + " 个同时在源头删除 (不可撤销): " + list(src)
                     + "。CF Worker 会删掉整个 Worker, 即该渠道的全部节点。";
            return t + "\n\n确认时会逐条复核, 已恢复, 被引用或近期有流量的会跳过。";
        }
        onAccepted: view.nc.confirm()
    }
}

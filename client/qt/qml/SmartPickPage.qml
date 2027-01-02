// 智能选配 (docs/CLIENT_API.md §3.15, #254): one card per purpose (默认出口, AI, 流媒体, 干净住宅…), one row per region
// slot. A slot turned on makes the purpose's select group stay on the highest-scoring node of that region (延迟 35%,
// 网速 40%, 纯净 25%); only one region per purpose, so turning one on turns the others off. A group the user picked by
// hand is pinned: the slot keeps scoring but never moves it until 取消钉住. State lives in smartPick (C++).
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page
    function closeOverlays() {}
    // smart-pick: the top (默认出口 on); smart-pick-more: scrolled down to AI (a challenger) and the pinned purpose
    function demo(name) {
        contentY = 0;
        smartPick.refresh();
        if (name === "smart-pick-more") demoScroll.start();
    }
    Timer { id: demoScroll; interval: 700; onTriggered: page.contentY = Math.max(0, Math.min(page.contentHeight - page.height, 380)) }

    title: "智能选配"
    subtitle: smartPick.loaded ? smartPick.purposes.length + " 个用途 · " + smartPick.slotCount + " 个槽 · 已打开 " + smartPick.enabledCount + " 个"
                                 + (smartPick.nextText.length > 0 ? " · " + smartPick.nextText : "")
                               : ""
    actions: [
        Button {
            size: "sm"; kind: "ghost"; iconName: "refresh-cw"; text: "刷新"
            loading: smartPick.loading
            onClicked: smartPick.refresh()
        }
    ]

    onVisibleChanged: if (visible) smartPick.refresh()
    Component.onCompleted: smartPick.refresh()

    function scoreTone(total) { return total >= 70 ? "success" : total >= 45 ? "warning" : "danger"; }
    function reasonColor(reason) {
        return reason === "switched_better" || reason === "switched_current_gone" || reason === "restored_pick" ? Theme.success
             : reason === "confirming" || reason === "pinned" ? Theme.brand
             : reason === "switch_failed" || reason === "no_group" || reason === "no_candidates" ? Theme.warning
             : Theme.mutedForeground;
    }

    Text {
        Layout.fillWidth: true
        wrapMode: Text.WordWrap
        color: Theme.mutedForeground
        font.pixelSize: Theme.fontSmall
        text: "按「用途 × 地区」给节点打分, 让该用途的选择组自动停在这个地区分最高的节点; 同一用途同时只开一个地区。"
              + (smartPick.rulesText.length > 0 ? " 规则: " + smartPick.rulesText + "。" : "")
    }

    Banner {
        Layout.fillWidth: true
        tone: "info"
        title: "手选即钉住"
        text: "在「代理」页亲手选过节点的组会被钉住: 智能选配照常打分, 但不替你换, 直到点「取消钉住」。"
    }

    Banner { Layout.fillWidth: true; shown: smartPick.error.length > 0; tone: "error"; text: smartPick.error }

    Repeater {
        model: smartPick.purposes
        delegate: Card {
            id: card
            required property var modelData
            readonly property string firstSlot: modelData.slots.length > 0 ? modelData.slots[0].id : ""
            Layout.fillWidth: true
            title: modelData.purposeLabel
            subtitle: modelData.group.length > 0
                      ? "选择组「" + modelData.group + "」" + (modelData.enabledRegion.length > 0 ? " · 已打开: " + modelData.enabledRegion : " · 未打开")
                      : "当前配置里没有这个用途的选择组"
            actions: [
                Badge { visible: card.modelData.pinned; tone: "info"; iconName: "pin"; text: "已钉住" },
                Button {
                    visible: card.modelData.pinned
                    size: "sm"; kind: "secondary"; iconName: "rotate-ccw"; text: "取消钉住"
                    tip: "忘掉你在「" + card.modelData.group + "」上的手选, 之后由智能选配来选"
                    loading: smartPick.busy === card.firstSlot
                    enabled: smartPick.busy.length === 0
                    onClicked: smartPick.unpin(card.firstSlot)
                }
            ]

            // the region that is on (or was on: a slot whose group is gone) in full
            Repeater {
                model: card.modelData.slots.filter(x => x.enabled)
                delegate: SlotRow {}
            }
            // the other regions as a compact row of switches
            Flow {
                Layout.fillWidth: true
                readonly property var idle: card.modelData.slots.filter(x => !x.enabled)
                visible: idle.length > 0
                spacing: Theme.space2
                Text {
                    height: 30
                    verticalAlignment: Text.AlignVCenter
                    text: card.modelData.slots.some(x => x.enabled) ? "换到别的地区:" : "打开一个地区:"
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall
                }
                Repeater {
                    model: parent.idle
                    delegate: Rectangle {
                        id: chip
                        required property var modelData
                        implicitWidth: chipRow.implicitWidth + Theme.space3 * 2
                        implicitHeight: 30
                        radius: height / 2
                        color: "transparent"
                        border.color: Theme.border
                        RowLayout {
                            id: chipRow
                            anchors.centerIn: parent
                            spacing: Theme.space2
                            ToggleSwitch {
                                scale: 0.8
                                checked: chip.modelData.enabled
                                enabled: chip.modelData.group.length > 0 && smartPick.busy.length === 0
                                onToggled: smartPick.setEnabled(chip.modelData.id, checked)
                            }
                            Text { text: chip.modelData.regionLabel; color: Theme.foreground; font.pixelSize: Theme.fontSmall }
                            Text { text: chip.modelData.candidates + " 个"; color: Theme.textFaint; font.pixelSize: Theme.fontCaption }
                            Spinner { visible: smartPick.busy === chip.modelData.id; size: 12 }
                        }
                    }
                }
            }
        }
    }

    Item {
        Layout.fillWidth: true
        implicitHeight: 240
        visible: smartPick.loaded && smartPick.purposes.length === 0
        EmptyState {
            anchors.centerIn: parent
            iconName: "sparkles"
            title: "没有可选配的用途"
            text: "当前配置里没有入口组或 IP 验货分类组; 做一次 IP 验货后这里会列出 AI, 流媒体等用途"
        }
    }

    // one region slot: the switch, what the last round did, and (when on) the current node's score against the best
    component SlotRow: ColumnLayout {
        id: row
        required property var modelData
        required property int index
        readonly property var s: modelData
        Layout.fillWidth: true
        spacing: Theme.space2


        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space3
            ToggleSwitch {
                checked: row.s.enabled
                enabled: row.s.group.length > 0 && smartPick.busy.length === 0
                onToggled: smartPick.setEnabled(row.s.id, checked)
            }
            Text {
                Layout.preferredWidth: 72
                text: row.s.regionLabel
                color: row.s.enabled ? Theme.foreground : Theme.mutedForeground
                font.pixelSize: Theme.fontBody
                font.weight: row.s.enabled ? Font.DemiBold : Font.Normal
                elide: Text.ElideRight
            }
            Text {
                Layout.fillWidth: true
                text: row.s.reasonText + (row.s.enabled && row.s.roundText.length > 0 ? " · 上次评估 " + row.s.roundText : "")
                color: page.reasonColor(row.s.reason)
                font.pixelSize: Theme.fontSmall
                elide: Text.ElideRight
            }
            Text {
                text: row.s.candidates + " 个候选"
                color: Theme.textFaint
                font.pixelSize: Theme.fontCaption
            }
            Spinner { visible: smartPick.busy === row.s.id; size: 14 }
        }

        // the current node and its breakdown; the best other node and a pending challenger beside it
        RowLayout {
            Layout.fillWidth: true
            Layout.leftMargin: 38 + Theme.space3
            visible: row.s.enabled && (row.s.hasScore || row.s.current.length > 0)
            spacing: Theme.space5
            Score { Layout.fillWidth: true; label: "当前"; b: row.s.score; node: row.s.current; shown: row.s.hasScore }
            Score { Layout.fillWidth: true; label: "最高分"; b: row.s.best; node: row.s.best.node ?? ""; shown: row.s.hasBest; visible: row.s.hasBest }
        }
        ColumnLayout {
            Layout.fillWidth: true
            Layout.leftMargin: 38 + Theme.space3
            visible: row.s.enabled && (row.s.pendingText.length > 0 || row.s.lastSwitchText.length > 0)
            spacing: 2
            RowLayout {
                visible: row.s.pendingText.length > 0
                spacing: Theme.space2
                Icon { name: "clock"; size: 13; color: Theme.brand }
                Text { text: "挑战者: " + row.s.pendingText; color: Theme.foreground; font.pixelSize: Theme.fontSmall }
            }
            RowLayout {
                visible: row.s.lastSwitchText.length > 0
                spacing: Theme.space2
                Icon { name: "repeat"; size: 13; color: Theme.mutedForeground }
                Text {
                    Layout.fillWidth: true
                    text: "上次换节点: " + row.s.lastSwitchText
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall
                    elide: Text.ElideRight
                }
            }
        }
    }

    // a node with its total and the three parts as bars (each part 0..1, its weight beside the name)
    component Score: ColumnLayout {
        id: sc
        property string label
        property string node
        property var b: ({})
        property bool shown: false
        spacing: Theme.space1
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space2
            Text { text: sc.label; color: Theme.textFaint; font.pixelSize: Theme.fontCaption }
            Text {
                Layout.fillWidth: true
                text: sc.node.length > 0 ? sc.node : "—"
                color: Theme.foreground
                font.pixelSize: Theme.fontSmall
                font.weight: Font.DemiBold
                elide: Text.ElideRight
            }
            Badge { visible: sc.shown; tone: page.scoreTone(sc.b.total ?? 0); text: (sc.b.total ?? 0) + " 分" }
        }
        Text {
            visible: sc.shown
            text: (sc.b.delayText ?? "") + " · " + (sc.b.speedText ?? "") + " · " + (sc.b.bandText ?? "")
            color: Theme.mutedForeground
            font.pixelSize: Theme.fontCaption
        }
        RowLayout {
            visible: sc.shown
            Layout.fillWidth: true
            spacing: Theme.space3
            Repeater {
                model: sc.b.parts ?? []
                delegate: ColumnLayout {
                    required property var modelData
                    Layout.fillWidth: true
                    spacing: 2
                    Text {
                        text: modelData.label + " " + Math.round(modelData.value * 100) + "%"
                        color: Theme.mutedForeground
                        font.pixelSize: Theme.fontCaption
                    }
                    ProgressBar {
                        Layout.fillWidth: true
                        value: modelData.value
                        tone: modelData.value >= 0.7 ? "success" : modelData.value >= 0.4 ? "warning" : "danger"
                    }
                }
            }
        }
    }
}

// 节点看板 网速历史: opens at a row's speed cell with the node's stored results (GET /speed/history, at most 10,
// newest first): a bar per result (oldest left, height = median against the fastest), then each result with its
// source, median, slowest destination, video band and the destinations. 测一下 runs one more light test, 完整测 a full
// one with the video destinations.
//   SpeedHistoryPopover { id: hist; speed: ns }   hist.openFor(anchor, row)
import QtQuick
import QtQuick.Layouts
import QtQuick.Controls.Basic as B
import HxUi

B.Popup {
    id: pop
    property var speed             // the page's NodeSpeed
    property bool testBusy: false  // some node's test is running
    readonly property string node: speed ? speed.historyNode : ""
    readonly property var rows: speed ? speed.history : []
    signal testClicked(string node, bool full)

    function openFor(anchor, row) {
        speed.loadHistory(row.name);
        const p = anchor.mapToItem(parent, 0, anchor.height + 4);
        const top = anchor.mapToItem(parent, 0, -4).y;
        height = Math.min(440, parent.height - 16);
        const downward = parent.height - p.y - 8 >= height || parent.height - p.y > top;
        x = Math.max(8, Math.min(p.x + anchor.width - width, parent.width - width - 8));
        y = Math.max(8, Math.min(downward ? p.y : top - height, parent.height - height - 8));
        open();
    }

    parent: B.Overlay.overlay
    width: 420
    height: 440
    padding: Theme.space3
    modal: false
    focus: true
    closePolicy: B.Popup.CloseOnEscape | B.Popup.CloseOnPressOutside
    background: PopupSurface { radius: Theme.radiusLg }
    enter: Transition {
        NumberAnimation { property: "opacity"; from: 0; to: 1; duration: Theme.durFast }
        NumberAnimation { property: "scale"; from: 0.97; to: 1; duration: Theme.durFast; easing.type: Easing.BezierSpline; easing.bezierCurve: Theme.easeOut }
    }
    exit: Transition { NumberAnimation { property: "opacity"; from: 1; to: 0; duration: Theme.durFast } }

    contentItem: ColumnLayout {
        spacing: Theme.space2
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space2
            Icon { name: "gauge"; size: 16; color: Theme.brand }
            Text {
                Layout.fillWidth: true
                text: pop.node
                color: Theme.foreground
                font.pixelSize: Theme.fontBody
                font.weight: Font.DemiBold
                elide: Text.ElideRight
            }
            Button {
                size: "sm"
                kind: "ghost"
                text: "完整测"
                enabled: !pop.testBusy
                tip: "测 4 个目的地, 含 Netflix 与 Google 视频, 最多约 32 MB"
                onClicked: pop.testClicked(pop.node, true)
            }
            Button {
                size: "sm"
                kind: "secondary"
                iconName: "gauge"
                text: pop.speed && pop.speed.testing === pop.node ? "正在测…" : "测一下"
                loading: !!pop.speed && pop.speed.testing === pop.node
                enabled: !pop.testBusy
                onClicked: pop.testClicked(pop.node, false)
            }
            IconButton { size: 24; iconSize: 14; iconName: "x"; tip: "关闭"; onClicked: pop.close() }
        }
        Text {
            Layout.fillWidth: true
            text: "最近 " + pop.rows.length + " 次结果, 手动测与自动抽样都算; 每个节点留最近 10 次"
            visible: pop.rows.length > 0
            color: Theme.mutedForeground
            font.pixelSize: Theme.fontCaption
        }
        // one bar per result, oldest on the left
        Row {
            Layout.fillWidth: true
            Layout.preferredHeight: 48
            visible: pop.rows.length > 1
            spacing: 4
            Repeater {
                model: pop.rows.slice().reverse()
                delegate: Item {
                    required property var modelData
                    width: 24
                    height: 48
                    Rectangle {
                        anchors.bottom: parent.bottom
                        width: parent.width
                        height: Math.max(3, parent.height * modelData.ratio)
                        radius: 3
                        color: modelData.source === "auto" ? Theme.info : Theme.brand
                        opacity: 0.85
                    }
                    HoverHandler { id: barHover }
                    Tooltip { shown: barHover.hovered; text: modelData.when + " " + modelData.sourceLabel + " · 中位 " + modelData.medianText }
                }
            }
        }
        RowLayout {
            Layout.fillWidth: true
            visible: pop.speed && pop.speed.historyLoading && pop.rows.length === 0
            Spinner { size: 14 }
            Text { text: "正在读取…"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        }
        Text {
            Layout.fillWidth: true
            visible: !!pop.speed && pop.speed.historyError.length > 0
            text: pop.speed ? pop.speed.historyError : ""
            color: Theme.destructive
            font.pixelSize: Theme.fontSmall
            wrapMode: Text.Wrap
        }
        EmptyState {
            Layout.fillWidth: true
            Layout.fillHeight: true
            visible: !!pop.speed && !pop.speed.historyLoading && pop.speed.historyError.length === 0 && pop.rows.length === 0
            iconName: "gauge"
            title: "还没测过网速"
            text: "测一下 只测 Cloudflare 与 Apple (最多 2 MB); 完整测 含视频; 结果存下来, 看板按它排序"
        }
        ListView {
            id: list
            Layout.fillWidth: true
            Layout.fillHeight: true
            visible: pop.rows.length > 0
            clip: true
            spacing: Theme.space2
            model: pop.rows
            boundsBehavior: Flickable.StopAtBounds
            delegate: ColumnLayout {
                id: res
                required property var modelData
                required property int index
                width: ListView.view.width
                spacing: 2
                RowLayout {
                    Layout.fillWidth: true
                    spacing: Theme.space2
                    Badge { text: res.modelData.sourceLabel; tone: res.modelData.source === "auto" ? "info" : "brand" }
                    Text {
                        text: res.modelData.medianText
                        color: Theme.foreground
                        font.family: Theme.fontMono
                        font.pixelSize: Theme.fontBody
                        font.weight: Font.DemiBold
                    }
                    Text {
                        text: "最慢 " + res.modelData.minText
                        color: Theme.mutedForeground
                        font.family: Theme.fontMono
                        font.pixelSize: Theme.fontSmall
                    }
                    Badge { text: "视频 " + res.modelData.videoBandLabel; tone: res.modelData.videoBandTone }
                    Item { Layout.fillWidth: true }
                    Text { text: res.modelData.when; color: Theme.mutedForeground; font.pixelSize: Theme.fontCaption }
                }
                Flow {
                    Layout.fillWidth: true
                    spacing: Theme.space2
                    Repeater {
                        model: res.modelData.destinations
                        delegate: Text {
                            required property var modelData
                            text: modelData.label + " " + (modelData.error.length > 0 ? "失败" : modelData.speedText)
                            color: modelData.error.length > 0 ? Theme.destructive : Theme.mutedForeground
                            font.pixelSize: Theme.fontCaption
                        }
                    }
                    Text {
                        text: "用了 " + res.modelData.totalText + (res.modelData.failText.length > 0 ? " · " + res.modelData.failText : "")
                        color: Theme.textFaint
                        font.pixelSize: Theme.fontCaption
                    }
                }
                Rectangle { Layout.fillWidth: true; Layout.topMargin: Theme.space1; implicitHeight: 1; color: Theme.border; visible: res.index < pop.rows.length - 1 }
            }
        }
    }
}

// A proxy group: header (name, kind, current node and its latency, test, expand) and the node grid
import QtQuick
import QtQuick.Layouts

Rectangle {
    id: card

    // First letter or CJK character of the name, skipping leading emoji and symbols
    // (a surrogate pair cut in half renders as U+FFFD).
    function initial() {
        const m = card.name.match(/[A-Za-z0-9\u3400-\u9fff]/)
        return m ? m[0].toUpperCase() : "#"
    }
    required property string name
    required property string type
    required property string now
    required property int nowDelay
    required property string nowDelayText
    required property var nodes
    required property int nodeCount
    required property bool selectable
    required property bool testing
    required property bool expanded

    readonly property string kindText: type === "select" ? "手动选择" : type === "url-test" ? "自动测速"
                                     : type === "fallback" ? "故障转移" : type === "load-balance" ? "负载均衡" : type
    implicitHeight: head.height + (expanded ? grid.height + 14 : 0)
    radius: Theme.radiusXl
    color: Theme.card
    border.color: Theme.border
    clip: true
    Behavior on implicitHeight { NumberAnimation { duration: Theme.durBase; easing.type: Easing.OutCubic } }

    Item {
        id: head
        width: parent.width
        height: 62
        MouseArea {
            anchors.fill: parent
            cursorShape: Qt.PointingHandCursor
            onClicked: backend.groups.setExpanded(card.name, !card.expanded)
        }
        RowLayout {
            anchors.fill: parent
            anchors.leftMargin: 16
            anchors.rightMargin: 10
            spacing: 12
            Rectangle {
                width: 34; height: 34; radius: 10
                color: Theme.brandSoft
                Text {
                    anchors.centerIn: parent
                    text: card.initial()
                    color: Theme.brand
                    font.pixelSize: 15
                    font.weight: Font.DemiBold
                }
            }
            ColumnLayout {
                spacing: 3
                Layout.fillWidth: true
                RowLayout {
                    spacing: 8
                    Layout.fillWidth: true
                    Text { text: card.name; color: Theme.foreground; font.pixelSize: 14; font.weight: Font.DemiBold }
                    Badge { text: card.kindText; tint: card.selectable ? Theme.brand : Theme.info }
                    Text { text: card.nodeCount + " 个"; color: Theme.textFaint; font.pixelSize: 11 }
                    Item { Layout.fillWidth: true }
                }
                RowLayout {
                    spacing: 6
                    Layout.fillWidth: true
                    Text {
                        text: card.now
                        color: Theme.mutedForeground
                        font.pixelSize: 12
                        elide: Text.ElideRight
                        Layout.maximumWidth: 360
                    }
                    LatencyBadge { delay: card.nowDelay; label: card.nowDelayText }
                    Item { Layout.fillWidth: true }
                }
            }
            IconButton {
                id: testBtn
                path: card.testing ? Icons.refresh : Icons.bolt
                tip: card.testing ? "测速中…" : "测试整组延迟"
                active: card.testing
                enabled: backend.connected
                onClicked: if (!card.testing) backend.testGroup(card.name)
                RotationAnimator on rotation {
                    running: card.testing
                    from: 0; to: 360; duration: 900
                    loops: Animation.Infinite
                    onStopped: testBtn.rotation = 0
                }
            }
            Icon {
                size: 20
                path: Icons.expand
                color: Theme.mutedForeground
                rotation: card.expanded ? 180 : 0
                Behavior on rotation { NumberAnimation { duration: Theme.durBase } }
            }
        }
    }

    GridView {
        id: grid
        visible: card.expanded
        x: 12
        y: head.height
        width: parent.width - 24
        readonly property int cols: Math.max(1, Math.floor(width / 196))
        cellWidth: Math.floor(width / cols)
        cellHeight: 66
        height: Math.ceil(count / cols) * cellHeight
        interactive: false
        reuseItems: true
        model: card.nodes
        delegate: Item {
            required property string name
            required property string type
            required property bool udp
            required property int delay
            required property string delayText
            required property bool selected
            width: grid.cellWidth
            height: grid.cellHeight
            NodeTile {
                anchors.fill: parent
                anchors.margins: 4
                name: parent.name
                type: parent.type
                udp: parent.udp
                delay: parent.delay
                delayText: parent.delayText
                selected: parent.selected
                selectable: card.selectable
                onPicked: backend.selectNode(card.name, parent.name)
                onTestRequested: backend.testNode(parent.name)
            }
        }
    }
    Text {
        visible: card.expanded && grid.count === 0
        anchors.horizontalCenter: parent.horizontalCenter
        y: head.height
        text: "没有匹配的节点"
        color: Theme.textFaint
        font.pixelSize: 12
    }
}

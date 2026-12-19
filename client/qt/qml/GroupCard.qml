// One proxy group (Verge-like): a Collapsible header (avatar, name, kind, current node and its latency,
// test button with spinner, 优选, a ⋯ menu to hide or delete the group) over a SelectableTile grid of its
// nodes. Expansion lives in GroupModel, so it survives refreshes; the grid is only built while expanded.
// Group tests stream: each tile keeps its spinner until its own result lands, the header counts "n/m".
// Right click on a node opens `nodeMenu`; the ⋯ button opens `groupMenu`.
import QtQuick
import QtQuick.Layouts
import HxUi

Card {
    id: card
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
    required property string progress   // "3/18" while a group test runs
    required property int aliveCount
    required property bool userHidden
    property var nodeMenu: null
    property var groupMenu: null

    readonly property string kindText: type === "select" ? "手动选择" : type === "url-test" ? "自动测速"
        : type === "fallback" ? "故障转移" : type === "load-balance" ? "负载均衡" : type
    function tone(d) { return d <= 0 ? "neutral" : d <= 200 ? "success" : d <= 500 ? "warning" : "danger"; }

    padding: Theme.space2
    spacing: 0
    opacity: userHidden ? 0.6 : 1

    Collapsible {
        Layout.fillWidth: true
        title: card.name
        subtitle: card.kindText + "  ·  " + card.nodeCount + " 个节点"
                  + (card.aliveCount > 0 ? " (" + card.aliveCount + " 可用)" : "")
                  + (card.now.length > 0 ? "  ·  当前 " + card.now : "")
        expanded: card.expanded
        autoToggle: false
        onToggled: want => backend.groups.setExpanded(card.name, want)
        leading: [ Avatar { name: card.name; size: 32; round: false } ]
        trailing: [
            Badge {
                anchors.verticalCenter: parent.verticalCenter
                visible: card.userHidden
                text: "已隐藏"
                iconName: "eye-off"
            },
            Badge {
                anchors.verticalCenter: parent.verticalCenter
                visible: card.nowDelayText.length > 0 && card.nowDelayText !== "-"
                text: card.nowDelayText
                tone: card.tone(card.nowDelay)
            },
            Text {
                anchors.verticalCenter: parent.verticalCenter
                visible: card.progress.length > 0
                text: card.progress
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontCaption
                font.family: Theme.fontMono
            },
            IconButton {
                anchors.verticalCenter: parent.verticalCenter
                iconName: backend.prefs.latencyMode === "real" ? "timer" : "zap"
                size: 28
                iconSize: 15
                busy: card.testing
                tip: card.testing ? "测速中 " + card.progress + " (点击停止)"
                     : backend.prefs.latencyMode === "real" ? "逐个测试真延迟" : "测试整组延迟"
                enabled: backend.connected
                onClicked: card.testing ? backend.cancelGroupTest(card.name) : backend.testGroupLatency(card.name)
            },
            IconButton {
                anchors.verticalCenter: parent.verticalCenter
                visible: card.selectable
                iconName: "trophy"
                size: 28
                iconSize: 15
                tip: "优选: 测试整组并选中最快的节点"
                enabled: backend.connected && !card.testing
                onClicked: backend.bestGroup(card.name)
            },
            IconButton {
                anchors.verticalCenter: parent.verticalCenter
                visible: card.name !== "GLOBAL"
                iconName: "ellipsis-vertical"
                size: 28
                iconSize: 15
                tip: "隐藏或删除这个组"
                enabled: backend.connected
                onClicked: if (card.groupMenu) card.groupMenu.openFor(card.name, card.userHidden, this)
            }
        ]

        Loader {
            Layout.fillWidth: true
            active: card.expanded
            visible: active
            sourceComponent: ColumnLayout {
                spacing: 0
                GridLayout {
                    id: grid
                    Layout.fillWidth: true
                    Layout.bottomMargin: Theme.space2
                    columns: Math.max(1, Math.floor((width + columnSpacing) / (200 + columnSpacing)))
                    columnSpacing: Theme.space2
                    rowSpacing: Theme.space2
                    Repeater {
                        model: card.nodes
                        delegate: SelectableTile {
                            required property string name
                            required property string type
                            required property bool udp
                            required property int delay
                            required property string delayText
                            required property var model // `selected` would shadow the tile's own
                            Layout.fillWidth: true
                            Layout.preferredWidth: 200
                            implicitHeight: 54
                            title: name
                            subtitle: type + (udp && type !== "direct" && type !== "reject" ? "  ·  UDP" : "")
                            value: delay
                            unit: "ms"
                            emptyText: delayText
                            busy: model.testing
                            selected: model.selected
                            onClicked: if (card.selectable && !model.selected) backend.selectNode(card.name, name)
                            TapHandler {
                                acceptedButtons: Qt.RightButton
                                onTapped: if (card.nodeMenu) card.nodeMenu.openFor(card.name, name, card.selectable && !model.selected)
                            }
                        }
                    }
                }
                Text {
                    visible: card.nodes && card.nodes.count === 0
                    Layout.alignment: Qt.AlignHCenter
                    Layout.bottomMargin: Theme.space3
                    text: "没有匹配的节点"
                    color: Theme.textFaint
                    font.pixelSize: Theme.fontSmall
                }
            }
        }
    }
}

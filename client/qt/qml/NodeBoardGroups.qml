// NodeBoardGroups: the 组 tab of the 节点看板: the subscription the groups come from (last update, next one, what
// the last update added and removed, traffic used), then a card per group: its mark, type and choice, who uses it,
// a health bar (可用 / 不通 / 未测, p50 / p90) and its traffic over the last hour. A card opens the 节点 tab filtered
// to the group. board: the page's NodeBoard.
import QtQuick
import QtQuick.Layouts
import HxUi

ColumnLayout {
    id: root
    property var board
    readonly property var sub: board ? board.subscription : ({})
    spacing: Theme.space3

    Card {
        Layout.fillWidth: true
        visible: !!root.sub.name
        padding: Theme.space4
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space4
            Rectangle {
                implicitWidth: 40
                implicitHeight: 40
                radius: Theme.radiusLg
                color: Theme.brandSoft
                Icon { anchors.centerIn: parent; name: root.sub.local ? "file-text" : "refresh-cw"; size: 20; color: Theme.brand }
            }
            ColumnLayout {
                Layout.fillWidth: true
                spacing: 2
                Text {
                    text: "订阅「" + (root.sub.name || "") + "」"
                    color: Theme.foreground
                    font.pixelSize: Theme.fontBody + 1
                    font.weight: Font.DemiBold
                }
                Text {
                    Layout.fillWidth: true
                    text: root.sub.local ? "本地配置, 不自动更新"
                                         : "上次更新 " + (root.sub.updatedText || "") + " · " + (root.sub.nextText || "")
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall
                    elide: Text.ElideRight
                }
            }
            StatTile { visible: !!root.sub.hasChange; value: String(root.sub.nodes || 0); unit: " 个"; caption: "节点" }
            StatTile {
                visible: !!root.sub.hasChange
                value: "+" + (root.sub.added || 0)
                caption: "上次新增"
                tint: (root.sub.added || 0) > 0 ? Theme.success : Theme.mutedForeground
            }
            StatTile {
                visible: !!root.sub.hasChange
                value: "−" + (root.sub.removed || 0)
                caption: "上次移除"
                tint: (root.sub.removed || 0) > 0 ? Theme.destructive : Theme.mutedForeground
            }
            StatTile { visible: !!root.sub.usageText; value: root.sub.usageText || ""; caption: "已用流量" }
        }
        Flow { // which nodes came and went, the first few of each
            Layout.fillWidth: true
            visible: !!root.sub.hasChange && (root.sub.added > 0 || root.sub.removed > 0)
            spacing: Theme.space1
            Text { text: "上次更新 " + (root.sub.changeText || "") + ":"; color: Theme.textFaint; font.pixelSize: Theme.fontSmall; height: 22; verticalAlignment: Text.AlignVCenter }
            Repeater {
                model: root.sub.addedNames || []
                delegate: Badge { required property var modelData; iconName: "plus"; text: modelData; tone: "success" }
            }
            Repeater {
                model: root.sub.removedNames || []
                delegate: Badge { required property var modelData; iconName: "minus"; text: modelData; tone: "danger" }
            }
        }
        Banner {
            Layout.fillWidth: true
            shown: !!root.sub.lastError
            tone: "warning"
            title: "上次更新失败, 还在用上一份"
            text: root.sub.lastError || ""
        }
    }
    EmptyState {
        Layout.fillWidth: true
        visible: root.board && !root.board.loading && root.board.groups.length === 0 && root.board.error.length === 0
        iconName: "layers"
        title: "当前配置没有代理组"
        text: "在 订阅 页导入订阅后这里列出每个组的健康和使用者"
    }
    GridView {
        id: grid
        Layout.fillWidth: true
        Layout.fillHeight: true
        clip: true
        readonly property int columns: width >= 1180 ? 3 : 2
        cellWidth: Math.floor(width / columns)
        cellHeight: 148
        model: root.board ? root.board.groups : []
        boundsBehavior: Flickable.StopAtBounds
        delegate: Item {
            id: g
            required property var modelData
            width: grid.cellWidth
            height: grid.cellHeight
            Rectangle {
                id: card
                anchors.fill: parent
                anchors.margins: Theme.space1
                radius: Theme.radiusLg
                color: hover.hovered ? Theme.hover : Theme.card
                border.color: hover.hovered ? Theme.borderStrong : Theme.border
                Behavior on color { ColorAnimation { duration: Theme.durFast } }
                HoverHandler { id: hover; cursorShape: Qt.PointingHandCursor }
                TapHandler { onTapped: { root.board.tab = "nodes"; root.board.setFilter("group", g.modelData.name); } }

                Sparkline { // the last hour's traffic under the card's lower half
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.bottom: parent.bottom
                    anchors.margins: 1
                    height: 34
                    visible: (g.modelData.spark || []).some(v => v > 0)
                    values: g.modelData.spark || []
                    color: Theme.brand
                    fillOpacity: Theme.dark ? 0.16 : 0.12
                    lineWidth: 1.4
                    opacity: 0.85
                }
                ColumnLayout {
                    anchors.fill: parent
                    anchors.margins: Theme.space3
                    spacing: Theme.space2
                    RowLayout {
                        Layout.fillWidth: true
                        spacing: Theme.space2
                        BrandIcon { name: g.modelData.name; size: 22; colored: true }
                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: 0
                            Text { Layout.fillWidth: true; text: g.modelData.name; color: Theme.foreground; font.pixelSize: Theme.fontBody; font.weight: Font.Medium; elide: Text.ElideRight }
                            Text {
                                Layout.fillWidth: true
                                text: g.modelData.typeLabel + (g.modelData.now ? " · 当前 " + g.modelData.now : "") + (g.modelData.hidden ? " · 隐藏" : "")
                                color: Theme.textFaint
                                font.pixelSize: Theme.fontCaption
                                elide: Text.ElideRight
                            }
                        }
                        Row {
                            spacing: -4 // overlapping, like avatars
                            Repeater { model: g.modelData.consumers; delegate: ConsumerIcon { required property var modelData; chip: modelData; size: 20 } }
                        }
                        Text {
                            visible: g.modelData.consumerCount > g.modelData.consumers.length
                            text: "+" + (g.modelData.consumerCount - g.modelData.consumers.length)
                            color: Theme.mutedForeground
                            font.pixelSize: Theme.fontSmall
                        }
                    }
                    SegmentBar {
                        Layout.fillWidth: true
                        thickness: 6
                        segments: g.modelData.segments
                        label: v => v + " 个"
                    }
                    RowLayout {
                        Layout.fillWidth: true
                        spacing: Theme.space2
                        Text {
                            Layout.fillWidth: true
                            text: g.modelData.size + " 个 · 可用 " + g.modelData.alive + " · 不通 " + g.modelData.dead
                                  + (g.modelData.untested > 0 ? " · 未测 " + g.modelData.untested : "")
                                  + (g.modelData.p50 > 0 ? "  ·  p50 " + g.modelData.p50 + " / p90 " + g.modelData.p90 + " ms" : "")
                            color: Theme.mutedForeground
                            font.pixelSize: Theme.fontSmall
                            font.features: { "tnum": 1 }
                            elide: Text.ElideRight
                        }
                    }
                    Item { Layout.fillHeight: true }
                    RowLayout {
                        Layout.fillWidth: true
                        Icon { name: "activity"; size: 13; color: g.modelData.rateText ? Theme.brand : Theme.textFaint }
                        Text {
                            Layout.fillWidth: true
                            text: g.modelData.rateText ? g.modelData.rateText + " · " + g.modelData.liveCount + " 个在用" : (g.modelData.spark || []).some(v => v > 0) ? "一小时 " + g.modelData.bytesText : "这一小时没人用"
                            color: g.modelData.rateText ? Theme.foreground : Theme.textFaint
                            font.family: Theme.fontMono
                            font.pixelSize: Theme.fontSmall
                            elide: Text.ElideRight
                        }
                    }
                }
            }
        }
    }
}

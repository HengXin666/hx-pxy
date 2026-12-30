// NodeBoardGroups: the 组 tab of the 节点看板: the subscription the groups come from with its update state, then
// each group with its health (可用 / 不通 / 未测, p50 / p90), traffic and its users. A group opens the 节点 tab
// filtered to it. board: the page's NodeBoard.
import QtQuick
import QtQuick.Layouts
import HxUi

ColumnLayout {
    id: root
    property var board
    readonly property var sub: board ? board.subscription : ({})
    spacing: Theme.space4

    Card {
        Layout.fillWidth: true
        visible: !!root.sub.name
        title: "订阅「" + (root.sub.name || "") + "」"
        subtitle: root.sub.local ? "本地配置, 不自动更新" : "上次更新 " + (root.sub.updatedText || "") + " · " + (root.sub.nextText || "")
        KeyValueRow { visible: !!root.sub.usageText; key: "已用流量"; value: root.sub.usageText || "" }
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
    ListView {
        Layout.fillWidth: true
        Layout.fillHeight: true
        clip: true
        spacing: Theme.space2
        model: root.board ? root.board.groups : []
        boundsBehavior: Flickable.StopAtBounds
        delegate: Rectangle {
            id: g
            required property var modelData
            width: ListView.view.width
            implicitHeight: body.implicitHeight + Theme.space3 * 2
            radius: Theme.radiusLg
            color: hover.hovered ? Theme.hover : Theme.card
            border.color: Theme.border
            HoverHandler { id: hover }
            TapHandler { onTapped: { root.board.tab = "nodes"; root.board.setFilter("group", g.modelData.name); } }
            ColumnLayout {
                id: body
                anchors.fill: parent
                anchors.margins: Theme.space3
                spacing: Theme.space2
                RowLayout {
                    Layout.fillWidth: true
                    spacing: Theme.space2
                    BrandIcon { name: g.modelData.name; size: 20 }
                    Text { text: g.modelData.name; color: Theme.foreground; font.pixelSize: Theme.fontBody; font.weight: Font.Medium; elide: Text.ElideRight; Layout.maximumWidth: 260 }
                    Badge { text: g.modelData.typeLabel }
                    Badge { visible: g.modelData.hidden; text: "隐藏"; tone: "neutral" }
                    Text {
                        Layout.fillWidth: true
                        text: g.modelData.now ? "当前 " + g.modelData.now : ""
                        color: Theme.mutedForeground
                        font.pixelSize: Theme.fontSmall
                        elide: Text.ElideRight
                    }
                    Row {
                        spacing: Theme.space1
                        Repeater { model: g.modelData.consumers; delegate: ConsumerIcon { required property var modelData; chip: modelData } }
                    }
                    Text {
                        visible: g.modelData.consumerCount > g.modelData.consumers.length
                        text: "+" + (g.modelData.consumerCount - g.modelData.consumers.length)
                        color: Theme.mutedForeground
                        font.pixelSize: Theme.fontSmall
                    }
                    Text {
                        Layout.preferredWidth: 90
                        horizontalAlignment: Text.AlignRight
                        text: g.modelData.rateText || g.modelData.bytesText
                        color: Theme.mutedForeground
                        font.family: Theme.fontMono
                        font.pixelSize: Theme.fontSmall
                    }
                }
                RowLayout {
                    Layout.fillWidth: true
                    spacing: Theme.space3
                    ProgressBar {
                        Layout.fillWidth: true
                        value: g.modelData.aliveRatio
                        tone: g.modelData.aliveRatio >= 0.8 ? "success" : g.modelData.aliveRatio >= 0.4 ? "warning" : "danger"
                    }
                    Text {
                        text: g.modelData.size + " 个 · 可用 " + g.modelData.alive + " · 不通 " + g.modelData.dead + " · 未测 " + g.modelData.untested
                              + (g.modelData.p50 > 0 ? " · p50 " + g.modelData.p50 + " ms · p90 " + g.modelData.p90 + " ms" : "")
                        color: Theme.mutedForeground
                        font.pixelSize: Theme.fontSmall
                    }
                }
            }
        }
    }
}

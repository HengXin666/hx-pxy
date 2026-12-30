// NodeBoardConsumers: the 使用者 tab of the 节点看板 (GET /usage, the last hour): every desktop app, Agent, proxy
// service and LAN device that went through hx-pxy, with its groups, nodes and traffic; 看节点 opens the 节点 tab
// filtered to it. board: the page's NodeBoard.
import QtQuick
import QtQuick.Layouts
import HxUi

ColumnLayout {
    id: root
    property var board
    spacing: Theme.space2

    EmptyState {
        Layout.fillWidth: true
        visible: root.board && !root.board.loading && root.board.consumers.length === 0 && root.board.error.length === 0
        iconName: "users"
        title: "最近一小时没有流量"
        text: "有程序经 hx-pxy 上网后, 这里列出它是谁, 走了哪些组和节点"
    }
    ListView {
        Layout.fillWidth: true
        Layout.fillHeight: true
        clip: true
        spacing: 2
        model: root.board ? root.board.consumers : []
        boundsBehavior: Flickable.StopAtBounds
        delegate: Rectangle {
            id: c
            required property var modelData
            width: ListView.view.width
            implicitHeight: 44
            radius: Theme.radiusMd
            color: hover.hovered ? Theme.hover : "transparent"
            HoverHandler { id: hover }
            RowLayout {
                anchors.fill: parent
                anchors.leftMargin: Theme.space2
                anchors.rightMargin: Theme.space2
                spacing: Theme.space2
                ConsumerIcon { chip: c.modelData; size: 22 }
                ColumnLayout {
                    Layout.preferredWidth: 220
                    spacing: 0
                    Text { Layout.fillWidth: true; text: c.modelData.label; color: Theme.foreground; font.pixelSize: Theme.fontBody; elide: Text.ElideRight }
                    Text {
                        Layout.fillWidth: true
                        visible: text.length > 0
                        text: [c.modelData.process, c.modelData.user].filter(s => !!s).join(" · ")
                        color: Theme.textFaint
                        font.family: Theme.fontMono
                        font.pixelSize: Theme.fontCaption
                        elide: Text.ElideRight
                    }
                }
                Badge { text: c.modelData.kindLabel; iconName: c.modelData.iconName; Layout.preferredWidth: 96 }
                Text {
                    Layout.fillWidth: true
                    text: c.modelData.groupText ? c.modelData.groupText + (c.modelData.nodeText ? "  →  " + c.modelData.nodeText : "") : "直连"
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall
                    elide: Text.ElideRight
                }
                Text {
                    Layout.preferredWidth: 150
                    horizontalAlignment: Text.AlignRight
                    text: c.modelData.connections + " 条 · " + (c.modelData.rateText || c.modelData.bytesText)
                    color: Theme.mutedForeground
                    font.family: Theme.fontMono
                    font.pixelSize: Theme.fontSmall
                }
                Button {
                    size: "sm"
                    kind: "ghost"
                    iconName: "server"
                    text: "看节点"
                    enabled: c.modelData.nodeCount > 0
                    onClicked: root.board.showConsumer(c.modelData.key)
                }
            }
        }
    }
}

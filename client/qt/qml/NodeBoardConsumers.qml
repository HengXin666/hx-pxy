// NodeBoardConsumers: the 使用者 tab of the 节点看板 (GET /usage, the last hour): a card per desktop app, Agent (an MCP
// client through the unified entry, a download through the fastest exit), proxy service and LAN device that went
// through hx-pxy: its mark and kind, process and user, the groups it went through, its traffic over the hour and live
// rate. 看节点 opens the 节点 tab filtered to it. board: the page's NodeBoard.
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
    GridView {
        id: grid
        Layout.fillWidth: true
        Layout.fillHeight: true
        clip: true
        readonly property int columns: width >= 1180 ? 3 : 2
        cellWidth: Math.floor(width / columns)
        cellHeight: 124
        model: root.board ? root.board.consumers : []
        boundsBehavior: Flickable.StopAtBounds
        delegate: Item {
            id: c
            required property var modelData
            width: grid.cellWidth
            height: grid.cellHeight
            readonly property color tint: c.modelData.kind === "agent" ? Theme.brand : c.modelData.kind === "service" ? Theme.info
                                        : c.modelData.kind === "device" ? Theme.warning : Theme.success
            Rectangle {
                anchors.fill: parent
                anchors.margins: Theme.space1
                radius: Theme.radiusLg
                color: hover.hovered ? Theme.hover : Theme.card
                border.color: hover.hovered ? Theme.borderStrong : Theme.border
                opacity: c.modelData.live ? 1 : 0.7
                Behavior on color { ColorAnimation { duration: Theme.durFast } }
                HoverHandler { id: hover }

                Sparkline {
                    anchors.left: parent.left
                    anchors.right: parent.right
                    anchors.bottom: parent.bottom
                    anchors.margins: 1
                    height: 30
                    visible: (c.modelData.spark || []).some(v => v > 0)
                    values: c.modelData.spark || []
                    color: c.tint
                    fillOpacity: Theme.dark ? 0.16 : 0.12
                    lineWidth: 1.4
                }
                ColumnLayout {
                    anchors.fill: parent
                    anchors.margins: Theme.space3
                    spacing: Theme.space2
                    RowLayout {
                        Layout.fillWidth: true
                        spacing: Theme.space3
                        Rectangle { // the mark on a soft tile of the kind's colour
                            implicitWidth: 40
                            implicitHeight: 40
                            radius: Theme.radiusLg
                            color: Qt.rgba(c.tint.r, c.tint.g, c.tint.b, Theme.dark ? 0.16 : 0.12)
                            ConsumerIcon { anchors.centerIn: parent; chip: c.modelData; size: 26 }
                            Rectangle { // live dot
                                visible: c.modelData.live
                                width: 9; height: 9; radius: 4.5
                                anchors.right: parent.right
                                anchors.top: parent.top
                                anchors.margins: -2
                                color: Theme.success
                                border.color: Theme.card
                                border.width: 2
                            }
                        }
                        ColumnLayout {
                            Layout.fillWidth: true
                            spacing: 1
                            Text { Layout.fillWidth: true; text: c.modelData.label; color: Theme.foreground; font.pixelSize: Theme.fontBody; font.weight: Font.Medium; elide: Text.ElideRight }
                            RowLayout {
                                Layout.fillWidth: true
                                spacing: Theme.space1
                                Badge { text: c.modelData.kindLabel; iconName: c.modelData.iconName }
                                Text {
                                    Layout.fillWidth: true
                                    visible: text.length > 0
                                    text: [c.modelData.caller !== c.modelData.label ? c.modelData.caller : "", c.modelData.process, c.modelData.user]
                                          .filter((s, i, a) => !!s && a.indexOf(s) === i).join(" · ")
                                    color: Theme.textFaint
                                    font.family: Theme.fontMono
                                    font.pixelSize: Theme.fontCaption
                                    elide: Text.ElideRight
                                }
                            }
                        }
                        ColumnLayout {
                            spacing: 0
                            Text {
                                Layout.alignment: Qt.AlignRight
                                text: c.modelData.rateText || "空闲"
                                color: c.modelData.rateText ? Theme.foreground : Theme.textFaint
                                font.family: Theme.fontMono
                                font.pixelSize: Theme.fontSmall
                            }
                            Text {
                                Layout.alignment: Qt.AlignRight
                                text: c.modelData.connections + " 条 · " + c.modelData.bytesText
                                color: Theme.textFaint
                                font.family: Theme.fontMono
                                font.pixelSize: Theme.fontCaption
                            }
                        }
                    }
                    RowLayout {
                        Layout.fillWidth: true
                        spacing: Theme.space1
                        Icon { name: "layers"; size: 13; color: Theme.textFaint }
                        Repeater { // the groups it went through, by mark
                            model: c.modelData.groups || []
                            delegate: Row {
                                required property var modelData
                                spacing: 3
                                BrandIcon { anchors.verticalCenter: parent.verticalCenter; name: modelData; size: 14; colored: true }
                                Text {
                                    text: modelData
                                    color: Theme.mutedForeground
                                    font.pixelSize: Theme.fontSmall
                                    width: Math.min(implicitWidth, 96)
                                    elide: Text.ElideRight
                                }
                            }
                        }
                        Text {
                            visible: (c.modelData.groups || []).length === 0
                            text: "直连"
                            color: Theme.mutedForeground
                            font.pixelSize: Theme.fontSmall
                        }
                        Item { Layout.fillWidth: true }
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
    }
}

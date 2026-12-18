// One node in a group's grid: name, protocol, UDP, latency; the selected node is outlined in the brand colour
import QtQuick
import QtQuick.Layouts

Rectangle {
    id: tile
    property string name
    property string type
    property bool udp
    property int delay
    property string delayText
    property bool selected
    property bool selectable
    signal picked()
    signal testRequested()

    radius: Theme.radiusLg
    color: selected ? Theme.brandSoft : area.containsMouse && selectable ? Theme.surface1 : (Theme.dark ? Theme.surface1 : Theme.background)
    border.color: selected ? Theme.brand : area.containsMouse && selectable ? Theme.borderStrong : Theme.border
    border.width: selected ? 1.5 : 1
    Behavior on color { ColorAnimation { duration: Theme.durFast } }

    MouseArea {
        id: area
        anchors.fill: parent
        hoverEnabled: true
        cursorShape: tile.selectable ? Qt.PointingHandCursor : Qt.ArrowCursor
        onClicked: if (tile.selectable && !tile.selected) tile.picked()
    }
    ColumnLayout {
        anchors.fill: parent
        anchors.margins: 10
        anchors.leftMargin: 12
        spacing: 4
        Text {
            Layout.fillWidth: true
            text: tile.name
            color: tile.selected ? Theme.brand : Theme.foreground
            font.pixelSize: 13
            font.weight: tile.selected ? Font.DemiBold : Font.Medium
            elide: Text.ElideRight
        }
        RowLayout {
            spacing: 6
            Text { text: tile.type; color: Theme.textFaint; font.pixelSize: 11 }
            Text { visible: tile.udp && tile.type !== "direct" && tile.type !== "reject"; text: "UDP"; color: Theme.textFaint; font.pixelSize: 10 }
            Item { Layout.fillWidth: true }
            LatencyBadge {
                delay: tile.delay
                label: tile.delayText
                MouseArea {
                    anchors.fill: parent
                    anchors.margins: -4
                    cursorShape: Qt.PointingHandCursor
                    onClicked: tile.testRequested()
                }
            }
        }
    }
    ToolTipLite { text: tile.name; shown: area.containsMouse && tile.name.length > 16; below: true }
}

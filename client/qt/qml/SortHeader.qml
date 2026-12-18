// Clickable column title; shows the sort direction when it is the active key
import QtQuick
import QtQuick.Layouts

Item {
    id: h
    property string text
    property string key
    property bool alignRight: false
    readonly property bool activeKey: backend.connections.sortKey === key
    implicitHeight: 30
    RowLayout {
        anchors.fill: parent
        anchors.leftMargin: 8
        anchors.rightMargin: 8
        spacing: 3
        Item { visible: h.alignRight; Layout.fillWidth: true }
        Text {
            text: h.text
            color: h.activeKey ? Theme.foreground : Theme.mutedForeground
            font.pixelSize: 12
            font.weight: h.activeKey ? Font.DemiBold : Font.Medium
            elide: Text.ElideRight
        }
        Icon {
            visible: h.activeKey
            size: 12
            path: backend.connections.descending ? Icons.down : Icons.up
            color: Theme.brand
        }
        Item { visible: !h.alignRight; Layout.fillWidth: true }
    }
    MouseArea {
        anchors.fill: parent
        cursorShape: Qt.PointingHandCursor
        onClicked: backend.connections.toggleSort(h.key)
    }
}

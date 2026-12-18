// Sidebar entry: icon + label, brand bar and soft fill when selected, hover transition
import QtQuick
import QtQuick.Layouts

Rectangle {
    id: nav
    property string text
    property string icon
    property bool selected: false
    property string trailing: ""
    signal clicked()

    Layout.fillWidth: true
    implicitHeight: 36
    radius: Theme.radiusMd
    color: selected ? Theme.brandSoft : (area.containsMouse ? Theme.surface1 : "transparent")
    Behavior on color { ColorAnimation { duration: Theme.durFast } }

    Rectangle {
        width: 3
        height: nav.selected ? parent.height * 0.5 : 0
        radius: 2
        anchors.left: parent.left
        anchors.verticalCenter: parent.verticalCenter
        color: Theme.brand
        Behavior on height { NumberAnimation { duration: Theme.durFast; easing.type: Easing.OutCubic } }
    }
    RowLayout {
        anchors.fill: parent
        anchors.leftMargin: 12
        anchors.rightMargin: 10
        spacing: 10
        Icon { size: 18; path: nav.icon; color: nav.selected ? Theme.brand : (area.containsMouse ? Theme.foreground : Theme.mutedForeground) }
        Text {
            Layout.fillWidth: true
            text: nav.text
            color: nav.selected ? Theme.brand : (area.containsMouse ? Theme.foreground : Theme.mutedForeground)
            font.pixelSize: 13
            font.weight: nav.selected ? Font.DemiBold : Font.Normal
            elide: Text.ElideRight
        }
        Text {
            visible: nav.trailing.length > 0
            text: nav.trailing
            color: Theme.textFaint
            font.pixelSize: 11
            font.family: Theme.fontMono
        }
    }
    MouseArea {
        id: area
        anchors.fill: parent
        hoverEnabled: true
        cursorShape: Qt.PointingHandCursor
        onClicked: nav.clicked()
    }
}

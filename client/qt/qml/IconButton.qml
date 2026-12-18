// Round icon button; hover tints, `active` keeps it in the brand colour
import QtQuick

Item {
    id: root
    property string path
    property int size: 32
    property int iconSize: 18
    property bool active: false
    property string tip: ""
    property color tint: Theme.brand
    signal clicked()

    implicitWidth: size
    implicitHeight: size
    opacity: enabled ? 1 : 0.35

    Rectangle {
        anchors.fill: parent
        radius: width / 2
        color: area.pressed ? Theme.surface2 : area.containsMouse ? Theme.surface1 : "transparent"
        Behavior on color { ColorAnimation { duration: Theme.durFast } }
    }
    Icon {
        anchors.centerIn: parent
        size: root.iconSize
        path: root.path
        color: root.active || area.containsMouse ? root.tint : Theme.mutedForeground
    }
    MouseArea {
        id: area
        anchors.fill: parent
        hoverEnabled: true
        cursorShape: Qt.PointingHandCursor
        onClicked: root.clicked()
    }
    ToolTipLite { text: root.tip; shown: area.containsMouse && root.tip.length > 0 }
}

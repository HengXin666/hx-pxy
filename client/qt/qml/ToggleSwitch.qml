// Switch: brand colour when on; a click only emits toggled, the owner changes `checked` (from the daemon's answer)
import QtQuick

Rectangle {
    id: sw
    property bool checked
    signal toggled(bool on)

    implicitWidth: 40
    implicitHeight: 22
    radius: 11
    opacity: enabled ? 1 : 0.4
    color: checked ? Theme.brand : Theme.input
    Behavior on color { ColorAnimation { duration: Theme.durFast } }
    Rectangle {
        width: 16; height: 16; radius: 8; y: 3
        x: sw.checked ? sw.width - width - 3 : 3
        color: sw.checked ? Theme.brandForeground : (Theme.dark ? Theme.mutedForeground : "#ffffff")
        border.color: sw.checked || Theme.dark ? "transparent" : Theme.border
        Behavior on x { NumberAnimation { duration: Theme.durFast; easing.type: Easing.OutCubic } }
    }
    MouseArea { anchors.fill: parent; cursorShape: Qt.PointingHandCursor; onClicked: sw.toggled(!sw.checked) }
}

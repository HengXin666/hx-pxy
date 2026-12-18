// Small label: tinted fill with text of the same colour
import QtQuick

Rectangle {
    property alias text: t.text
    property color tint: Theme.brand
    property bool mono: false
    implicitWidth: t.implicitWidth + 12
    implicitHeight: 20
    radius: 6
    color: Qt.rgba(tint.r, tint.g, tint.b, Theme.dark ? 0.16 : 0.12)
    Text {
        id: t
        anchors.centerIn: parent
        color: parent.tint
        font.pixelSize: 11
        font.weight: Font.Medium
        font.family: parent.mono ? Theme.fontMono : Qt.application.font.family
    }
}

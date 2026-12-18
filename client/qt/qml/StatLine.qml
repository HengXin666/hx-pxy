// "label ........ value" line used inside overview cards
import QtQuick
import QtQuick.Layouts

RowLayout {
    property string label
    property string value
    property color valueColor: Theme.foreground
    property bool mono: true
    Layout.fillWidth: true
    spacing: 8
    Text { text: parent.label; color: Theme.mutedForeground; font.pixelSize: 12 }
    Item { Layout.fillWidth: true }
    Text {
        text: parent.value
        color: parent.valueColor
        font.pixelSize: 13
        font.family: parent.mono ? Theme.fontMono : Qt.application.font.family
        font.weight: Font.Medium
        elide: Text.ElideLeft
        Layout.maximumWidth: parent.width * 0.7
    }
}

// Centered placeholder for empty lists and offline pages
import QtQuick
import QtQuick.Layouts

ColumnLayout {
    property string icon: Icons.info
    property string title
    property string hint
    spacing: 8
    Rectangle {
        Layout.alignment: Qt.AlignHCenter
        width: 48; height: 48; radius: 24
        color: Theme.muted
        Icon { anchors.centerIn: parent; size: 22; path: parent.parent.icon; color: Theme.textFaint }
    }
    Text {
        Layout.alignment: Qt.AlignHCenter
        text: parent.title
        color: Theme.foreground
        font.pixelSize: 14
        font.weight: Font.Medium
    }
    Text {
        Layout.alignment: Qt.AlignHCenter
        Layout.maximumWidth: 420
        visible: text.length > 0
        text: parent.hint
        color: Theme.mutedForeground
        font.pixelSize: 12
        horizontalAlignment: Text.AlignHCenter
        wrapMode: Text.Wrap
    }
}

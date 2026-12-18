// Rounded input: subtle fill, brand border on focus, optional leading icon
import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Layouts

Rectangle {
    id: box
    property alias text: field.text
    property alias placeholder: field.placeholderText
    property alias field: field
    property string icon: ""
    property bool mono: false
    signal accepted()
    signal editingFinished()

    implicitWidth: 220
    implicitHeight: 32
    radius: Theme.radiusMd
    opacity: enabled ? 1 : 0.55
    color: Theme.dark ? Theme.surface1 : Theme.card
    border.color: field.activeFocus ? Theme.brand : Theme.input
    Behavior on border.color { ColorAnimation { duration: Theme.durFast } }

    RowLayout {
        anchors.fill: parent
        anchors.leftMargin: box.icon !== "" ? 9 : 12
        anchors.rightMargin: 8
        spacing: 6
        Icon { visible: box.icon !== ""; size: 15; path: box.icon; color: Theme.textFaint }
        TextField {
            id: field
            Layout.fillWidth: true
            placeholderTextColor: Theme.textFaint
            color: Theme.foreground
            selectionColor: Theme.brandSoft
            selectedTextColor: Theme.foreground
            font.pixelSize: 13
            font.family: box.mono ? Theme.fontMono : Qt.application.font.family
            leftPadding: 0
            rightPadding: 0
            background: null
            onAccepted: box.accepted()
            onEditingFinished: box.editingFinished()
        }
        IconButton {
            visible: field.text.length > 0 && box.icon === Icons.search
            size: 20
            iconSize: 13
            path: Icons.close
            onClicked: field.text = ""
        }
    }
}

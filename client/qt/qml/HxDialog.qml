// Centered modal: rounded popover surface, dimmed backdrop, fades and scales in
import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Layouts

Popup {
    id: dlg
    property string title
    default property alias body: content.data
    property alias footer: foot.data
    modal: true
    focus: true
    anchors.centerIn: Overlay.overlay
    padding: 22
    width: 460
    closePolicy: Popup.CloseOnEscape | Popup.CloseOnPressOutside
    background: Rectangle { radius: Theme.radius2xl; color: Theme.popover; border.color: Theme.border }
    Overlay.modal: Rectangle { color: Qt.rgba(0, 0, 0, Theme.dark ? 0.55 : 0.32) }
    enter: Transition {
        ParallelAnimation {
            NumberAnimation { property: "opacity"; from: 0; to: 1; duration: Theme.durFast }
            NumberAnimation { property: "scale"; from: 0.96; to: 1; duration: Theme.durBase; easing.type: Easing.OutCubic }
        }
    }
    exit: Transition { NumberAnimation { property: "opacity"; to: 0; duration: Theme.durFast } }

    contentItem: ColumnLayout {
        spacing: 14
        RowLayout {
            Layout.fillWidth: true
            Text { text: dlg.title; color: Theme.popoverForeground; font.pixelSize: 17; font.weight: Font.DemiBold; Layout.fillWidth: true }
            IconButton { path: Icons.close; size: 28; iconSize: 16; onClicked: dlg.close() }
        }
        ColumnLayout { id: content; Layout.fillWidth: true; spacing: 12 }
        RowLayout { id: foot; Layout.fillWidth: true; Layout.topMargin: 4; spacing: 10 }
    }
}

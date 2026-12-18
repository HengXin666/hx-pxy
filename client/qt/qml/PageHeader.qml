// Page title row: title, subtitle, actions on the right
import QtQuick
import QtQuick.Layouts

RowLayout {
    id: head
    default property alias actions: right.data
    property string title
    property string subtitle
    Layout.fillWidth: true
    spacing: 12
    ColumnLayout {
        spacing: 2
        Layout.fillWidth: true
        Text { text: head.title; color: Theme.foreground; font.pixelSize: 22; font.weight: Font.DemiBold }
        Text {
            visible: head.subtitle.length > 0
            text: head.subtitle
            color: Theme.mutedForeground
            font.pixelSize: 12
            elide: Text.ElideRight
            Layout.fillWidth: true
        }
    }
    RowLayout { id: right; spacing: 8 }
}

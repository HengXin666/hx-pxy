// One settings line: name and hint on the left, controls on the right
import QtQuick
import QtQuick.Layouts

RowLayout {
    id: row
    default property alias controls: right.data
    property string text
    property string hint
    property color hintColor: Theme.mutedForeground
    Layout.fillWidth: true
    spacing: 12
    ColumnLayout {
        Layout.fillWidth: true
        spacing: 2
        Text { text: row.text; color: Theme.foreground; font.pixelSize: 13; font.weight: Font.Medium }
        Text {
            Layout.fillWidth: true
            text: row.hint
            visible: text.length > 0
            color: row.hintColor
            font.pixelSize: 12
            wrapMode: Text.Wrap
        }
    }
    RowLayout { id: right; spacing: 6 }
}

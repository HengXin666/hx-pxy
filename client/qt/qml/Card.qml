// Panel with optional small caps title and a right-side header slot; content stacks vertically
import QtQuick
import QtQuick.Layouts

Rectangle {
    id: card
    default property alias content: inner.data
    property alias header: headerRight.data
    property string title
    property string icon: ""
    property int padding: 16
    property alias spacing: inner.spacing
    implicitHeight: inner.y + inner.implicitHeight + padding
    radius: Theme.radiusXl
    color: Theme.card
    border.color: Theme.border

    RowLayout {
        id: head
        visible: card.title.length > 0
        x: card.padding
        y: 12
        width: parent.width - card.padding * 2
        height: 24
        spacing: 8
        Icon { visible: card.icon !== ""; size: 15; path: card.icon; color: Theme.mutedForeground }
        Text {
            text: card.title
            color: Theme.mutedForeground
            font.pixelSize: 12
            font.weight: Font.Medium
            font.letterSpacing: 0.5
            Layout.fillWidth: true
            elide: Text.ElideRight
        }
        RowLayout { id: headerRight; spacing: 6 }
    }
    ColumnLayout {
        id: inner
        x: card.padding
        y: card.title.length > 0 ? 44 : card.padding
        width: parent.width - card.padding * 2
        spacing: 10
    }
}

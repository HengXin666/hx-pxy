// Monospace text editor with line numbers, for enhancement layers (YAML / JS)
import QtQuick
import QtQuick.Controls.Basic

Rectangle {
    id: ed
    property alias text: area.text
    property alias textArea: area
    property bool invalid: false
    radius: Theme.radiusLg
    color: Theme.dark ? "#0c0d10" : "#fafafb"
    clip: true

    Flickable {
        id: flick
        anchors.fill: parent
        anchors.margins: 1
        contentWidth: width
        contentHeight: Math.max(area.implicitHeight, height)
        boundsBehavior: Flickable.StopAtBounds
        ScrollBar.vertical: ScrollBar {}

        Item {
            id: gutter
            width: 44
            height: flick.contentHeight
            Rectangle { anchors.right: parent.right; width: 1; height: parent.height; color: Theme.border }
            Column {
                y: area.topPadding
                width: parent.width - 8
                Repeater {
                    model: area.lineCount
                    delegate: Text {
                        required property int index
                        width: gutter.width - 10
                        horizontalAlignment: Text.AlignRight
                        text: index + 1
                        color: Theme.textFaint
                        font.family: Theme.fontMono
                        font.pixelSize: 12
                        height: area.lineHeight
                        verticalAlignment: Text.AlignVCenter
                    }
                }
            }
        }
        TextArea {
            id: area
            readonly property real lineHeight: lineCount > 0 ? (contentHeight / lineCount) : 18
            x: gutter.width
            width: flick.width - gutter.width
            wrapMode: TextEdit.NoWrap
            font.family: Theme.fontMono
            font.pixelSize: 13
            color: Theme.foreground
            selectionColor: Theme.brandSoft
            selectedTextColor: Theme.foreground
            placeholderText: "# 空"
            placeholderTextColor: Theme.textFaint
            padding: 10
            tabStopDistance: 4 * fontMetrics.advanceWidth(" ")
            background: null
            FontMetrics { id: fontMetrics; font: area.font }
            onCursorRectangleChanged: {
                const r = cursorRectangle;
                if (r.y < flick.contentY) flick.contentY = r.y;
                else if (r.y + r.height > flick.contentY + flick.height) flick.contentY = r.y + r.height - flick.height + 10;
            }
        }
    }
    // border on top so the gutter never paints over the rounded edge
    Rectangle {
        anchors.fill: parent
        radius: ed.radius
        color: "transparent"
        border.color: ed.invalid ? Theme.destructive : area.activeFocus ? Theme.brand : Theme.border
        z: 10
    }
}

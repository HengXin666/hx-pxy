// InfoTip: a small (i) that shows an explanation on hover or keyboard focus, so labels stay one line.
// With a label it reads as a link ("了解更多"), for a page header's longer explanation.
//   InfoTip { text: "超过即记为超时" }
//   InfoTip { label: "了解更多"; text: "..." }
import QtQuick
import HxUi

Item {
    id: root
    property string text
    property string label: ""
    property int size: 14
    readonly property bool lit: hover.hovered || root.activeFocus
    implicitWidth: row.implicitWidth + 4
    implicitHeight: Math.max(size + 4, row.implicitHeight)
    activeFocusOnTab: true
    Accessible.role: Accessible.StaticText
    Accessible.name: (label ? label + ": " : "") + text

    Row {
        id: row
        anchors.centerIn: parent
        spacing: 4
        Icon {
            anchors.verticalCenter: parent.verticalCenter
            name: root.label ? "circle-question-mark" : "info"
            size: root.size
            color: root.lit ? Theme.foreground : Theme.textFaint
        }
        Text {
            visible: root.label !== ""
            anchors.verticalCenter: parent.verticalCenter
            text: root.label
            color: root.lit ? Theme.foreground : Theme.mutedForeground
            font.pixelSize: Theme.fontSmall
        }
    }
    HoverHandler { id: hover }
    Tooltip { text: root.text; shown: root.lit }
}

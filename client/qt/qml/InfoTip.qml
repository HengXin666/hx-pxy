// InfoTip: a small (i) that shows an explanation on hover or keyboard focus, so labels stay one line.
//   InfoTip { text: "超过即记为超时" }
import QtQuick
import HxUi

Item {
    id: root
    property string text
    property int size: 14
    implicitWidth: size + 4
    implicitHeight: size + 4
    activeFocusOnTab: true
    Accessible.role: Accessible.StaticText
    Accessible.name: text

    Icon {
        anchors.centerIn: parent
        name: "info"
        size: root.size
        color: hover.hovered || root.activeFocus ? Theme.foreground : Theme.textFaint
    }
    HoverHandler { id: hover }
    Tooltip { text: root.text; shown: hover.hovered || root.activeFocus }
}

// Hover hint: appears after a short delay above (or below) its parent
import QtQuick

Rectangle {
    id: tip
    property alias text: label.text
    property bool shown: false
    property bool below: false

    visible: opacity > 0
    opacity: 0
    z: 100
    radius: 6
    color: Theme.popover
    border.color: Theme.borderStrong
    width: Math.min(label.implicitWidth + 16, 360)
    height: label.implicitHeight + 8
    x: (parent.width - width) / 2
    y: below ? parent.height + 6 : -height - 6

    Text {
        id: label
        anchors.centerIn: parent
        width: Math.min(implicitWidth, 344)
        color: Theme.popoverForeground
        font.pixelSize: 12
        wrapMode: Text.Wrap
    }

    states: State { when: tip.shown; PropertyChanges { tip.opacity: 1 } }
    transitions: Transition {
        SequentialAnimation {
            PauseAnimation { duration: tip.shown ? 450 : 0 }
            NumberAnimation { property: "opacity"; duration: 120 }
        }
    }
}

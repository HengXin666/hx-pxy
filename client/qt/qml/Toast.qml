// Short notice at the bottom centre: show(text, isError); fades after a few seconds
import QtQuick
import QtQuick.Layouts

Item {
    id: toast
    property string text
    property bool error: false
    property bool shown: false
    function show(t, isError) {
        text = t;
        error = !!isError;
        hide.interval = error ? 6000 : 2600;
        hide.restart();
        shown = true;
    }

    anchors.horizontalCenter: parent.horizontalCenter
    width: Math.min(box.implicitWidth, parent.width - 80)
    height: box.implicitHeight
    z: 1000
    visible: opacity > 0
    opacity: shown ? 1 : 0
    Behavior on opacity { NumberAnimation { duration: Theme.durFast } }
    Timer { id: hide; onTriggered: toast.shown = false }

    Rectangle {
        anchors.fill: box
        anchors.topMargin: 3
        anchors.bottomMargin: -5
        radius: Theme.radiusLg + 2
        color: Theme.shadow
    }
    Rectangle {
        id: box
        width: parent.width
        implicitWidth: row.implicitWidth + 32
        implicitHeight: row.implicitHeight + 18
        radius: Theme.radiusLg
        color: Theme.popover
        border.color: toast.error ? Theme.destructive : Theme.borderStrong
        RowLayout {
            id: row
            anchors.centerIn: parent
            width: Math.min(implicitWidth, box.width - 32)
            spacing: 8
            Icon { size: 16; path: toast.error ? Icons.error : Icons.checkCircle; color: toast.error ? Theme.destructive : Theme.success }
            Text {
                Layout.fillWidth: true
                text: toast.text
                color: toast.error ? Theme.destructive : Theme.popoverForeground
                font.pixelSize: 13
                elide: Text.ElideRight
            }
        }
        MouseArea { anchors.fill: parent; onClicked: toast.shown = false }
    }
}

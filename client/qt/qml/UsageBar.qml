// Subscription usage bar: brand fill, amber above 80 %, red above 95 %
import QtQuick

Rectangle {
    property real fraction: 0
    implicitHeight: 6
    radius: 3
    color: Theme.muted
    Rectangle {
        width: Math.max(parent.height, parent.width * Math.min(1, parent.fraction))
        height: parent.height
        radius: parent.radius
        visible: parent.fraction > 0
        color: parent.fraction > 0.95 ? Theme.destructive : parent.fraction > 0.8 ? Theme.warning : Theme.brand
        Behavior on width { NumberAnimation { duration: Theme.durBase } }
    }
}

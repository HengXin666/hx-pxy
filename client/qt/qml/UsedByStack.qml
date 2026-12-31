// UsedByStack: who went through one 出口组 or 节点池 node in the last 24 hours (usedBy, CLIENT_API §3.4.2) as
// overlapping marks with a +N, for a row or a folded header. Users with traffic now come first and solid, the rest of
// the window faded; hover a mark for its name and call chain. Set group, or fingerprint for a pool node.
import QtQuick
import HxUi

Row {
    id: root
    property string group: ""
    property string fingerprint: ""
    property int limit: 4
    property int size: 18
    readonly property var chips: {
        usedBy.revision;
        return group.length > 0 ? usedBy.group(group, limit) : fingerprint.length > 0 ? usedBy.node(fingerprint, limit) : [];
    }
    readonly property int total: {
        usedBy.revision;
        return group.length > 0 ? usedBy.groupCount(group) : fingerprint.length > 0 ? usedBy.nodeCount(fingerprint) : 0;
    }
    readonly property bool live: chips.some(c => c.live)

    spacing: -Math.round(size * 0.28)
    visible: total > 0
    opacity: visible ? 1 : 0
    Behavior on opacity { NumberAnimation { duration: Theme.durBase; easing.type: Easing.OutCubic } }

    Repeater {
        model: root.chips
        delegate: Rectangle { // a card-coloured ring so overlapping marks stay apart
            required property var modelData
            required property int index
            z: root.chips.length - index
            width: root.size + 4
            height: width
            radius: width / 2
            color: Theme.card
            border.color: modelData.live ? Theme.border : "transparent"
            ConsumerIcon { anchors.centerIn: parent; chip: parent.modelData; size: root.size - 2 }
        }
    }
    Rectangle {
        visible: root.total > root.chips.length
        width: Math.max(height, more.implicitWidth + 10)
        height: root.size + 4
        radius: height / 2
        color: Theme.muted
        border.color: Theme.card
        border.width: 2
        Text {
            id: more
            anchors.centerIn: parent
            text: "+" + (root.total - root.chips.length)
            color: Theme.mutedForeground
            font.pixelSize: Theme.fontCaption
            font.weight: Font.Medium
        }
    }
}

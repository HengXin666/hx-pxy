// UsedByRow: the 使用者 line inside an opened 出口组: each consumer of the last 24 hours as a pill with its mark and
// name (webx service > desktop name > systemd unit > process), live ones first with a dot, the rest faded; hover one
// for its kind, user and call chain. Nothing to say for a remote server, whose traffic is not in this daemon's ledger.
import QtQuick
import QtQuick.Layouts
import HxUi

RowLayout {
    id: root
    property string group: ""
    property int limit: 12
    readonly property var chips: { usedBy.revision; return usedBy.group(group, limit); }
    readonly property int total: { usedBy.revision; return usedBy.groupCount(group); }

    visible: usedBy.available
    spacing: Theme.space3

    RowLayout {
        Layout.alignment: Qt.AlignTop
        Layout.topMargin: 4
        spacing: Theme.space1
        Icon { name: "users"; size: 13; color: Theme.mutedForeground }
        Text { text: "使用者"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    }
    Flow {
        Layout.fillWidth: true
        spacing: Theme.space2
        Repeater {
            model: root.chips
            delegate: Rectangle {
                id: pill
                required property var modelData
                width: line.implicitWidth + 16
                height: 26
                radius: height / 2
                color: hover.hovered ? Theme.hover : Theme.muted
                border.color: hover.hovered ? Theme.borderStrong : "transparent"
                opacity: modelData.live ? 1 : 0.75
                Behavior on color { ColorAnimation { duration: Theme.durFast } }
                HoverHandler { id: hover }
                Tooltip { shown: hover.hovered; text: mark.tipText }
                Row {
                    id: line
                    anchors.centerIn: parent
                    spacing: 6
                    ConsumerIcon { id: mark; anchors.verticalCenter: parent.verticalCenter; chip: pill.modelData; size: 16; tip: false }
                    Text {
                        anchors.verticalCenter: parent.verticalCenter
                        text: pill.modelData.label
                        color: Theme.foreground
                        font.pixelSize: Theme.fontSmall
                        width: Math.min(implicitWidth, 180)
                        elide: Text.ElideRight
                    }
                    Rectangle {
                        visible: pill.modelData.live
                        anchors.verticalCenter: parent.verticalCenter
                        width: 6; height: 6; radius: 3
                        color: Theme.success
                    }
                }
            }
        }
        Text {
            visible: root.total > root.chips.length
            height: 26
            verticalAlignment: Text.AlignVCenter
            text: "还有 " + (root.total - root.chips.length) + " 个"
            color: Theme.textFaint
            font.pixelSize: Theme.fontSmall
        }
        Text {
            visible: root.total === 0
            height: 26
            verticalAlignment: Text.AlignVCenter
            text: "24 小时内没有流量经过这个组"
            color: Theme.textFaint
            font.pixelSize: Theme.fontSmall
        }
    }
}

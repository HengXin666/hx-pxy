// Segmented control: options [{label, value}], current value; clicking emits picked(value)
import QtQuick
import QtQuick.Layouts

Rectangle {
    id: seg
    property var options: []
    property string value
    property int itemWidth: 76
    signal picked(string value)

    implicitWidth: row.implicitWidth + 8
    implicitHeight: 34
    radius: Theme.radiusMd
    color: Theme.muted
    border.color: Theme.border

    readonly property int currentIndex: {
        for (let i = 0; i < options.length; ++i) if (options[i].value === value) return i;
        return -1;
    }
    Rectangle {
        visible: seg.currentIndex >= 0
        x: 4 + seg.currentIndex * seg.itemWidth
        y: 4
        width: seg.itemWidth
        height: parent.height - 8
        radius: Theme.radiusSm
        color: Theme.dark ? Theme.accent : Theme.card
        border.color: Theme.border
        Behavior on x { NumberAnimation { duration: Theme.durBase; easing.type: Easing.OutCubic } }
    }
    RowLayout {
        id: row
        anchors.centerIn: parent
        spacing: 0
        Repeater {
            model: seg.options
            delegate: Item {
                required property var modelData
                required property int index
                Layout.preferredWidth: seg.itemWidth
                Layout.preferredHeight: seg.height - 8
                Text {
                    anchors.centerIn: parent
                    text: modelData.label
                    color: index === seg.currentIndex ? Theme.foreground : Theme.mutedForeground
                    font.pixelSize: 13
                    font.weight: index === seg.currentIndex ? Font.DemiBold : Font.Normal
                }
                MouseArea {
                    anchors.fill: parent
                    cursorShape: Qt.PointingHandCursor
                    enabled: seg.enabled
                    onClicked: if (modelData.value !== seg.value) seg.picked(modelData.value)
                }
            }
        }
    }
}

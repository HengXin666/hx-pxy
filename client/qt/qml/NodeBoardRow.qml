// NodeBoardRow: one node of the 节点看板: select, state, name, protocol, region, delay, groups, tags, IP grade and band,
// who uses it (icons, live ones solid) and its live rate. row: a NodeBoard node map (src/core/node_board.h).
import QtQuick
import QtQuick.Layouts
import HxUi

Rectangle {
    id: root
    property var row: ({})
    signal toggled()
    signal consumerClicked(string key)

    implicitHeight: 40
    radius: Theme.radiusMd
    color: row.selected ? Theme.brandSoft : hover.hovered ? Theme.hover : "transparent"
    HoverHandler { id: hover }
    TapHandler { onTapped: root.toggled() }

    RowLayout {
        anchors.fill: parent
        anchors.leftMargin: Theme.space2
        anchors.rightMargin: Theme.space2
        spacing: Theme.space2

        IconButton {
            size: 24
            iconSize: 14
            iconName: root.row.selected ? "check" : "square"
            active: !!root.row.selected
            tip: root.row.selected ? "取消选择" : "选择"
            onClicked: root.toggled()
        }
        Badge { dot: true; text: root.row.stateLabel || ""; tone: root.row.stateTone || "neutral" }
        Text {
            Layout.fillWidth: true
            Layout.minimumWidth: 140
            text: root.row.name || ""
            color: root.row.state === "disabled" ? Theme.textFaint : Theme.foreground
            font.pixelSize: Theme.fontBody
            elide: Text.ElideRight
        }
        Badge { text: root.row.protocol || ""; tone: "info"; Layout.preferredWidth: 78 }
        Badge { iconName: "globe"; text: root.row.regionName || ""; Layout.preferredWidth: 72 }
        LatencyPill { size: "sm"; delay: root.row.state === "dead" ? "timeout" : root.row.delay || 0; Layout.preferredWidth: 60
                      tip: root.row.tested ? "上次测速 " + root.row.tested : "还没测过" }
        Text {
            Layout.preferredWidth: 150
            text: root.row.groupCount > 0 ? root.row.groupText : root.row.state === "disabled" ? "不在任何组" : "—"
            color: Theme.mutedForeground
            font.pixelSize: Theme.fontSmall
            elide: Text.ElideRight
        }
        Row {
            Layout.preferredWidth: 120
            spacing: Theme.space1
            clip: true
            Badge { visible: !!root.row.ipGrade; text: "IP " + (root.row.ipGrade || ""); tone: root.row.ipGrade === "A" ? "success" : root.row.ipGrade === "B" ? "info" : "warning" }
            Badge { visible: !!root.row.band && root.row.band !== "unknown"; text: root.row.bandLabel || ""; tone: root.row.bandTone || "neutral" }
            Repeater {
                model: (root.row.tags || []).concat(root.row.ipTags || []).slice(0, 2)
                delegate: Badge { required property var modelData; text: modelData; tone: "brand" }
            }
        }
        Row {
            Layout.preferredWidth: 6 * 22
            spacing: Theme.space1
            Repeater {
                model: root.row.consumers || []
                delegate: ConsumerIcon {
                    required property var modelData
                    chip: modelData
                    TapHandler { onTapped: root.consumerClicked(modelData.key) }
                }
            }
        }
        Text {
            Layout.preferredWidth: 84
            horizontalAlignment: Text.AlignRight
            text: root.row.rateText || (root.row.connections > 0 ? root.row.connections + " 条" : "")
            color: Theme.mutedForeground
            font.family: Theme.fontMono
            font.pixelSize: Theme.fontSmall
        }
    }
}

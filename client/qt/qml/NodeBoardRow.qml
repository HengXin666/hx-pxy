// NodeBoardRow: one node of the 节点看板: select, state, name, protocol, region, delay, speed (median and video band of the
// newest result; a tap opens its history) with 测一下, groups, tags, IP grade and band, who uses it (icons, live ones solid)
// and its live rate. row: a NodeBoard node map (src/core/node_board.h, speed fields from NodeSpeed::speedCell).
import QtQuick
import QtQuick.Layouts
import HxUi

Rectangle {
    id: root
    property var row: ({})
    property bool testing: false  // 测一下 runs on this node
    property bool testBusy: false // some node's test is running (one at a time)
    signal toggled()
    signal consumerClicked(string key)
    signal speedClicked(Item anchor)
    signal testClicked()
    readonly property Item speedAnchor: speedCell  // where the history popover opens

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
        // 网速: median + video band; a tap opens the stored results
        Rectangle {
            id: speedCell
            Layout.preferredWidth: 132
            implicitHeight: 24
            radius: Theme.radiusSm
            color: speedHover.hovered && root.row.hasSpeed ? Theme.hover : "transparent"
            HoverHandler { id: speedHover; cursorShape: root.row.hasSpeed ? Qt.PointingHandCursor : Qt.ArrowCursor }
            TapHandler { onTapped: root.speedClicked(speedCell) }
            Tooltip { shown: speedHover.hovered; text: root.row.speedTip || "" }
            RowLayout {
                anchors.fill: parent
                anchors.leftMargin: 4
                anchors.rightMargin: 4
                spacing: Theme.space1
                Text {
                    Layout.fillWidth: true
                    text: root.row.hasSpeed ? root.row.speedText : "—"
                    color: root.row.hasSpeed ? Theme.foreground : Theme.textFaint
                    font.family: Theme.fontMono
                    font.pixelSize: Theme.fontSmall
                    elide: Text.ElideRight
                }
                Badge { visible: !!root.row.videoBandLabel; text: root.row.videoBandLabel || ""; tone: root.row.videoBandTone || "neutral" }
            }
        }
        IconButton {
            size: 24
            iconSize: 14
            iconName: "gauge"
            busy: root.testing
            enabled: !root.testBusy && root.row.state !== "disabled"
            tip: root.testing ? "正在测网速…" : "测一下: 轻量, 经这个节点测 Cloudflare 与 Apple, 最多 2 MB, 不测视频"
            onClicked: root.testClicked()
        }
        Text {
            Layout.preferredWidth: 130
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

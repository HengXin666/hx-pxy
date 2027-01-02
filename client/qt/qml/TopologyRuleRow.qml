// One rule of 规则拓扑: #index, the rule (type mark, type, payload), → its target as a chip (a group shows its
// current pick), 已改 when retargeted, and the live hits and rate. Clicking the chip asks the page to open the
// picker at it; the funnel keeps only the rules that go to the same target.
import QtQuick
import QtQuick.Layouts
import HxUi

Rectangle {
    id: row
    required property var model
    required property int index
    readonly property var m: model
    property string query: ""
    signal pickTarget(Item chip, var row, string mode)
    signal filterTarget(string target)

    readonly property string kind: m.targetKind || ""
    readonly property color tone: kind === "direct" ? Theme.success : kind === "reject" ? Theme.destructive
        : kind === "missing" ? Theme.warning : kind === "node" ? Theme.info : Theme.brand
    readonly property bool hot: (m.hits || 0) > 0
    readonly property Item chipItem: chip

    function typeIcon(t) {
        const k = (t || "").toUpperCase().replace(/[-_]/g, "");
        if (k.indexOf("DOMAIN") === 0 || k === "GEOSITE") return "globe";
        if (k.indexOf("IPCIDR") === 0 || k.indexOf("SRCIP") === 0 || k === "IPASN") return "network";
        if (k === "GEOIP") return "radar";
        if (k.indexOf("PROCESS") === 0) return "cpu";
        if (k === "RULESET") return "layers";
        if (k === "MATCH") return "route";
        return "hash";
    }
    function esc(t) { return (t || "").replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;"); }
    function highlight(t) {
        const q = query.trim();
        if (q.length === 0 || !t) return esc(t);
        const i = t.toLowerCase().indexOf(q.toLowerCase());
        if (i < 0) return esc(t);
        return esc(t.slice(0, i)) + "<font color='" + Theme.brand + "'><b>" + esc(t.slice(i, i + q.length)) + "</b></font>" + esc(t.slice(i + q.length));
    }

    width: ListView.view ? ListView.view.width : 0
    implicitHeight: 40
    color: hover.hovered ? Theme.hover : "transparent"
    Behavior on color { ColorAnimation { duration: Theme.durFast } }
    Rectangle { anchors.top: parent.top; width: parent.width; height: 1; color: Theme.border; opacity: 0.6; visible: row.index > 0 }
    HoverHandler { id: hover }

    RowLayout {
        anchors.fill: parent
        anchors.leftMargin: Theme.space3
        anchors.rightMargin: Theme.space4
        spacing: Theme.space3
        Text {
            Layout.preferredWidth: 44
            horizontalAlignment: Text.AlignRight
            text: "#" + (row.m.ruleIndex + 1)
            color: Theme.textFaint
            font.pixelSize: Theme.fontCaption
            font.family: Theme.fontMono
        }
        Item {
            Layout.preferredWidth: 18
            Layout.preferredHeight: 18
            BrandIcon { anchors.centerIn: parent; visible: (row.m.brand || "") !== ""; brand: row.m.brand || ""; colored: true; size: 16 }
            Icon { anchors.centerIn: parent; visible: (row.m.brand || "") === ""; name: row.typeIcon(row.m.ruleType); size: 14; color: Theme.textFaint }
        }
        Text {
            Layout.preferredWidth: 118
            text: row.m.fallback ? "MATCH" : (row.m.ruleType || "")
            color: Theme.mutedForeground
            font.pixelSize: Theme.fontSmall
            font.family: Theme.fontMono
            elide: Text.ElideRight
        }
        Text {
            Layout.fillWidth: true
            Layout.minimumWidth: 80
            text: row.m.fallback ? "<font color='" + Theme.textFaint + "'>其余所有流量</font>" : row.highlight(row.m.payload || "—")
            textFormat: Text.StyledText
            color: Theme.foreground
            font.pixelSize: Theme.fontSmall
            font.family: Theme.fontMono
            elide: Text.ElideRight
        }
        Icon { name: "arrow-right"; size: 14; color: row.hot ? row.tone : Theme.textFaint }
        // the target chip: click to change where the rule goes
        Rectangle {
            id: chip
            Layout.preferredWidth: Math.min(260, chipRow.implicitWidth + 20)
            Layout.preferredHeight: 26
            radius: height / 2
            color: Qt.rgba(row.tone.r, row.tone.g, row.tone.b, chipHover.hovered ? (Theme.dark ? 0.26 : 0.18) : (Theme.dark ? 0.16 : 0.11))
            border.width: chip.activeFocus ? 2 : 1
            border.color: chip.activeFocus ? Theme.ring : Qt.rgba(row.tone.r, row.tone.g, row.tone.b, 0.32)
            activeFocusOnTab: true
            Behavior on color { ColorAnimation { duration: Theme.durFast } }
            HoverHandler { id: chipHover; cursorShape: Qt.PointingHandCursor }
            TapHandler { onTapped: row.pickTarget(chip, row.m, "target") }
            Keys.onReturnPressed: row.pickTarget(chip, row.m, "target")
            Keys.onSpacePressed: row.pickTarget(chip, row.m, "target")
            RowLayout {
                id: chipRow
                anchors.centerIn: parent
                width: Math.min(implicitWidth, chip.width - 20)
                spacing: 4
                BrandIcon { visible: (row.m.targetBrand || "") !== ""; brand: row.m.targetBrand || ""; size: 13; color: row.tone }
                Icon {
                    visible: (row.m.targetBrand || "") === ""
                    size: 12
                    color: row.tone
                    name: row.kind === "direct" ? "arrow-up-right" : row.kind === "reject" ? "circle-x" : row.kind === "node" ? "server"
                        : row.kind === "missing" ? "triangle-alert" : row.m.groupUser ? "package" : "layers"
                }
                Text {
                    Layout.fillWidth: true
                    text: row.m.target || "—"
                    color: row.tone
                    font.pixelSize: Theme.fontSmall
                    font.weight: Font.Medium
                    elide: Text.ElideRight
                }
                Text {
                    visible: (row.m.groupNow || "") !== ""
                    Layout.maximumWidth: 110
                    text: "· " + row.m.groupNow
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontCaption
                    elide: Text.ElideRight
                }
                Icon { name: "chevron-down"; size: 12; color: row.tone }
            }
            Spinner { anchors.centerIn: parent; size: 14; running: row.m.busy; visible: row.m.busy }
        }
        Badge { visible: row.m.edited; text: "已改"; tone: "warning" }
        Text {
            Layout.preferredWidth: 112
            horizontalAlignment: Text.AlignRight
            text: row.hot ? row.m.hits + " 连接 · " + backend.formatBytes(row.m.rate) + "/s" : "—"
            color: row.hot ? Theme.foreground : Theme.textFaint
            font.pixelSize: Theme.fontCaption
            font.features: { "tnum": 1 }
        }
        Item {
            Layout.preferredWidth: 52
            Layout.preferredHeight: 24
            RowLayout {
                anchors.right: parent.right
                anchors.verticalCenter: parent.verticalCenter
                spacing: 0
                opacity: hover.hovered ? 1 : 0
                Behavior on opacity { NumberAnimation { duration: Theme.durFast } }
                IconButton {
                    visible: row.kind === "group" && row.m.groupType === "select"
                    iconName: "repeat"
                    size: 24
                    iconSize: 13
                    tip: "切换 " + row.m.target + " 的当前节点"
                    onClicked: row.pickTarget(chip, row.m, "member")
                }
                IconButton {
                    iconName: "funnel"
                    size: 24
                    iconSize: 13
                    tip: "只看去 " + row.m.target + " 的规则"
                    onClicked: row.filterTarget(row.m.target)
                }
            }
        }
    }
}

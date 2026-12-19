// 规则: the compiled rule table folded into groups by hx-pxyd (GET /rules/groups): by segment (adjacent rules of
// one source and policy, in match order), source, policy or rule type. Groups start collapsed with their counts;
// search runs server-side and opens the groups it hits. Rule providers (RULE-SET sources) list above, each
// with a refresh button.
import QtQuick
import QtQuick.Layouts
import Qt.labs.qmlmodels
import HxUi

Page {
    id: page
    readonly property var rg: backend.ruleGroups
    readonly property var modes: ["segment", "source", "proxy", "type"]

    function sourceTint(s) {
        if (s === "client") return Theme.warning;
        if (s.indexOf("enhancement:") === 0) return Theme.brand;
        if (s.indexOf("global:") === 0) return Theme.info;
        return Theme.mutedForeground;
    }
    // screenshot: everything open, or everything folded
    function demo(open) { rg.expandAll(open); }
    function proxyTint(v) { return v === "DIRECT" ? Theme.success : v === "REJECT" ? Theme.destructive : Theme.brand; }

    scrollable: false
    title: "规则"
    subtitle: (rg.query.length > 0 ? rg.matched + " / " + rg.total + " 条匹配" : rg.total + " 条")
              + " · " + rg.groupCount + " 组 · 从上到下匹配, 第一条命中即生效"
    actions: [
        SearchField {
            width: 260
            size: "sm"
            placeholderText: "搜索 类型 / 内容 / 策略 / 来源"
            onTextChanged: page.rg.query = text
        }
    ]

    Flow {
        Layout.fillWidth: true
        spacing: Theme.space3
        Row {
            spacing: Theme.space2
            Text { anchors.verticalCenter: parent.verticalCenter; text: "归组"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
            SegmentedControl {
                size: "sm"
                model: ["按段", "按来源", "按策略", "按类型"]
                currentIndex: Math.max(0, page.modes.indexOf(page.rg.by))
                onActivated: i => page.rg.by = page.modes[i]
            }
        }
        Button { size: "sm"; kind: "secondary"; iconName: "chevrons-up-down"; text: "全部展开"; onClicked: page.rg.expandAll(true) }
        Button { size: "sm"; kind: "ghost"; iconName: "chevrons-down-up"; text: "全部收起"; onClicked: page.rg.expandAll(false) }
        Spinner { visible: page.rg.loading; size: 16 }
    }

    Card {
        Layout.fillWidth: true
        visible: backend.ruleProviders.count > 0
        padding: Theme.space2
        spacing: 0
        Collapsible {
            Layout.fillWidth: true
            title: "规则集"
            subtitle: backend.ruleProviders.count + " 个 rule-provider · RULE-SET 从这里取规则"
            iconName: "layers"
            expanded: false
            Repeater {
                model: backend.ruleProviders
                delegate: RowLayout {
                    required property string name
                    required property string behavior
                    required property string format
                    required property string vehicle
                    required property int ruleCount
                    required property string updated
                    required property bool refreshing
                    Layout.fillWidth: true
                    Layout.leftMargin: Theme.space3
                    Layout.rightMargin: Theme.space2
                    implicitHeight: 34
                    spacing: Theme.space3
                    Text {
                        Layout.fillWidth: true
                        text: name
                        color: Theme.foreground
                        font.pixelSize: Theme.fontBody
                        font.family: Theme.fontMono
                        elide: Text.ElideRight
                    }
                    Tag { text: behavior }
                    Text { text: ruleCount + " 条"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
                    Text { text: vehicle + " · " + format; color: Theme.textFaint; font.pixelSize: Theme.fontSmall }
                    Text { text: "更新 " + updated; color: Theme.textFaint; font.pixelSize: Theme.fontSmall }
                    IconButton {
                        iconName: "refresh-cw"
                        size: 26
                        iconSize: 14
                        busy: refreshing
                        tip: "立即更新"
                        enabled: backend.connected && !refreshing && vehicle !== "Inline"
                        onClicked: backend.refreshRuleProvider(name)
                    }
                }
            }
        }
    }

    Card {
        Layout.fillWidth: true
        Layout.fillHeight: true
        fillContent: true
        padding: 0
        spacing: 0
        ListView {
            id: list
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            model: page.rg
            boundsBehavior: Flickable.StopAtBounds
            ScrollBar.vertical: ScrollBar {}
            delegate: DelegateChooser {
                role: "kind"
                DelegateChoice { roleValue: "group"; delegate: groupRow }
                DelegateChoice { roleValue: "rule"; delegate: ruleRow }
            }
            EmptyState {
                anchors.centerIn: parent
                visible: list.count === 0 && !page.rg.loading
                iconName: backend.connected ? "list" : "unplug"
                title: !backend.connected ? "未连接" : page.rg.query.length > 0 ? "没有匹配的规则" : "规则表为空"
            }
        }
    }

    Component {
        id: groupRow
        Rectangle {
            id: gr
            required property var model
            required property int index
            readonly property var m: model
            width: ListView.view ? ListView.view.width : 0
            implicitHeight: 44
            color: hover.hovered ? Theme.hover : "transparent"
            Rectangle { anchors.top: parent.top; width: parent.width; height: 1; color: Theme.border; visible: gr.index > 0 }
            HoverHandler { id: hover; cursorShape: Qt.PointingHandCursor }
            TapHandler { onTapped: page.rg.toggle(m.groupKey) }
            RowLayout {
                anchors.fill: parent
                anchors.leftMargin: Theme.space3
                anchors.rightMargin: Theme.space4
                spacing: Theme.space3
                Icon { name: m.expanded ? "chevron-down" : "chevron-right"; size: 14; color: Theme.mutedForeground }
                Text {
                    Layout.fillWidth: true
                    text: m.label || ""
                    color: Theme.foreground
                    font.pixelSize: Theme.fontBody
                    font.weight: Font.DemiBold
                    elide: Text.ElideRight
                }
                Text {
                    visible: page.rg.by === "segment"
                    text: m.range || ""
                    color: Theme.textFaint
                    font.pixelSize: Theme.fontSmall
                    font.family: Theme.fontMono
                }
                Tag { visible: (m.ruleSets || 0) > 0; text: m.ruleSets + " 个规则集 · 覆盖 " + m.coverage }
                Badge {
                    text: page.rg.query.length > 0 && m.count !== m.total ? m.count + " / " + m.total : String(m.count)
                    tone: page.rg.query.length > 0 ? "info" : "neutral"
                }
            }
        }
    }

    Component {
        id: ruleRow
        Item {
            required property var model
            readonly property var m: model
            width: ListView.view ? ListView.view.width : 0
            implicitHeight: 30
            RowLayout {
                anchors.fill: parent
                anchors.leftMargin: Theme.space8
                anchors.rightMargin: Theme.space4
                spacing: Theme.space3
                Text {
                    Layout.preferredWidth: 48
                    horizontalAlignment: Text.AlignRight
                    text: "#" + m.ruleIndex
                    color: Theme.textFaint
                    font.pixelSize: Theme.fontSmall
                    font.family: Theme.fontMono
                }
                Text {
                    Layout.preferredWidth: 130
                    text: m.ruleType || ""
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall
                    font.family: Theme.fontMono
                    elide: Text.ElideRight
                }
                Text {
                    Layout.fillWidth: true
                    text: (m.payload || "—") + (m.setText ? "  (" + m.setText + ")" : "")
                    color: Theme.foreground
                    font.pixelSize: Theme.fontSmall
                    font.family: Theme.fontMono
                    elide: Text.ElideMiddle
                }
                Text {
                    Layout.preferredWidth: 140
                    horizontalAlignment: Text.AlignRight
                    text: m.proxy || ""
                    color: page.proxyTint(m.proxy)
                    font.pixelSize: Theme.fontSmall
                    elide: Text.ElideRight
                }
                Text {
                    visible: page.rg.by !== "segment" && page.rg.by !== "source"
                    Layout.preferredWidth: 110
                    text: m.sourceLabel || ""
                    color: page.sourceTint(m.source || "")
                    font.pixelSize: Theme.fontSmall
                    elide: Text.ElideRight
                }
            }
        }
    }
}

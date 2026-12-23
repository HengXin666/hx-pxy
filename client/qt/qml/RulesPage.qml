// 规则: the compiled rule table folded into groups by hx-pxyd (GET /rules/groups): by segment (adjacent rules of
// one source and policy, in match order), source, policy or rule type. Groups start collapsed with their counts;
// search runs server-side, opens the groups it hits and highlights the hits. Each rule shows the product mark its
// payload names (RULE-SET openai, DOMAIN-SUFFIX netflix.com; brand roles are matched once in C++) or a type
// glyph, and its policy as a PolicyChip. Rule providers (RULE-SET sources) list above with type, count, update
// time and an update button.
import QtQuick
import QtQuick.Layouts
import Qt.labs.qmlmodels
import HxUi

Page {
    id: page
    readonly property var rg: backend.ruleGroups
    readonly property var modes: ["segment", "source", "proxy", "type"]
    property bool providersOpen: false

    function sourceTint(s) {
        if (s === "client") return Theme.warning;
        if (s.indexOf("enhancement:") === 0) return Theme.brand;
        if (s.indexOf("global:") === 0) return Theme.info;
        return Theme.mutedForeground;
    }
    // screenshot: everything open, or everything folded
    function demo(open) { rg.expandAll(open); providersOpen = open; }
    // Lucide glyph for a rule type without a product mark (hx-pxyd spells types DomainSuffix, Mihomo DOMAIN-SUFFIX)
    function typeIcon(t) {
        const k = (t || "").toUpperCase().replace(/[-_]/g, "");
        if (k.indexOf("DOMAIN") === 0 || k === "GEOSITE") return "globe";
        if (k.indexOf("IPCIDR") === 0 || k.indexOf("SRCIP") === 0 || k === "IPASN") return "network";
        if (k === "GEOIP") return "radar";
        if (k.indexOf("PROCESS") === 0) return "cpu";
        if (k === "RULESET") return "layers";
        if (k === "MATCH") return "route";
        if (k.indexOf("PORT") >= 0 || k.indexOf("NETWORK") >= 0) return "plug";
        return "hash";
    }
    // search hits wrapped in the brand colour (StyledText); plain text when there is no query
    function esc(t) { return t.replace(/&/g, "&amp;").replace(/</g, "&lt;").replace(/>/g, "&gt;"); }
    function highlight(t) {
        const q = rg.query.trim();
        if (q.length === 0 || !t) return esc(t || "");
        const lower = t.toLowerCase(), ql = q.toLowerCase();
        let out = "", i = 0;
        for (let j = lower.indexOf(ql); j >= 0; j = lower.indexOf(ql, i)) {
            out += esc(t.slice(i, j)) + "<font color='" + Theme.brand + "'><b>" + esc(t.slice(j, j + q.length)) + "</b></font>";
            i = j + q.length;
        }
        return out + esc(t.slice(i));
    }

    scrollable: false
    title: "规则"
    subtitle: "决定每个网站走代理, 直连还是拦截; 来自当前订阅, 从上往下第一条命中的生效\n"
              + (rg.query.length > 0 ? rg.matched + " / " + rg.total + " 条命中" : rg.total + " 条") + " · " + rg.groupCount + " 组"
    actions: [
        InfoTip { anchors.verticalCenter: parent.verticalCenter; label: "了解更多"; text: "一条规则 = 条件 + 去向。条件是域名, IP 段, 进程名或规则集 (rule-provider: 订阅里引用的一组域名 / IP 清单);"
                + " 去向 (策略) 是 DIRECT 直连, REJECT 拦截, 或一个代理组。\n只在「规则」模式下生效; 概览右上角切到「全局」时全部走代理, 「直连」时全部不走代理。\n"
                + "想改规则: 订阅 → 自定义改动 (增强层)。" },
        SearchField {
            width: 260
            size: "sm"
            placeholderText: "搜索规则 / 策略 / 来源"
            onTextChanged: page.rg.query = text
            HoverHandler { id: searchHover }
            Tooltip { shown: searchHover.hovered; text: "从上到下匹配, 第一条命中即生效" }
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
            subtitle: backend.ruleProviders.count + " 个 · 订阅引用的域名 / IP 清单 (rule-provider), 规则里按名字使用"
            iconName: "layers"
            expanded: page.providersOpen
            onToggled: want => page.providersOpen = want
            autoToggle: false
            Repeater {
                model: backend.ruleProviders
                delegate: Rectangle {
                    id: prow
                    required property string name
                    required property string behavior
                    required property string format
                    required property string vehicle
                    required property int ruleCount
                    required property string updated
                    required property bool refreshing
                    required property string brand
                    Layout.fillWidth: true
                    implicitHeight: 38
                    radius: Theme.radiusSm
                    color: phover.hovered ? Theme.hover : "transparent"
                    HoverHandler { id: phover }
                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: Theme.space2
                        anchors.rightMargin: Theme.space1
                        spacing: Theme.space3
                        Item {
                            Layout.preferredWidth: 22
                            Layout.preferredHeight: 22
                            BrandIcon { anchors.centerIn: parent; visible: prow.brand !== ""; brand: prow.brand; colored: true; size: 18 }
                            Icon { anchors.centerIn: parent; visible: prow.brand === ""; name: "layers"; size: 16; color: Theme.textFaint }
                        }
                        Text {
                            Layout.fillWidth: true
                            text: page.highlight(prow.name)
                            textFormat: page.rg.query.length > 0 ? Text.StyledText : Text.PlainText
                            color: Theme.foreground
                            font.pixelSize: Theme.fontBody
                            font.family: Theme.fontMono
                            elide: Text.ElideRight
                        }
                        Tag { text: prow.behavior }
                        Text {
                            Layout.preferredWidth: 72
                            horizontalAlignment: Text.AlignRight
                            text: prow.ruleCount.toLocaleString(Qt.locale("en_US"), "f", 0) + " 条"
                            color: Theme.mutedForeground
                            font.pixelSize: Theme.fontSmall
                            font.features: { "tnum": 1 }
                        }
                        Text {
                            Layout.preferredWidth: 96
                            text: prow.vehicle + " · " + prow.format.replace("Rule", "")
                            color: Theme.textFaint
                            font.pixelSize: Theme.fontCaption
                            elide: Text.ElideRight
                        }
                        Row {
                            Layout.preferredWidth: 92
                            spacing: 4
                            Icon { anchors.verticalCenter: parent.verticalCenter; name: "clock"; size: 12; color: Theme.textFaint }
                            Text {
                                anchors.verticalCenter: parent.verticalCenter
                                text: prow.updated
                                color: Theme.textFaint
                                font.pixelSize: Theme.fontCaption
                                font.features: { "tnum": 1 }
                            }
                        }
                        IconButton {
                            iconName: "refresh-cw"
                            size: 26
                            iconSize: 14
                            busy: prow.refreshing
                            tip: prow.vehicle === "Inline" ? "内联规则集, 无需更新" : prow.refreshing ? "更新中…" : "更新"
                            enabled: backend.connected && !prow.refreshing && prow.vehicle !== "Inline"
                            onClicked: backend.refreshRuleProvider(prow.name)
                        }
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
                text: !backend.connected ? "等待 hx-pxyd 启动" : page.rg.query.length > 0 ? "换个关键词试试"
                    : "规则来自订阅; 先到「订阅」页导入并启用一份"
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
            Behavior on color { ColorAnimation { duration: Theme.durFast } }
            Rectangle { anchors.top: parent.top; width: parent.width; height: 1; color: Theme.border; visible: gr.index > 0 }
            HoverHandler { id: hover; cursorShape: Qt.PointingHandCursor }
            TapHandler { onTapped: page.rg.toggle(gr.m.groupKey) }
            RowLayout {
                anchors.fill: parent
                anchors.leftMargin: Theme.space3
                anchors.rightMargin: Theme.space4
                spacing: Theme.space3
                Icon {
                    name: "chevron-right"
                    size: 14
                    color: Theme.mutedForeground
                    rotation: gr.m.expanded ? 90 : 0
                    Behavior on rotation { NumberAnimation { duration: Theme.durFast } }
                }
                BrandIcon { visible: (gr.m.brand || "") !== ""; brand: gr.m.brand || ""; colored: true; size: 16 }
                Text {
                    Layout.fillWidth: true
                    text: gr.m.label || ""
                    color: Theme.foreground
                    font.pixelSize: Theme.fontBody
                    font.weight: Font.DemiBold
                    elide: Text.ElideRight
                }
                Text {
                    visible: page.rg.by === "segment"
                    text: gr.m.range || ""
                    color: Theme.textFaint
                    font.pixelSize: Theme.fontSmall
                    font.family: Theme.fontMono
                }
                Tag { visible: (gr.m.ruleSets || 0) > 0; text: gr.m.ruleSets + " 个规则集 · " + gr.m.coverage + " 条" }
                PolicyChip {
                    visible: page.rg.by === "segment" && (gr.m.proxy || "") !== ""
                    text: gr.m.proxy || ""
                    brand: gr.m.proxyBrand || ""
                    maxWidth: 140
                }
                Badge {
                    text: page.rg.query.length > 0 && gr.m.count !== gr.m.total ? gr.m.count + " / " + gr.m.total : String(gr.m.count)
                    tone: page.rg.query.length > 0 ? "info" : "neutral"
                }
            }
        }
    }

    Component {
        id: ruleRow
        Rectangle {
            id: rr
            required property var model
            readonly property var m: model
            width: ListView.view ? ListView.view.width : 0
            implicitHeight: 32
            color: rhover.hovered ? Theme.hover : "transparent"
            HoverHandler { id: rhover }
            RowLayout {
                anchors.fill: parent
                anchors.leftMargin: Theme.space6
                anchors.rightMargin: Theme.space4
                spacing: Theme.space3
                Text {
                    Layout.preferredWidth: 44
                    horizontalAlignment: Text.AlignRight
                    text: "#" + rr.m.ruleIndex
                    color: Theme.textFaint
                    font.pixelSize: Theme.fontCaption
                    font.family: Theme.fontMono
                }
                Item {
                    Layout.preferredWidth: 18
                    Layout.preferredHeight: 18
                    BrandIcon { anchors.centerIn: parent; visible: (rr.m.brand || "") !== ""; brand: rr.m.brand || ""; colored: true; size: 16 }
                    Icon { anchors.centerIn: parent; visible: (rr.m.brand || "") === ""; name: page.typeIcon(rr.m.ruleType); size: 14; color: Theme.textFaint }
                }
                Text {
                    Layout.preferredWidth: 120
                    text: page.highlight(rr.m.ruleType || "")
                    textFormat: page.rg.query.length > 0 ? Text.StyledText : Text.PlainText
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall
                    font.family: Theme.fontMono
                    elide: Text.ElideRight
                }
                Text {
                    Layout.fillWidth: true
                    text: page.highlight(rr.m.payload || "—") + (rr.m.setText ? "<font color='" + Theme.textFaint + "'>  " + page.esc(rr.m.setText) + "</font>" : "")
                    textFormat: Text.StyledText
                    color: Theme.foreground
                    font.pixelSize: Theme.fontSmall
                    font.family: Theme.fontMono
                    elide: Text.ElideRight
                }
                Item {
                    Layout.preferredWidth: 150
                    Layout.preferredHeight: 20
                    PolicyChip {
                        anchors.right: parent.right
                        anchors.verticalCenter: parent.verticalCenter
                        text: rr.m.proxy || ""
                        brand: rr.m.proxyBrand || ""
                        maxWidth: 150
                    }
                }
                Text {
                    visible: page.rg.by !== "segment" && page.rg.by !== "source"
                    Layout.preferredWidth: 100
                    text: rr.m.sourceLabel || ""
                    color: page.sourceTint(rr.m.source || "")
                    font.pixelSize: Theme.fontSmall
                    elide: Text.ElideRight
                }
            }
        }
    }
}

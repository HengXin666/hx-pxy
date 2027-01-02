// 规则拓扑 (#252): every rule of the running config in match order and where it goes (a group and its current node,
// a node, DIRECT or REJECT), with live hits. Click a target to change it right here in a floating picker, switch a
// select group's node from the same place, and keep your own node groups. Search and filters run in hx-pxyd and
// the list pages as it scrolls, so thousands of rules and nodes stay smooth. Live only while the page is shown.
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page
    readonly property var topo: ruleTopology
    readonly property var kindKeys: ["", "group", "node", "direct", "reject"]

    function kindCount(k) { return k === "" ? topo.allRules : (topo.kinds[k] || 0); }
    // screenshot mode: the picker open on the first group rule, or the node group dialog
    function demo(name) {
        picker.close();
        groupDialog.close();
        if (name === "rule-topology-picker") shotTimer.start();
        if (name === "rule-topology-group") groupDialog.openFor(topo.nodeGroups.names.length > 0 ? topo.nodeGroups.names[0] : "");
    }
    function closeOverlays() { shotTimer.stop(); picker.close(); groupDialog.close(); }

    // retries until the first page is in (the screenshot waits 1.4 s)
    Timer {
        id: shotTimer
        interval: 100
        repeat: true
        property int tries: 0
        onRunningChanged: if (running) tries = 0
        onTriggered: {
            if (++tries > 10) return stop();
            for (let i = 0; i < list.count; ++i) {
                const it = list.itemAtIndex(i);
                if (it && it.kind === "group") { stop(); return it.pickTarget(it.chipItem, it.m, "target"); }
            }
        }
    }
    Binding { target: page.topo; property: "active"; value: page.visible && backend.connected }
    Connections {
        target: page.topo
        function onRetargeted(ok, message) { backend.toast(message, !ok); }
        // 清除筛选 empties the query: the field follows
        function onFilterChanged() { if (searchField.text !== page.topo.query) searchField.text = page.topo.query; }
    }

    scrollable: false
    title: "规则拓扑"
    subtitle: "每条规则按匹配顺序去哪: 代理组, 节点, 直连还是拦截; 点去向就地改, 立即生效\n"
              + (!backend.connected ? "未连接"
                 : (topo.total !== topo.allRules ? topo.total + " / " : "") + topo.allRules + " 条规则"
                   + (topo.hitsKnown ? " · " + topo.connections + " 条连接在用" : ""))
    actions: [
        SearchField {
            id: searchField
            width: 260
            size: "sm"
            placeholderText: "搜索规则 (域名, 规则集, 去向)"
            onTextChanged: page.topo.query = text
        },
        Button { size: "sm"; kind: "primary"; iconName: "plus"; text: "新建节点组"; onClicked: groupDialog.openFor("") }
    ]

    Flow {
        Layout.fillWidth: true
        spacing: Theme.space3
        SegmentedControl {
            size: "sm"
            model: [{ text: "全部 " + page.kindCount("") }, { text: "代理组 " + page.kindCount("group"), icon: "layers" },
                    { text: "节点 " + page.kindCount("node"), icon: "server" }, { text: "直连 " + page.kindCount("direct"), icon: "arrow-up-right" },
                    { text: "拦截 " + page.kindCount("reject"), icon: "circle-x" }]
            currentIndex: Math.max(0, page.kindKeys.indexOf(page.topo.kind))
            onActivated: i => page.topo.kind = page.kindKeys[i]
        }
        Tag { text: "有命中"; iconName: "activity"; selected: page.topo.hitsOnly; onClicked: page.topo.hitsOnly = !page.topo.hitsOnly }
        Tag { text: "我改过的"; iconName: "pencil"; selected: page.topo.editedOnly; onClicked: page.topo.editedOnly = !page.topo.editedOnly }
        Tag { visible: page.topo.target !== ""; text: "去向: " + page.topo.target; iconName: "funnel"; selected: true; removable: true; onRemoved: page.topo.target = "" }
        Button {
            visible: page.topo.query !== "" || page.topo.target !== "" || page.topo.kind !== "" || page.topo.hitsOnly || page.topo.editedOnly
            size: "sm"
            kind: "ghost"
            text: "清除筛选"
            onClicked: page.topo.clearFilters()
        }
        Spinner { visible: page.topo.loading; size: 16 }
    }

    // the user's own node groups: click one to edit it, or filter the rules that use it
    Card {
        Layout.fillWidth: true
        padding: Theme.space3
        spacing: Theme.space2
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space2
            Icon { name: "package"; size: 14; color: Theme.brand }
            Text { text: "我的节点组"; color: Theme.foreground; font.pixelSize: Theme.fontSmall; font.weight: Font.DemiBold }
            Text {
                Layout.fillWidth: true
                text: page.topo.nodeGroups.groups.count === 0 ? "还没有; 挑几个节点建一组, 让 Mihomo 在组里自动选最快或故障转移" : "点组名编辑, 漏斗只看用它的规则"
                color: Theme.textFaint
                font.pixelSize: Theme.fontCaption
                elide: Text.ElideRight
            }
        }
        Flow {
            visible: page.topo.nodeGroups.groups.count > 0
            Layout.fillWidth: true
            spacing: Theme.space2
            Repeater {
                model: page.topo.nodeGroups.groups
                delegate: Row {
                    required property string name
                    required property string type
                    required property int count
                    spacing: 0
                    Tag {
                        text: name + " · " + ({ "url-test": "最快", "fallback": "故障转移", "load-balance": "负载均衡", "select": "手选" })[type] + " · " + count + " 个"
                        iconName: "pencil"
                        onClicked: groupDialog.openFor(name)
                    }
                    IconButton { iconName: "funnel"; size: 24; iconSize: 12; tip: "只看去 " + name + " 的规则"; onClicked: page.topo.target = name }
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
            model: page.topo.rows
            boundsBehavior: Flickable.StopAtBounds
            reuseItems: true
            cacheBuffer: 400
            ScrollBar.vertical: ScrollBar {}
            onAtYEndChanged: if (atYEnd && page.topo.hasMore) page.topo.loadMore()
            delegate: TopologyRuleRow {
                query: page.topo.query
                onPickTarget: (chip, row, mode) => picker.openFor(chip, row, mode)
                onFilterTarget: t => page.topo.target = t
            }
            footer: Item {
                width: ListView.view ? ListView.view.width : 0
                height: page.topo.hasMore ? 44 : 0
                visible: page.topo.hasMore
                Button {
                    anchors.centerIn: parent
                    size: "sm"
                    kind: "ghost"
                    loading: page.topo.loading
                    text: "已显示 " + list.count + " / " + page.topo.total + " 条, 加载更多"
                    onClicked: page.topo.loadMore()
                }
            }
            EmptyState {
                anchors.centerIn: parent
                visible: list.count === 0 && !page.topo.loading
                iconName: !backend.connected ? "unplug" : page.topo.error !== "" ? "circle-alert" : "route"
                title: !backend.connected ? "未连接" : page.topo.error !== "" ? "读不到规则" : page.topo.allRules > 0 ? "没有符合筛选的规则" : "规则表为空"
                text: !backend.connected ? "等待 hx-pxyd 启动" : page.topo.error !== "" ? page.topo.error
                    : page.topo.allRules > 0 ? "换个关键词或清除筛选" : "规则来自订阅; 先到「订阅」页导入并启用一份"
                actionText: page.topo.allRules > 0 && backend.connected ? "清除筛选" : ""
                onAction: page.topo.clearFilters()
            }
        }
    }

    TargetPicker { id: picker }
    NodeGroupDialog { id: groupDialog }
}

// 代理: proxy groups as collapsible cards with node grids, like Clash Verge; filter, test a whole group,
// click to select, right click a node for more. One toolbar row sets node order and the latency test kind (menus),
// hides timed-out nodes and opens the speed test; the longer explanation and filter syntax sit in 了解更多.
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page

    function closeOverlays() { demoTimer.stop(); contentY = 0; menu.close(); sortMenu.close(); modeMenu.close(); groupActions.close(); speedDialog.close(); confirmDelete.close(); refused.close(); auditDialog.close(); }
    // screenshot: a group test halfway (tiles streaming in), the ⋯ menu, the refused delete
    function demoStreaming() { backend.groups.expandAll(true); backend.testGroup("良心云"); }
    // screenshot: two nodes measuring after a click on their pills, scrolled so the group header sticks
    function demoTesting() {
        backend.groups.expandAll(true);
        demoTimer.ticks = 0;
        demoTimer.start();
        Qt.callLater(() => page.contentY = 150);
    }
    // screenshot: every group folded (brand marks, type tags) but 🎥 Netflix, its current node located
    function demoGroups() {
        backend.groups.expandAll(false);
        backend.groups.setExpanded("🎥 Netflix", true);
    }
    // the mock answers within ~1 s; keep re-clicking so the spinners are up when the shot is taken
    Timer {
        id: demoTimer
        property int ticks: 0
        interval: 100
        repeat: true
        onTriggered: {
            backend.testNode("🇭🇰香港03");
            backend.testNode("🇯🇵日本东京02");
            if (++ticks > 40) stop();
        }
    }
    Keys.onPressed: e => {
        if (e.key === Qt.Key_Slash && !filterField.activeFocus) { filterField.forceActiveFocus(); e.accepted = true; }
    }
    function demoGroupMenu() { groupActions.openFor("CLAUDE", false, null); }
    function demoRefused() { backend.deleteGroup("良心云"); }
    // screenshot: the speed test dialog with a finished run from the mock
    function demoIpAudit() { auditDialog.openForNode("香港 01"); }
    function demoSpeedTest() { speedDialog.openFor(""); backend.speedTest.start(backend.defaultSpeedTarget()); }
    // screenshot: the node menu over the first expanded group
    function demoMenu() {
        backend.groups.expandAll(true);
        Qt.callLater(() => menu.openFor("", "香港 01", true, page.width / 2 - 120, 260));
    }

    // on open, bring the node in use into view (its group is the one that starts expanded)
    property bool located: false
    onVisibleChanged: if (visible && !located) locateTimer.restart()
    Component.onCompleted: locateTimer.restart()
    Timer {
        id: locateTimer
        interval: Theme.durBase + 80
        onTriggered: {
            for (let i = 0; i < groupRep.count; ++i) {
                const c = groupRep.itemAt(i);
                if (c && c.expanded && c.now.length > 0) { c.locate(); page.located = true; return; }
            }
        }
    }

    title: "代理组"
    subtitle: "给每个代理组选节点, 测延迟\n" + backend.groups.count + " 组"
              + (backend.status.mode === "global" ? " · 全局: 走 GLOBAL" : "")
              + (backend.status.mode === "direct" ? " · 直连: 选择不生效" : "")
    actions: [
        InfoTip {
            anchors.verticalCenter: parent.verticalCenter
            label: "了解更多"
            text: "代理组来自当前订阅: 本机流量按规则进某个组, 组再选出口节点\n"
                  + "几百个成员以上的大组默认收起, 展开后边滚边显示\n"
                  + "筛选对所有组生效: 名称或协议 香港 · 多选 香港|日本 · 正则 /^HK\\d+/\n"
                  + "延迟 delay<200 · delay=timeout · 协议 type=vless · udp; 空格分隔为且, ! 取反"
        },
        SearchField {
            id: filterField
            width: 220
            size: "sm"
            placeholderText: "筛选  delay<200 · type=vless"
            onTextChanged: backend.groups.filter = text
        }
    ]

    // view and test controls in one row; every choice persists in UiPrefs
    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.space2
        readonly property var sorts: [{ k: "config", t: "配置顺序", i: "list" }, { k: "name", t: "名称", i: "arrow-down-a-z" },
                                      { k: "latency", t: "延迟", i: "arrow-down-wide-narrow" }]
        readonly property var sortNow: sorts.find(x => x.k === backend.prefs.proxySort) || sorts[0]
        Button {
            id: sortButton
            size: "sm"
            kind: "ghost"
            iconName: parent.sortNow.i
            text: "按" + parent.sortNow.t
            tip: "节点排序"
            onClicked: sortMenu.popup(sortButton, 0, sortButton.height + 4)
        }
        Button {
            id: modeButton
            size: "sm"
            kind: "ghost"
            iconName: backend.prefs.latencyMode === "real" ? "timer" : "zap"
            text: backend.prefs.latencyMode === "real" ? "真延迟" : "URL 测试"
            tip: "测延迟的方式"
            onClicked: modeMenu.popup(modeButton, 0, modeButton.height + 4)
        }
        Rectangle { Layout.preferredWidth: 1; Layout.preferredHeight: 16; color: Theme.border }
        ToggleSwitch {
            checked: backend.prefs.hideUnreachable
            onToggled: backend.prefs.hideUnreachable = checked
        }
        Text { text: "隐藏超时"; color: Theme.foreground; font.pixelSize: Theme.fontSmall }
        ToggleSwitch {
            visible: backend.groups.hiddenCount > 0 || backend.groups.showHidden
            Layout.leftMargin: Theme.space2
            checked: backend.groups.showHidden
            onToggled: backend.groups.showHidden = checked
        }
        Text {
            visible: backend.groups.hiddenCount > 0 || backend.groups.showHidden
            text: "显示已隐藏 (" + backend.groups.hiddenCount + ")"
            color: Theme.foreground
            font.pixelSize: Theme.fontSmall
        }
        Text {
            Layout.fillWidth: true
            Layout.leftMargin: Theme.space2
            text: backend.realTestGroup.length > 0 ? "真延迟逐个测试中: " + backend.realTestGroup : ""
            color: Theme.textFaint
            font.pixelSize: Theme.fontSmall
            elide: Text.ElideRight
        }
        Button {
            size: "sm"
            kind: "secondary"
            iconName: "gauge"
            text: "网速测试"
            enabled: backend.connected
            onClicked: speedDialog.openFor("")
        }
        IconButton { iconName: "chevrons-up-down"; size: 28; iconSize: 15; tip: "全部展开"; onClicked: backend.groups.expandAll(true) }
        IconButton { iconName: "chevrons-down-up"; size: 28; iconSize: 15; tip: "全部收起"; onClicked: backend.groups.expandAll(false) }
    }
    Menu {
        id: sortMenu
        MenuItem { text: "按配置顺序"; checkable: true; checked: backend.prefs.proxySort === "config"; onTriggered: backend.prefs.proxySort = "config" }
        MenuItem { text: "按名称"; checkable: true; checked: backend.prefs.proxySort === "name"; onTriggered: backend.prefs.proxySort = "name" }
        MenuItem { text: "按延迟 (快的在前)"; checkable: true; checked: backend.prefs.proxySort === "latency"; onTriggered: backend.prefs.proxySort = "latency" }
    }
    Menu {
        id: modeMenu
        MenuItem { text: "URL 测试: 经节点请求测速地址"; checkable: true; checked: backend.prefs.latencyMode !== "real"; onTriggered: backend.prefs.latencyMode = "url" }
        MenuItem { text: "真延迟: 逐个完整握手, 更准更慢"; checkable: true; checked: backend.prefs.latencyMode === "real"; onTriggered: backend.prefs.latencyMode = "real" }
    }

    Repeater {
        id: groupRep
        model: backend.groups
        delegate: GroupCard { nodeMenu: menu; groupMenu: groupActions; flick: page }
    }

    EmptyState {
        visible: backend.groups.count === 0
        Layout.fillWidth: true
        Layout.topMargin: Theme.space8
        iconName: backend.connected ? "globe" : "unplug"
        title: backend.connected ? "没有代理组" : "未连接"
        text: backend.connected ? "当前配置里没有代理组, 去 配置 页添加订阅" : "连上 hx-pxyd 后显示代理组"
    }

    Menu {
        id: menu
        property string group
        property string node
        property bool canSelect
        function openFor(g, n, sel, x, y) {
            group = g;
            node = n;
            canSelect = sel;
            if (x !== undefined) popup(page, x, y); else popup();
        }
        MenuItem { text: "设为当前节点"; iconName: "check"; enabled: menu.canSelect; onTriggered: backend.selectNode(menu.group, menu.node) }
        MenuItem { text: "测试延迟 (URL)"; iconName: "zap"; onTriggered: backend.testNode(menu.node) }
        MenuItem { text: "真延迟"; iconName: "timer"; onTriggered: backend.testNodeReal(menu.node) }
        MenuItem { text: "网速测试"; iconName: "gauge"; onTriggered: speedDialog.openFor(menu.node) }
        MenuItem { text: "IP 验货单"; iconName: "shield-check"; onTriggered: auditDialog.openForNode(menu.node) }
        MenuSeparator {}
        MenuItem { text: "复制节点名"; iconName: "copy"; onTriggered: backend.copyText(menu.node, "节点名") }
    }

    Menu {
        id: groupActions
        property string group
        property bool hidden_
        function openFor(g, h, anchor) {
            group = g;
            hidden_ = h;
            if (anchor) {
                const p = anchor.mapToItem(page, 0, anchor.height + 4);
                popup(page, p.x - 180, p.y);
            } else {
                popup(page, page.width - 260, 200);
            }
        }
        MenuItem {
            text: groupActions.hidden_ ? "取消隐藏" : "隐藏分组"
            iconName: groupActions.hidden_ ? "eye" : "eye-off"
            onTriggered: backend.setGroupHidden(groupActions.group, !groupActions.hidden_)
        }
        MenuItem { text: "复制组名"; iconName: "copy"; onTriggered: backend.copyText(groupActions.group, "组名") }
        MenuItem { text: "整组 IP 验货"; iconName: "shield-check"; onTriggered: auditDialog.openForGroup(groupActions.group) }
        MenuSeparator {}
        MenuItem {
            text: "从配置中删除…"
            iconName: "trash-2"
            onTriggered: { confirmDelete.group = groupActions.group; confirmDelete.open(); }
        }
    }
    ConfirmDialog {
        id: confirmDelete
        property string group
        title: "从配置中删除「" + group + "」?"
        text: "写进当前配置的 groups 增强层 (delete), 订阅刷新后仍然生效; 可在 配置 → 增强 里撤销"
              + "\n仍被规则或其他组引用时不会删除; 只是不想看到它, 用「隐藏分组」即可"
        confirmText: "删除"
        danger: true
        onAccepted: backend.deleteGroup(group)
    }
    Dialog {
        id: refused
        property string group
        property var refs: []
        property int total: 0
        title: "「" + group + "」仍被引用, 未删除"
        text: "先改掉这些规则或组里对它的引用 (配置 → 增强), 或者只隐藏它"
        iconName: "circle-alert"
        iconColor: Theme.warning
        dialogWidth: 480
        Repeater {
            model: refused.refs
            delegate: RowLayout {
                required property var modelData
                Layout.fillWidth: true
                spacing: Theme.space2
                Badge {
                    text: ({ rule: "规则", "sub-rule": "子规则", group: "代理组", proxy: "节点", listener: "监听器" })[modelData.kind] || modelData.kind
                    tone: modelData.kind === "group" ? "brand" : "neutral"
                }
                Text {
                    Layout.fillWidth: true
                    text: modelData.name
                    color: Theme.foreground
                    font.pixelSize: Theme.fontSmall
                    font.family: modelData.kind === "group" ? Theme.fontSans : Theme.fontMono
                    elide: Text.ElideMiddle
                }
            }
        }
        Text {
            visible: refused.total > refused.refs.length
            text: "… 共 " + refused.total + " 处"
            color: Theme.textFaint
            font.pixelSize: Theme.fontCaption
        }
        buttons: [
            Button { text: "隐藏它"; kind: "secondary"; onClicked: { backend.setGroupHidden(refused.group, true); refused.close(); } },
            Button { text: "知道了"; kind: "primary"; onClicked: refused.close() }
        ]
    }
    Connections {
        target: backend
        function onGroupDeleteRefused(group, references, total) {
            refused.group = group;
            refused.refs = references;
            refused.total = total;
            refused.open();
        }
    }

    SpeedTestDialog { id: speedDialog }
    IpAuditDialog { id: auditDialog }
}

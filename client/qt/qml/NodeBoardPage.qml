// 节点看板 (docs/CLIENT_API.md §3.13, #164): every node of the running profile with who uses it, every group with
// its health and the subscription's update state, and every user (desktop app, Agent, proxy service, LAN device)
// with the groups and nodes it went through, and 关系: who → which group → which node as a flow. Read only while the page is shown; hx-pxyd filters and pages the
// seven thousand rows. Batch: tag, untag, disable / enable (the proxies layer), add to a group (the groups layer).
import QtQuick
import QtQuick.Layouts
import HxUi
import HxPxy.Backend

Page {
    id: page
    scrollable: false
    title: "节点看板"
    subtitle: nb.total > 0 ? "共 " + nb.total + " 个节点 · " + (nb.facets.inUse || 0) + " 个在用 · 谁在用哪个节点, 各组健康与订阅更新"
                           : "谁在用哪个节点, 各组健康与订阅更新"

    // The root context's Backend under another name: inside NodeBoard `backend` resolves to its own property.
    readonly property QtObject daemon: backend
    NodeBoard {
        id: nb
        backend: page.daemon
        active: page.visible && page.daemon.connected
        onBatchDone: text => win.toast(text, "success")
    }
    readonly property var tabs: ["nodes", "groups", "consumers", "flow"]
    onVisibleChanged: if (!visible) speedHistory.close()  // the popover lives in the window overlay
    // 网速 (§3.14): 测一下 on a row and the stored results behind its speed cell
    NodeSpeed {
        id: ns
        backend: page.daemon
        onTested: (node, text, ok) => {
            win.toast(text, ok ? "success" : "error");
            if (ok) nb.refresh();
        }
    }
    function testSpeed(node, full) {
        if (ns.testing.length === 0) ns.test(node, !!full);
    }

    // screenshot mode: board, board-groups, board-consumers, board-flow, board-batch (three rows selected)
    property bool demoSelect: false
    // board-speed (sorted by 网速), board-speed-history (the first row's results open), board-speed-testing (测一下 running)
    property string demoSpeedStep: ""
    function demoSpeed() { nb.setFilter("sort", "speed"); }
    function demoSpeedHistory() { demoSpeed(); demoSpeedStep = "history"; }
    function demoSpeedTesting() { demoSpeed(); demoSpeedStep = "testing"; }
    function demo(name) {
        speedHistory.close();
        demoSpeedStep = "";
        nb.clearFilter();
        nb.tab = name === "board-groups" ? "groups" : name === "board-consumers" ? "consumers" : name === "board-flow" ? "flow" : "nodes";
        demoSelect = name === "board-batch";
    }
    Connections {
        target: nb
        function onChanged() {
            if (page.demoSpeedStep.length > 0 && nb.filter.sort === "speed" && nb.nodes.length > 0 && nb.nodes[0].hasSpeed) {
                const step = page.demoSpeedStep;
                page.demoSpeedStep = "";
                Qt.callLater(() => {
                    const first = nodeList.itemAtIndex(0);
                    if (step === "history" && first) speedHistory.openFor(first.speedAnchor, nb.nodes[0]);
                    if (step === "testing") page.testSpeed(nb.nodes[1].name);
                });
            }
            if (!page.demoSelect || nb.nodes.length < 3) return;
            page.demoSelect = false;
            for (let i = 0; i < 3; ++i) nb.toggle(nb.nodes[i].name);
        }
    }

    // The board is a tab of 代理 (代理组 | 节点看板), so its own views are a segmented control in the header, not a
    // second row of tabs under the first.
    actions: [
        SegmentedControl {
            size: "sm"
            visible: backend.connected
            model: [{ text: "节点 " + nb.matched, icon: "server" },
                    { text: "组 " + nb.groups.length, icon: "layers" },
                    { text: "使用者 " + nb.consumers.length, icon: "users" },
                    { text: "关系", icon: "network" }]
            currentIndex: page.tabs.indexOf(nb.tab)
            onActivated: i => {
                nb.tab = page.tabs[i];
                currentIndex = Qt.binding(() => page.tabs.indexOf(nb.tab)); // follow 看节点 and the like again
            }
        },
        Button { size: "sm"; kind: "ghost"; iconName: "refresh-cw"; text: "刷新"; enabled: backend.connected; onClicked: nb.refresh() }
    ]

    EmptyState {
        Layout.fillWidth: true
        Layout.fillHeight: true
        visible: !backend.connected
        iconName: "unplug"
        title: "没有连上 hx-pxyd"
        text: "守护进程连上后这里列出每个节点和谁在用它"
    }
    Banner {
        Layout.fillWidth: true
        shown: backend.connected && nb.error.length > 0
        tone: "error"
        title: "读取看板失败"
        text: nb.error
        actionText: "重试"
        onAction: nb.refresh()
    }
    RowLayout {
        Layout.fillWidth: true
        visible: backend.connected && nb.loading
        Spinner { size: 16 }
        Text { text: "正在读取…"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    }

    // ── 节点 ──
    NodeBoardFilters { Layout.fillWidth: true; visible: backend.connected && nb.tab === "nodes"; board: nb }
    RowLayout {
        Layout.fillWidth: true
        visible: backend.connected && nb.tab === "nodes" && nb.selectedCount > 0
        spacing: Theme.space2
        Badge { text: "已选 " + nb.selectedCount + " 个"; tone: "brand"; solid: true }
        Button { size: "sm"; kind: "ghost"; visible: !nb.allMatched && nb.matched > nb.selectedCount; text: "选中全部 " + nb.matched + " 个匹配"; onClicked: nb.selectAllMatched() }
        Item { Layout.fillWidth: true }
        Button { size: "sm"; iconName: "tag"; text: "加标签"; enabled: !nb.busy; onClicked: ask.openFor("tag") }
        Button { size: "sm"; iconName: "minus"; text: "去标签"; enabled: !nb.busy; onClicked: ask.openFor("untag") }
        Button { size: "sm"; iconName: "folder-plus"; text: "加入组"; enabled: !nb.busy; onClicked: ask.openFor("group") }
        Button { size: "sm"; iconName: "play"; text: "启用"; enabled: !nb.busy; onClicked: nb.batch("enable") }
        Button { size: "sm"; kind: "danger"; iconName: "pause"; text: "停用"; loading: nb.busy; enabled: !nb.busy; onClicked: confirmDisable.open() }
        IconButton { iconName: "x"; tip: "取消选择"; onClicked: nb.clearSelection() }
    }
    EmptyState {
        Layout.fillWidth: true
        visible: backend.connected && nb.tab === "nodes" && !nb.loading && nb.nodes.length === 0 && nb.error.length === 0
        iconName: "server"
        title: nb.total === 0 ? "当前配置没有节点" : "没有符合筛选的节点"
        text: nb.total === 0 ? "在 订阅 页导入一个订阅后这里会列出它的节点" : "换个筛选条件试试"
        actionText: nb.total === 0 ? "" : "清除筛选"
        onAction: nb.clearFilter()
    }
    ListView {
        id: nodeList
        Layout.fillWidth: true
        Layout.fillHeight: true
        visible: backend.connected && nb.tab === "nodes" && nb.nodes.length > 0
        clip: true
        spacing: 2
        model: nb.nodes
        boundsBehavior: Flickable.StopAtBounds
        delegate: NodeBoardRow {
            required property var modelData
            width: ListView.view.width
            row: modelData
            testing: ns.testing === modelData.name
            testBusy: ns.testing.length > 0
            onToggled: nb.toggle(modelData.name)
            onConsumerClicked: key => nb.showConsumer(key)
            onSpeedClicked: anchor => speedHistory.openFor(anchor, modelData)
            onTestClicked: page.testSpeed(modelData.name)
        }
    }
    RowLayout {
        Layout.fillWidth: true
        visible: backend.connected && nb.tab === "nodes" && nb.matched > nb.pageSize
        Item { Layout.fillWidth: true }
        IconButton { iconName: "chevron-left"; tip: "上一页"; enabled: nb.offset > 0; onClicked: nb.prevPage() }
        Text {
            text: (nb.offset + 1) + "–" + Math.min(nb.offset + nb.pageSize, nb.matched) + " / " + nb.matched
            color: Theme.mutedForeground
            font.family: Theme.fontMono
            font.pixelSize: Theme.fontSmall
        }
        IconButton { iconName: "chevron-right"; tip: "下一页"; enabled: nb.offset + nb.pageSize < nb.matched; onClicked: nb.nextPage() }
    }

    // keeps the filters under the header while nothing above takes the height (loading, an empty filter)
    Item { Layout.fillHeight: true; visible: backend.connected && nb.tab === "nodes" && !nodeList.visible }

    // ── 组 ──
    NodeBoardGroups { Layout.fillWidth: true; Layout.fillHeight: true; visible: backend.connected && nb.tab === "groups"; board: nb }

    // ── 使用者 ──
    NodeBoardConsumers { Layout.fillWidth: true; Layout.fillHeight: true; visible: backend.connected && nb.tab === "consumers"; board: nb }

    // ── 关系 ──
    NodeBoardFlow { Layout.fillWidth: true; Layout.fillHeight: true; visible: backend.connected && nb.tab === "flow"; board: nb }

    SpeedHistoryPopover {
        id: speedHistory
        speed: ns
        testBusy: ns.testing.length > 0
        onTestClicked: (node, full) => page.testSpeed(node, full)
        onClosed: ns.clearHistory()
    }

    Dialog {
        id: ask
        property string action: "tag"
        function openFor(a) { action = a; field.text = ""; open(); field.forceActiveFocus(); }
        title: action === "group" ? "把 " + nb.selectedCount + " 个节点加入组" : action === "tag" ? "给 " + nb.selectedCount + " 个节点加标签" : "从 " + nb.selectedCount + " 个节点去掉标签"
        text: action === "group" ? "没有这个组就新建一个手动选择组; 写进当前订阅的 增强 → 代理组" : "标签只存在 hx-pxy 里, 用来筛选, 不改订阅"
        TextField { id: field; Layout.fillWidth: true; placeholderText: ask.action === "group" ? "组名, 如 常用家宽" : "标签, 如 常用"; onAccepted: go.clicked() }
        buttons: [
            Button { text: "取消"; onClicked: ask.close() },
            Button {
                id: go
                kind: "primary"
                text: ask.action === "group" ? "加入组" : ask.action === "tag" ? "加标签" : "去标签"
                enabled: field.text.trim().length > 0
                onClicked: { nb.batch(ask.action, field.text.trim()); ask.close(); }
            }
        ]
    }
    ConfirmDialog {
        id: confirmDisable
        title: "停用 " + nb.selectedCount + " 个节点?"
        text: "它们会从所有组里拿掉, 正在用它们的连接会断开; 可在 订阅 → 增强 → 节点 撤销, 或在这里筛选 已停用 再启用"
        confirmText: "停用"
        danger: true
        onAccepted: nb.batch("disable")
    }
}

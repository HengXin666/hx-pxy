// 代理: proxy groups as collapsible cards with node grids, like Clash Verge; filter, test a whole group,
// click to select, right click a node for more. A toolbar sets node order, hiding timed-out nodes, the latency
// test kind (URL / 真延迟) and opens the speed test.
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page

    function closeOverlays() { menu.close(); speedDialog.close(); }
    // screenshot: the speed test dialog with a finished run from the mock
    function demoSpeedTest() { speedDialog.openFor(""); backend.speedTest.start(backend.defaultSpeedTarget()); }
    // screenshot: the node menu over the first expanded group
    function demoMenu() {
        backend.groups.expandAll(true);
        Qt.callLater(() => menu.openFor("", "香港 01", true, page.width / 2 - 120, 260));
    }

    title: "代理"
    subtitle: backend.groups.count + " 个代理组"
              + (backend.status.mode === "global" ? " · 全局模式使用 GLOBAL 组" : "")
              + (backend.status.mode === "direct" ? " · 直连模式下选择不影响流量" : " · 点节点切换, 右键更多")
    actions: [
        SearchField {
            width: 200
            size: "sm"
            placeholderText: "筛选节点"
            onTextChanged: backend.groups.filter = text
        },
        Button { size: "sm"; kind: "secondary"; iconName: "chevrons-up-down"; text: "全部展开"; onClicked: backend.groups.expandAll(true) },
        Button { size: "sm"; kind: "ghost"; iconName: "chevrons-down-up"; text: "全部收起"; onClicked: backend.groups.expandAll(false) }
    ]

    // view and test controls; every choice persists in UiPrefs
    Flow {
        Layout.fillWidth: true
        spacing: Theme.space3
        Row {
            spacing: Theme.space2
            Text { anchors.verticalCenter: parent.verticalCenter; text: "排序"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
            SegmentedControl {
                size: "sm"
                model: [{ text: "配置", icon: "list" }, { text: "名称", icon: "arrow-down-a-z" }, { text: "延迟", icon: "arrow-down-wide-narrow" }]
                currentIndex: ["config", "name", "latency"].indexOf(backend.prefs.proxySort)
                onActivated: i => backend.prefs.proxySort = ["config", "name", "latency"][i]
            }
        }
        Row {
            spacing: Theme.space2
            Text { anchors.verticalCenter: parent.verticalCenter; text: "测速"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
            SegmentedControl {
                size: "sm"
                model: [{ text: "URL 测试", icon: "zap" }, { text: "真延迟", icon: "timer" }]
                currentIndex: backend.prefs.latencyMode === "real" ? 1 : 0
                onActivated: i => backend.prefs.latencyMode = i === 1 ? "real" : "url"
            }
        }
        Row {
            spacing: Theme.space2
            height: 28
            ToggleSwitch {
                anchors.verticalCenter: parent.verticalCenter
                checked: backend.prefs.hideUnreachable
                onToggled: backend.prefs.hideUnreachable = checked
            }
            Text { anchors.verticalCenter: parent.verticalCenter; text: "隐藏超时节点"; color: Theme.foreground; font.pixelSize: Theme.fontSmall }
        }
        Button {
            size: "sm"
            kind: "secondary"
            iconName: "gauge"
            text: "网速测试"
            enabled: backend.connected
            onClicked: speedDialog.openFor("")
        }
        Text {
            visible: backend.realTestGroup.length > 0
            height: 28
            verticalAlignment: Text.AlignVCenter
            text: "真延迟逐个测试中: " + backend.realTestGroup
            color: Theme.textFaint
            font.pixelSize: Theme.fontSmall
        }
    }

    Repeater {
        model: backend.groups
        delegate: GroupCard { nodeMenu: menu }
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
        MenuSeparator {}
        MenuItem { text: "复制节点名"; iconName: "copy"; onTriggered: backend.copyText(menu.node, "节点名") }
    }

    SpeedTestDialog { id: speedDialog }
}

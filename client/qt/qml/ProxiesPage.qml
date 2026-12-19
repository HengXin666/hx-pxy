// 代理: proxy groups as collapsible cards with node grids, like Clash Verge; filter, test a whole group,
// click to select, right click a node for more.
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page

    function closeOverlays() { menu.close(); }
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
            width: 220
            size: "sm"
            placeholderText: "筛选节点"
            onTextChanged: backend.groups.filter = text
        },
        Button { size: "sm"; kind: "secondary"; iconName: "chevrons-up-down"; text: "全部展开"; onClicked: backend.groups.expandAll(true) },
        Button { size: "sm"; kind: "ghost"; text: "全部收起"; onClicked: backend.groups.expandAll(false) }
    ]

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
        MenuItem { text: "测试延迟"; iconName: "zap"; onTriggered: backend.testNode(menu.node) }
        MenuSeparator {}
        MenuItem { text: "复制节点名"; iconName: "copy"; onTriggered: backend.copyText(menu.node, "节点名") }
    }
}

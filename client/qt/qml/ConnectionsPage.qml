// 连接: live table over the connections topic (diffed, sorted and filtered in C++; rows stream in without
// resets and the scroll position holds). Each host carries its product mark (matched once per host in C++).
// Click a row for the detail drawer (full chain, rule, process, totals, 关闭连接); Esc closes it, Delete
// closes the selected connection.
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page

    scrollable: false
    title: "连接"
    subtitle: "此刻每一条经过 hx-pxy 的连接: 访问哪个网站, 命中哪条规则, 走了哪个节点; 某个网站打不开时来这里查\n"
              + backend.connections.count + (backend.connections.filterText.length > 0 || backend.connections.classFilter.length > 0 ? " / " + backend.connectionModel.count : "") + " 条 · ↑ "
              + backend.formatBytes(backend.connectionModel.uploadTotal) + " · ↓ " + backend.formatBytes(backend.connectionModel.downloadTotal)

    // screenshot: the drawer open on the first connection routed through a proxy group
    property bool demoing: false
    function demoDetail() {
        demoing = true;
        for (let i = 0; i < backend.connections.count; ++i) {
            const id = backend.connections.idAt(i);
            const d = backend.connectionModel.get(id);
            if (d.cls === "proxy" && d.brand) { drawer.show(id); return; }
        }
        if (backend.connections.count > 0) drawer.show(backend.connections.idAt(0));
    }
    // screenshot: 诊断 running on one URL against the mock
    function demoDiagnose() { diagnoseDialog.openFor("https://www.google.com"); backend.diagnose.start("https://www.google.com"); }
    function closeOverlays() { demoing = false; drawer.hide(); rowMenu.close(); diagnoseDialog.close(); }
    actions: [
        // by final hop (CLIENT_API §3.4.1): 直连 = DIRECT, 代理 = a node, 拒绝 = REJECT
        SegmentedControl {
            size: "sm"
            model: [{ text: "全部" }, { text: "直连" }, { text: "代理" }, { text: "拒绝" }]
            currentIndex: ["", "direct", "proxy", "reject"].indexOf(backend.connections.classFilter)
            onActivated: i => backend.connections.classFilter = ["", "direct", "proxy", "reject"][i]
        },
        SearchField {
            id: search
            width: 260
            size: "sm"
            placeholderText: "筛选 主机 / 进程 / 规则 / 节点"
            onTextChanged: backend.connections.filterText = text
        },
        // 诊断 a slow page: which stage (DNS, hx-pxy, node, target) is slow; opens on the selected connection's host
        Button {
            size: "sm"
            kind: "secondary"
            iconName: "activity"
            text: "诊断"
            enabled: backend.connected
            onClicked: diagnoseDialog.openFor(drawer.open && drawer.d.host ? "https://" + drawer.d.host : "")
        },
        Button {
            size: "sm"
            kind: "secondary"
            iconName: "x"
            text: "关闭全部"
            enabled: backend.connectionModel.count > 0
            onClicked: confirm.open()
        }
    ]

    // another page (拓扑) can open this one with a filter set; the field shows it
    Connections {
        target: backend.connections
        function onFilterTextChanged() { if (search.text !== backend.connections.filterText) search.text = backend.connections.filterText; }
    }

    Item {
        Layout.fillWidth: true
        Layout.fillHeight: true
        clip: true  // the drawer slides in from beyond the right edge

        ConnectionsTable {
            id: table
            anchors.fill: parent
            model: backend.connections
            sortKey: backend.connections.sortKey
            descending: backend.connections.descending
            selectedId: drawer.connId
            // the same column flips, a new numeric column starts with the largest first
            onSortRequested: key => backend.connections.toggleSort(key)
            onRowClicked: id => id === drawer.connId ? drawer.hide() : drawer.show(id)
            onRowMenu: data => { rowMenu.data_ = data; rowMenu.popup(); }
            onCloseRequested: id => backend.closeConnection(id)

            EmptyState {
                anchors.centerIn: parent
                visible: table.count === 0
                iconName: backend.connected ? "arrow-up-down" : "unplug"
                title: !backend.connected ? "未连接" : backend.connections.filterText.length > 0 ? "没有匹配的连接" : "暂无连接"
                text: !backend.connected ? "连上 hx-pxyd 后实时显示连接"
                    : backend.connections.filterText.length > 0 ? "换个关键词, 或清空搜索"
                    : "打开概览里的「系统代理」或「TUN」后, 浏览器等程序的连接会出现在这里"
            }
        }

        ConnectionDrawer {
            id: drawer
            y: 0
            height: parent.height
            onGoneChanged: if (gone && page.demoing) page.demoDetail()  // the mock closed it: show a live one
        }
    }

    Shortcut {
        sequences: ["Escape"]
        enabled: page.visible && drawer.open
        onActivated: drawer.hide()
    }
    Shortcut {
        sequences: [StandardKey.Delete]
        enabled: page.visible && drawer.open && !drawer.gone
        onActivated: backend.closeConnection(drawer.connId)
    }

    Menu {
        id: rowMenu
        property var data_: ({})
        MenuItem { text: "详情"; iconName: "info"; onTriggered: drawer.show(rowMenu.data_.connId) }
        MenuItem { text: "关闭连接"; iconName: "x"; onTriggered: backend.closeConnection(rowMenu.data_.connId) }
        MenuItem { text: "复制主机"; iconName: "copy"; onTriggered: backend.copyText(rowMenu.data_.host, "主机") }
        MenuItem {
            enabled: !!rowMenu.data_.host
            text: "诊断这个主机"
            iconName: "activity"
            onTriggered: diagnoseDialog.openFor("https://" + rowMenu.data_.host)
        }
        MenuItem { text: "只看这个主机"; iconName: "filter"; onTriggered: search.text = rowMenu.data_.host }
        MenuItem {
            enabled: !!rowMenu.data_.process
            text: "只看这个进程"
            iconName: "funnel"
            onTriggered: search.text = rowMenu.data_.process
        }
    }
    DiagnoseDialog { id: diagnoseDialog }
    ConfirmDialog {
        id: confirm
        title: "关闭全部连接"
        text: "立即断开当前 " + backend.connectionModel.count + " 条连接, 程序会自动重连"
        confirmText: "全部关闭"
        danger: true
        onAccepted: backend.closeAllConnections()
    }
}

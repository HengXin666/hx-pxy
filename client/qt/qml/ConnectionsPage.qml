// 连接: live table over the connections topic (diffed, sorted and filtered in C++; HX-UI DataTable shows
// the proxy model as is, so rows stream in without resets and the scroll position holds)
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page
    readonly property var numeric: ["upSpeed", "downSpeed", "upload", "download", "start"]

    scrollable: false
    title: "连接"
    subtitle: backend.connections.count + (backend.connections.filterText.length > 0 || backend.connections.classFilter.length > 0 ? " / " + backend.connectionModel.count : "") + " 条 · 上传 "
              + backend.formatBytes(backend.connectionModel.uploadTotal) + " · 下载 " + backend.formatBytes(backend.connectionModel.downloadTotal)
              + (width >= 1100 ? " · 右键行可关闭或复制" : "")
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
        Button {
            size: "sm"
            kind: "secondary"
            iconName: "x"
            text: "关闭全部"
            enabled: backend.connectionModel.count > 0
            onClicked: confirm.open()
        }
    ]

    DataTable {
        id: table
        Layout.fillWidth: true
        Layout.fillHeight: true
        sourceModel: backend.connections
        sortLocally: false
        sortKey: backend.connections.sortKey
        sortAscending: !backend.connections.descending
        rowHeight: 34
        // below ~860 px (a 1000 px window) the ↑ rate and ↓ total columns step aside for host / rule / chain
        readonly property bool narrow: width < 860
        columns: [
            { key: "host", title: "主机", flex: 2 },
            { key: "cls", title: "出口", width: 64, align: "center", sortable: false,
              format: v => v === "direct" ? "直连" : v === "reject" ? "拒绝" : "代理",
              badge: v => v === "direct" ? "success" : v === "reject" ? "danger" : "brand" },
            { key: "process", title: "进程", width: 104, format: v => v || "—" },
            { key: "rule", title: "规则", flex: 1.1, mono: true, format: (v, r) => r.rulePayload || r.ruleType },
            // the node first (cells elide at the end), then the group it was picked in
            { key: "chain", title: "链路", flex: 1.5, format: v => { const p = v.split(" › "); return p.length > 1 ? p[p.length - 1] + "  ·  " + p[0] : v; },
              color: (v, r) => r.cls === "direct" ? Theme.success : r.cls === "reject" ? Theme.destructive : Theme.brand },
            { key: "downSpeed", title: "↓ 速率", width: 88, align: "right", format: v => v > 0 ? backend.formatBytes(v) + "/s" : "—",
              color: v => v > 0 ? Theme.chart2 : Theme.textFaint },
            { key: "upSpeed", title: "↑ 速率", width: 84, align: "right", format: v => v > 0 ? backend.formatBytes(v) + "/s" : "—" },
            { key: "download", title: "↓ 总量", width: 80, align: "right", format: v => backend.formatBytes(v) },
            { key: "start", title: "开始", width: 84, align: "right", mono: true, format: (v, r) => r.startText },
            { key: "close", icon: "x", tip: "关闭连接", danger: true, width: 38 }
        ].filter(c => !narrow || (c.key !== "upSpeed" && c.key !== "download"))
        onSortRequested: (key, asc) => {
            // a new numeric column starts with the largest first
            const fresh = key !== backend.connections.sortKey;
            backend.connections.sortKey = key;
            backend.connections.descending = fresh ? page.numeric.indexOf(key) >= 0 : !asc;
            sortKey = Qt.binding(() => backend.connections.sortKey);
            sortAscending = Qt.binding(() => !backend.connections.descending);
        }
        onCellAction: (row, key, data) => backend.closeConnection(data.connId)
        onRowMenuRequested: (row, data) => { rowMenu.data_ = data; rowMenu.popup(); }

        EmptyState {
            anchors.centerIn: parent
            visible: table.count === 0
            iconName: backend.connected ? "arrow-up-down" : "unplug"
            title: !backend.connected ? "未连接" : backend.connections.filterText.length > 0 ? "没有匹配的连接" : "暂无连接"
            text: backend.connected ? "" : "连上 hx-pxyd 后实时显示连接"
        }
    }

    Menu {
        id: rowMenu
        property var data_: ({})
        MenuItem { text: "关闭连接"; iconName: "x"; onTriggered: backend.closeConnection(rowMenu.data_.connId) }
        MenuItem { text: "复制主机"; iconName: "copy"; onTriggered: backend.copyText(rowMenu.data_.host, "主机") }
        MenuItem { text: "只看这个主机"; iconName: "filter"; onTriggered: search.text = rowMenu.data_.host }
        MenuItem {
            enabled: !!rowMenu.data_.process
            text: "只看这个进程"
            iconName: "funnel"
            onTriggered: search.text = rowMenu.data_.process
        }
    }
    ConfirmDialog {
        id: confirm
        title: "关闭全部连接"
        text: "立即断开当前 " + backend.connectionModel.count + " 条连接, 程序会自动重连。"
        confirmText: "全部关闭"
        danger: true
        onAccepted: backend.closeAllConnections()
    }
}

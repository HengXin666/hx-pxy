// NavTable: the sidebar as one table (Main.qml draws it; docs/CLIENT.md §15 lists what each page is for).
// Rows are in sidebar order. p is the page index, stable for navigate(int), Ctrl+N, --page, the tray and the
// screenshot runner; a new page takes the next free index, existing ones never move. g is the group: common
// (常用, always open) or advanced (高级, folds). local: this machine's own proxy, hidden while managing a remote.
// feature: a server page, shown only when the target serves it (system/info features). remoteOnly: exists
// only while managing a remote. A new page = one row here + one PageHost in Main.qml (+ a countOf case for a badge).
import QtQml

QtObject {
    readonly property var entries: [
        { p: 0, t: "概览", i: "layout-dashboard", g: "common", local: true },
        { p: 1, t: "代理", i: "globe", g: "common", local: true },
        { p: 2, t: "订阅", i: "file-text", g: "common", local: true },
        { p: 3, t: "连接", i: "arrow-up-down", g: "common", local: true },
        { p: 4, t: "规则", i: "list", g: "common", local: true },
        { p: 8, t: "网站测试", i: "gauge", g: "advanced", local: true },
        { p: 7, t: "流量拓扑", i: "network", g: "advanced", local: true },
        { p: 5, t: "日志", i: "list-tree", g: "advanced", local: true },
        { p: 9, t: "节点", i: "server", g: "advanced", feature: "nodes" },
        { p: 10, t: "出口", i: "route", g: "advanced", feature: "proxy-groups" },
        { p: 11, t: "中转", i: "send", g: "advanced", feature: "listeners" },
        { p: 14, t: "端口映射", i: "link", g: "advanced", local: true },
        { p: 15, t: "泄露检测", i: "shield-check", g: "advanced", local: true },
        { p: 16, t: "节点看板", i: "table", g: "advanced", local: true },
        { p: 12, t: "远程服务器", i: "hard-drive", g: "advanced" },
        { p: 13, t: "远程终端", i: "terminal", g: "advanced", feature: "terminal", remoteOnly: true }
    ]
    // pinned in the sidebar's footer, outside the groups
    readonly property var settings: ({ p: 6, t: "设置", i: "settings" })

    function of(p) { return p === settings.p ? settings : entries.find(e => e.p === p); }
    function group(g) { return entries.filter(e => e.g === g); }
}

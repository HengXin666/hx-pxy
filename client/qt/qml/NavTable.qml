// NavTable: the sidebar as one table (Main.qml draws it; docs/CLIENT.md §15 lists what each page is for).
// A sidebar row is a section (s); a section with several pages shows them as tabs above the page, in `entries`
// order. p is the page index, stable for navigate(int), Ctrl+N, --page, the tray and the screenshot runner; a new
// page takes the next free index, existing ones never move. t is the page's tab name. local: this machine's own
// proxy, hidden while managing a remote. feature: a server page, shown only when the target serves it (system/info
// features). remoteOnly: exists only while managing a remote. A section shows while any of its pages shows.
// g is the section's group: common (always open) or advanced (高级, folds).
// A new page = one row in entries (in an existing or a new section) + one PageHost in Main.qml (+ a countOf case).
import QtQml

QtObject {
    readonly property var sections: [
        { s: "overview", t: "概览", i: "layout-dashboard", g: "common" },
        { s: "proxies", t: "代理", i: "globe", g: "common" },
        { s: "profiles", t: "订阅", i: "layers", g: "common" },
        { s: "traffic", t: "连接", i: "activity", g: "common" },
        { s: "rules", t: "规则", i: "git-branch", g: "common" },
        { s: "checks", t: "检测", i: "radar", g: "common" },
        { s: "forwards", t: "端口映射", i: "link", g: "advanced" },
        { s: "server", t: "自建服务", i: "server", g: "advanced" },
        { s: "remote", t: "远程", i: "hard-drive", g: "advanced" }
    ]
    readonly property var entries: [
        { p: 0, s: "overview", t: "概览", local: true },
        { p: 1, s: "proxies", t: "代理组", i: "globe", local: true },
        { p: 16, s: "proxies", t: "节点看板", i: "table", local: true },
        { p: 18, s: "proxies", t: "智能选配", i: "sparkles", local: true },
        { p: 2, s: "profiles", t: "订阅", local: true },
        { p: 3, s: "traffic", t: "连接", i: "arrow-up-down", local: true },
        { p: 7, s: "traffic", t: "流量拓扑", i: "network", local: true },
        { p: 5, s: "traffic", t: "日志", i: "list-tree", local: true },
        { p: 4, s: "rules", t: "规则", i: "list", local: true },
        { p: 17, s: "rules", t: "规则拓扑", i: "route", local: true },
        { p: 8, s: "checks", t: "网站测试", i: "gauge", local: true },
        { p: 15, s: "checks", t: "泄露检测", i: "shield-check", local: true },
        { p: 14, s: "forwards", t: "端口映射", local: true },
        { p: 9, s: "server", t: "节点池", i: "server", feature: "nodes" },
        { p: 10, s: "server", t: "出口组", i: "route", feature: "proxy-groups" },
        { p: 11, s: "server", t: "中转", i: "send", feature: "listeners" },
        { p: 12, s: "remote", t: "服务器", i: "hard-drive" },
        { p: 13, s: "remote", t: "终端", i: "terminal", feature: "terminal", remoteOnly: true }
    ]
    // pinned in the sidebar's footer, outside the groups
    readonly property var settings: ({ p: 6, s: "settings", t: "设置", i: "settings" })

    function of(p) { return p === settings.p ? settings : entries.find(e => e.p === p); }
    function section(s) { return s === settings.s ? settings : sections.find(x => x.s === s); }
    function sectionOf(p) { const e = of(p); return e ? section(e.s) : undefined; }
    function pagesOf(s) { return entries.filter(e => e.s === s); }
    function group(g) { return sections.filter(x => x.g === g); }
}

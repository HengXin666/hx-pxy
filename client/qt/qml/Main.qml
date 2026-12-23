// Main window: HX-UI-Qt AppWindow (frameless, title bar, sidebar). Closing hides to the tray.
// All state is read from `backend` (C++); QML only presents and forwards clicks. Every generic component
// (Card, DataTable, Sidebar, ...) comes from HX-UI-Qt; this module keeps only the pages.
import QtQuick
import QtQuick.Layouts
import HxUi

AppWindow {
    id: win
    width: 1220
    height: 800
    minimumWidth: 980
    minimumHeight: 640
    visible: false
    title: "HX-Pxy"

    property int page: 0
    property bool trayAvailable: false
    readonly property var st: backend.status
    readonly property bool live: backend.connected && st.valid
    readonly property string modeText: st.mode === "global" ? "全局" : st.mode === "direct" ? "直连" : "规则"
    readonly property var pages: [
        { t: "概览", i: "layout-dashboard" },
        { t: "代理", i: "globe" },
        { t: "配置", i: "file-text" },
        { t: "连接", i: "arrow-up-down" },
        { t: "规则", i: "list" },
        { t: "日志", i: "terminal" },
        { t: "设置", i: "settings" },
        { t: "拓扑", i: "network" },
        { t: "测试", i: "gauge" },
        { t: "节点", i: "server" },
        { t: "出口", i: "route" },
        { t: "中转", i: "send" },
        { t: "服务器", i: "hard-drive" },
        { t: "终端", i: "terminal" },
        { t: "端口映射", i: "link" }
    ]
    // sidebar order (page indices stay stable for navigate(int), Ctrl+N and the tray)
    readonly property var proxyNav: [1, 8, 2]
    readonly property var trafficNav: [3, 7, 4, 5]
    readonly property var poolNav: [9, 11, 10]  // 节点与中转 (docs/CLIENT_UNIFY.md §7)
    // Managing a remote hx-pxyd (服务器 page): the 本机订阅 groups (代理, 流量) belong to this machine and hide; the
    // server pages follow the target and show only when it serves their feature.
    readonly property bool remote: serverRemotes.remote
    readonly property var poolFeature: ({ 9: "nodes", 10: "proxy-groups", 11: "listeners", 13: "terminal" })
    function serves(p) {
        const f = serverRemotes.features;
        return f.length === 0 || f.indexOf(poolFeature[p]) >= 0;
    }
    // 终端 (13) is the managed remote's shell: it exists only while the target is a remote; 端口映射 (14) is this
    // machine's (the client API is never routed to a remote), so it hides like 代理 and 流量
    onRemoteChanged: if (remote && page !== 6 && (page < 9 || page === 14)) page = 12; else if (!remote && page === 13) page = 12
    property Item navTarget: null // the selected sidebar row (null: 设置 in the footer)

    closeHides: trayAvailable
    titleText: remote ? "远程 「" + serverRemotes.targetName + "」" : live ? "配置 「" + backend.profiles.activeName + "」" : ""

    Binding { target: Theme; property: "mode"; value: backend.settings.theme }
    // The connections topic is heavy; subscribe only while a page that shows it is on screen.
    Binding {
        target: backend
        property: "wantConnections"
        value: win.visible && win.visibility !== Window.Minimized && (win.page === 0 || win.page === 3 || win.page === 7)
    }

    // 悬浮网速窗 (设置 → 桌面): HX-UI-Qt SpeedBar, a small always-on-top window; double click shows this window.
    SpeedBar {
        visible: backend.prefs.speedBar && !screenshotMode
        up: backend.traffic.up
        down: backend.traffic.down
        upValues: backend.traffic.upSeries
        downValues: backend.traffic.downSeries
        showGraph: backend.prefs.speedBarGraph
        offline: !backend.connected
        // the Plasma widget's colours (upload amber, download teal), darker on the light pill
        upColor: Theme.dark ? "#f5a524" : "#b45309"
        downColor: Theme.dark ? "#2dd4bf" : "#0f766e"
        tintedText: true
        clickThrough: backend.prefs.speedBarClickThrough
        barOpacity: backend.prefs.speedBarOpacity
        settingsCategory: "speedBar"
        onActivated: { win.show(); win.raise(); win.requestActivate(); }
    }

    Connections {
        target: backend
        function onToast(text, error) { win.toast(text, error ? "error" : "success"); }
    }
    Connections {
        target: serverResidential
        function onResult(text, error) { win.toast(text, error ? "error" : "success"); }
    }
    Connections {
        target: serverRemotes
        function onResult(text, error) { win.toast(text, error ? "error" : "success"); }
    }
    Connections {
        target: serverRelay
        function onResult(text, error) { win.toast(text, error ? "error" : "success"); }
        function onCopy(text, what) { backend.copyText(text, what); }
    }
    Connections {
        target: serverEntry
        function onResult(text, error) { win.toast(text, error ? "error" : "success"); }
        function onCopy(text, what) { backend.copyText(text, what); }
    }
    Connections {
        target: clientForwards
        function onResult(text, error) { win.toast(text, error ? "error" : "success"); }
    }
    Connections {
        target: serverServices
        function onResult(text, error) { win.toast(text, error ? "error" : "success"); }
    }

    // Screenshot mode drives the UI through this (ScreenshotRunner). Pages load lazily; screenshot mode loads them
    // synchronously, so the page's item exists right after `page` is set.
    function prepareShot(name) {
        profilesHost.item?.closeOverlays();
        proxiesHost.item?.closeOverlays();
        testsHost.item?.closeOverlays();
        nodesHost.item?.closeOverlays();
        exitHost.item?.closeOverlays();
        relayHost.item?.closeOverlays();
        serversHost.item?.closeOverlays();
        forwardsHost.item?.closeOverlays();
        win.clearToasts();
        if (win.remote && name !== "servers-remote" && !name.startsWith("terminal")) serverRemotes.switchLocal();
        const map = { overview: 0, proxies: 1, "proxies-menu": 1, "proxies-speedtest": 1, "proxies-streaming": 1, "proxies-groupmenu": 1, "proxies-refused": 1, "proxies-hidden": 1, profiles: 2, "profiles-editor": 2,
                      "profiles-import": 2, connections: 3, rules: 4, "rules-expanded": 4, logs: 5, settings: 6, "settings-mid": 6, "settings-about": 6, "settings-agent": 6,
                      topology: 7, tests: 8, "tests-dialog": 8, "tests-menu": 8, nodes: 9, "nodes-residential": 9, "nodes-provider": 9, "nodes-channel": 9,
                      exit: 10, "exit-dialog": 10, relay: 11, "relay-lan": 11, "relay-secret": 11, "relay-entry": 11, "relay-service": 11,
                      "relay-service-edit": 11, "relay-tenant": 11,
                      servers: 12, "servers-add": 12, "servers-remote": 12, terminal: 13, "terminal-code": 13,
                      forwards: 14, "forwards-edit": 14 };
        page = map[name] !== undefined ? map[name] : 0;
        const profilesPage = profilesHost.item, proxiesPage = proxiesHost.item, settingsPage = settingsHost.item;
        if (name.startsWith("tests")) testsHost.item.demo(name);
        if (name.startsWith("nodes")) nodesHost.item.demo(name);
        if (name.startsWith("exit")) exitHost.item.demo(name);
        if (name.startsWith("relay")) relayHost.item.demo(name);
        if (name.startsWith("servers")) serversHost.item.demo(name);
        if (name.startsWith("terminal")) terminalHost.item.demo(name);
        if (name.startsWith("forwards")) forwardsHost.item.demo(name);
        if (name === "profiles-editor") profilesPage.demoEditor();
        if (name === "profiles-import") profilesPage.demoImport();
        if (name === "proxies-menu") proxiesPage.demoMenu();
        if (name === "proxies-speedtest") proxiesPage.demoSpeedTest();
        if (name === "proxies-streaming") proxiesPage.demoStreaming();
        if (name === "proxies-groupmenu") proxiesPage.demoGroupMenu();
        if (name === "proxies-refused") proxiesPage.demoRefused();
        backend.groups.showHidden = name === "proxies-hidden";
        if (name === "proxies") backend.groups.expandAll(true);
        if (name === "proxies-hidden") backend.groups.expandAll(false); // every header, the hidden one dimmed with its tag
        rulesHost.item?.demo(name === "rules-expanded");
        if (settingsPage) {
            settingsPage.contentY = name === "settings-about" ? Math.max(0, settingsPage.contentHeight - settingsPage.height) : 0;
            if (name === "settings-mid") settingsPage.contentY = Math.max(0, (settingsPage.contentHeight - settingsPage.height) / 2);
            if (name === "settings-agent") settingsPage.demoAgent();
        }
    }

    Shortcut { sequences: ["Ctrl+1"]; onActivated: win.page = 0 }
    Shortcut { sequences: ["Ctrl+2"]; onActivated: win.page = 1 }
    Shortcut { sequences: ["Ctrl+3"]; onActivated: win.page = 2 }
    Shortcut { sequences: ["Ctrl+4"]; onActivated: win.page = 3 }
    Shortcut { sequences: ["Ctrl+W"]; onActivated: win.close() }

    // mode and live speed, compact, at the left of the title bar
    titleLeading: [
        Badge {
            anchors.verticalCenter: parent.verticalCenter
            visible: win.live
            text: win.modeText
            tone: "brand"
            dot: true
        },
        Row {
            anchors.verticalCenter: parent.verticalCenter
            visible: win.live
            spacing: 4
            leftPadding: 4
            rightPadding: 10
            Icon { anchors.verticalCenter: parent.verticalCenter; name: "arrow-up"; size: 12; color: Theme.chart1 }
            Text {
                anchors.verticalCenter: parent.verticalCenter
                width: 66
                text: backend.traffic.upText
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
                font.family: Theme.fontMono
            }
            Icon { anchors.verticalCenter: parent.verticalCenter; name: "arrow-down"; size: 12; color: Theme.chart2 }
            Text {
                anchors.verticalCenter: parent.verticalCenter
                width: 66
                text: backend.traffic.downText
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
                font.family: Theme.fontMono
            }
        }
    ]
    titleActions: [
        IconButton {
            iconName: Theme.dark ? "sun" : "moon"
            tip: Theme.dark ? "浅色" : "深色"
            onClicked: backend.settings.theme = Theme.dark ? "light" : "dark"
        }
    ]

    // a sidebar row bound to one page; the row on screen for the current page becomes navTarget
    // (inline components do not see this file's ids, so the window state comes in through properties)
    component NavItem: SidebarItem {
        id: nav
        required property int p
        property int page: 0
        property var pages: []
        property bool sliding: false
        readonly property bool current: page === p
        signal pick(int p)
        signal becameCurrent(Item item)
        text: pages[p].t
        iconName: pages[p].i
        // while the indicator slides the row stays plain; it takes the selected look when the pill lands
        selected: current && !sliding
        onClicked: pick(p)
        onCurrentChanged: if (current) becameCurrent(nav)
        Component.onCompleted: if (current) becameCurrent(nav)
    }

    sidebar: Sidebar {
        appName: "HX-Pxy"
        appIcon: "qrc:/icons/hx-pxy-256.png"
        onHeaderClicked: win.page = 0
        SidebarSection { text: "代理"; visible: !win.remote }
        NavItem {
            id: firstNav
            visible: !win.remote
            p: 0
            page: win.page; pages: win.pages; sliding: navPill.sliding
            onPick: p => win.page = p
            onBecameCurrent: item => win.navTarget = item
            // the sliding selection pill; a child of the first row (z under it), so every later row draws over it
            Rectangle {
                id: navPill
                readonly property bool sliding: slide.running
                z: -1
                x: 0
                width: firstNav.width
                height: win.navTarget ? win.navTarget.height : firstNav.height
                // follows the selected row; with 设置 selected (null) it stays where it was
                Binding on y {
                    when: win.navTarget !== null
                    value: win.navTarget ? win.navTarget.y - firstNav.y : 0
                    restoreMode: Binding.RestoreNone
                }
                radius: Theme.radiusSm
                color: Theme.brandSoft
                opacity: win.navTarget && sliding ? 1 : 0
                Behavior on opacity { NumberAnimation { duration: Theme.durFast } }
                Behavior on y { NumberAnimation { id: slide; duration: Theme.durBase; easing.type: Easing.BezierSpline; easing.bezierCurve: Theme.easeOut } }
                Rectangle {
                    width: 3
                    height: parent.height * 0.5
                    radius: 2
                    anchors.verticalCenter: parent.verticalCenter
                    color: Theme.brand
                }
            }
        }
        Repeater {
            model: win.proxyNav
            delegate: NavItem {
                required property int modelData
                visible: !win.remote
                p: modelData
                page: win.page; pages: win.pages; sliding: navPill.sliding
                onPick: p => win.page = p
                onBecameCurrent: item => win.navTarget = item
                count: p === 1 && backend.groups.count > 0 ? backend.groups.count : -1
            }
        }
        SidebarSection { text: "流量"; visible: !win.remote }
        Repeater {
            model: win.trafficNav
            delegate: NavItem {
                required property int modelData
                visible: !win.remote
                p: modelData
                page: win.page; pages: win.pages; sliding: navPill.sliding
                onPick: p => win.page = p
                onBecameCurrent: item => win.navTarget = item
                count: p === 3 && backend.wantConnections && backend.connectionModel.count > 0 ? backend.connectionModel.count
                     : p === 4 && backend.ruleGroups.total > 0 ? backend.ruleGroups.total : -1
            }
        }
        SidebarSection { text: "节点与中转" }
        Repeater {
            model: win.poolNav
            delegate: NavItem {
                required property int modelData
                visible: win.serves(p)
                p: modelData
                page: win.page; pages: win.pages; sliding: navPill.sliding
                onPick: p => win.page = p
                onBecameCurrent: item => win.navTarget = item
                count: p === 9 && serverNodes.nodes.count > 0 ? serverNodes.nodes.count
                     : p === 10 && serverGroups.groups.count > 0 ? serverGroups.groups.count
                     : p === 11 && serverRelay.services.count > 0 ? serverRelay.services.count : -1
            }
        }
        SidebarSection { text: "服务器" }
        NavItem {
            p: 12
            page: win.page; pages: win.pages; sliding: navPill.sliding
            onPick: p => win.page = p
            onBecameCurrent: item => win.navTarget = item
            count: serverRemotes.remotes.count > 0 ? serverRemotes.remotes.count : -1
        }
        // 端口映射: this machine's ssh -L forwards to other machines (local only, hidden while managing a remote)
        NavItem {
            visible: !win.remote
            p: 14
            page: win.page; pages: win.pages; sliding: navPill.sliding
            onPick: p => win.page = p
            onBecameCurrent: item => win.navTarget = item
            count: clientForwards.forwards.count > 0 ? clientForwards.forwards.count : -1
            badge: clientForwards.failedCount > 0 ? "!" : ""
            badgeTone: "danger"
        }
        NavItem {
            visible: win.remote && win.serves(13)
            p: 13
            page: win.page; pages: win.pages; sliding: navPill.sliding
            onPick: p => win.page = p
            onBecameCurrent: item => win.navTarget = item
        }
        footer: [
            SidebarItem {
                text: backend.connected ? "已连接" : "未连接"
                iconName: backend.connected ? "plug" : "unplug"
                badge: backend.connected ? "" : "!"
                badgeTone: "danger"
                onClicked: win.page = 6
            },
            SidebarItem {
                readonly property bool current: win.page === 6
                text: win.pages[6].t
                iconName: win.pages[6].i
                selected: current
                onClicked: win.page = 6
                onCurrentChanged: if (current) win.navTarget = null
            }
        ]
    }

    // One page slot: loads on first visit (asynchronously outside screenshot mode) and stays loaded; switching
    // fades the new page in with a short rise and fades the old one out. A page off screen is invisible, so
    // anything a page polls on `visible` stops. Theme.dur* are 0 with reduced motion.
    component PageHost: Loader {
        id: host
        property bool current: false
        property bool wanted: false
        anchors.fill: parent
        active: current || wanted
        asynchronous: !screenshotMode
        onCurrentChanged: if (current) wanted = true
        opacity: current && status === Loader.Ready ? 1 : 0
        visible: opacity > 0
        Behavior on opacity {
            NumberAnimation { duration: host.current ? Theme.durBase : Theme.durFast; easing.type: Easing.OutCubic }
        }
        transform: Translate {
            y: host.current ? 0 : 10
            Behavior on y { NumberAnimation { duration: Theme.durBase; easing.type: Easing.BezierSpline; easing.bezierCurve: Theme.easeOut } }
        }
    }

    ColumnLayout {
        anchors.fill: parent
        spacing: 0

        Banner {
            Layout.fillWidth: true
            Layout.leftMargin: Theme.space6
            Layout.rightMargin: Theme.space6
            Layout.topMargin: Theme.space3
            shown: !backend.connected
            tone: "error"
            title: "未连接 hx-pxyd · " + daemon.ownershipText
            text: backend.settings.effectiveBaseUrl + (backend.connectionError.length > 0 ? " · " + backend.connectionError : " · 正在重试…")
            actionText: daemon.ensuring ? "正在启动…" : daemon.managed ? "启动并重试" : "立即重试"
            // ours: start the unit again when it is down, then reconnect (DaemonLauncher::ensureRunning)
            onAction: if (!daemon.ensuring) daemon.ensureRunning()
        }
        Banner {
            Layout.fillWidth: true
            Layout.leftMargin: Theme.space6
            Layout.rightMargin: Theme.space6
            Layout.topMargin: Theme.space3
            shown: win.remote
            tone: "info"
            title: "正在管理远程服务器「" + serverRemotes.targetName + "」"
            text: (serverRemotes.targetVersion.length > 0 ? "hx-pxyd " + serverRemotes.targetVersion + " · " : "")
                  + "节点, 出口与中转页的读写都作用于这台服务器"
            actionText: "返回本机"
            onAction: serverRemotes.switchLocal()
        }

        Item {
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            PageHost { current: win.page === 0; sourceComponent: Component { OverviewPage { onNavigate: p => win.page = p } } }
            PageHost { id: proxiesHost; current: win.page === 1; sourceComponent: Component { ProxiesPage {} } }
            PageHost { id: profilesHost; current: win.page === 2; sourceComponent: Component { ProfilesPage {} } }
            PageHost { current: win.page === 3; sourceComponent: Component { ConnectionsPage {} } }
            PageHost { id: rulesHost; current: win.page === 4; sourceComponent: Component { RulesPage {} } }
            PageHost { current: win.page === 5; sourceComponent: Component { LogsPage {} } }
            PageHost { id: settingsHost; current: win.page === 6; sourceComponent: Component { SettingsPage {} } }
            PageHost { current: win.page === 7; sourceComponent: Component { TopologyPage { onNavigate: p => win.page = p } } }
            PageHost { id: testsHost; current: win.page === 8; sourceComponent: Component { TestsPage {} } }
            PageHost { id: nodesHost; current: win.page === 9; sourceComponent: Component { NodesPage {} } }
            PageHost { id: exitHost; current: win.page === 10; sourceComponent: Component { ExitPage {} } }
            PageHost { id: relayHost; current: win.page === 11; sourceComponent: Component { RelayPage {} } }
            PageHost { id: serversHost; current: win.page === 12; sourceComponent: Component { ServersPage { onNavigate: p => win.page = p } } }
            PageHost { id: terminalHost; current: win.page === 13; sourceComponent: Component { TerminalPage {} } }
            PageHost { id: forwardsHost; current: win.page === 14; sourceComponent: Component { ForwardsPage {} } }
        }
    }
}

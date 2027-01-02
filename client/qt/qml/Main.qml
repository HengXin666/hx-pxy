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
    // the sidebar's sections, their pages (tabs) and groups (NavTable.qml); a new page is one row there
    NavTable { id: navTable }
    function sectionOf(p) { return navTable.sectionOf(p); }
    // Managing a remote hx-pxyd (远程服务器 page): this machine's pages hide; the server pages follow the target
    // and show only when it serves their feature.
    readonly property bool remote: serverRemotes.remote
    function shown(e) {
        if (e.local && remote) return false;
        if (e.remoteOnly && !remote) return false;
        if (!e.feature) return true;
        const f = serverRemotes.features;
        return f.length === 0 || f.indexOf(e.feature) >= 0;
    }
    function tabsOf(s) { return navTable.pagesOf(s).filter(e => shown(e)); }
    // each section remembers the tab it was left on; a sidebar click goes back to it
    property var lastTab: ({})
    function openSection(s) {
        const tabs = tabsOf(s);
        if (tabs.length === 0) return;
        page = tabs.some(e => e.p === lastTab[s]) ? lastTab[s] : tabs[0].p;
    }
    // 高级 folds; it opens by itself when the page on screen is in it, and while managing a remote (nothing
    // of 常用 is left then). The choice is kept in the UI prefs.
    readonly property bool advancedOpen: backend.prefs.navAdvancedOpen || remote || sectionOf(page)?.g === "advanced"
    onPageChanged: {
        const s = sectionOf(page);
        if (s) lastTab[s.s] = page;
        if (!screenshotMode && s?.g === "advanced") backend.prefs.navAdvancedOpen = true;
    }
    // a red ! on a row whose page has something broken (端口映射: a forward failed)
    function badgeOf(p) { return p === 14 && clientForwards.failedCount > 0 ? "!" : ""; }
    function countOf(p) {
        switch (p) {
        case 1: return backend.groups.count > 0 ? backend.groups.count : -1;
        case 3: return backend.wantConnections && backend.connectionModel.count > 0 ? backend.connectionModel.count : -1;
        case 4: return backend.ruleGroups.total > 0 ? backend.ruleGroups.total : -1;
        case 9: return serverNodes.sources.length > 0 ? serverNodes.sources.length : -1;  // sources: the pool is folded by source
        case 10: return serverGroups.groups.count > 0 ? serverGroups.groups.count : -1;
        case 11: return serverRelay.services.count > 0 ? serverRelay.services.count : -1;
        case 12: return serverRemotes.remotes.count > 0 ? serverRemotes.remotes.count : -1;
        case 14: return clientForwards.forwards.count > 0 ? clientForwards.forwards.count : -1;
        }
        return -1;
    }
    // a section row shows its first visible page's count, and a badge when any of its pages has one
    function sectionCount(s) { const t = tabsOf(s); return t.length > 0 ? countOf(t[0].p) : -1; }
    function sectionBadge(s) { return tabsOf(s).some(e => badgeOf(e.p) !== "") ? "!" : ""; }
    // 远程终端 (13) is the managed remote's shell: it exists only while the target is a remote; 端口映射 (14) is this
    // machine's (the client API is never routed to a remote), so it hides like the other local pages
    onRemoteChanged: if (remote && page !== 6 && (page < 9 || page === 14 || page === 15)) page = 12; else if (!remote && page === 13) page = 12
    property Item navTarget: null // the selected sidebar row (null: 设置 in the footer)

    closeHides: trayAvailable
    titleText: remote ? "远程 「" + serverRemotes.targetName + "」" : live && backend.profiles.activeName.length > 0 ? "订阅 「" + backend.profiles.activeName + "」" : ""

    Binding { target: Theme; property: "mode"; value: backend.settings.theme }
    Binding { target: backend; property: "windowShown"; value: win.visible && win.visibility !== Window.Minimized }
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
        // the tray's colours (tray::upColor / downColor): upload amber, download teal, darker on the light pill
        upColor: Theme.dark ? "#f5a524" : "#92400e"
        downColor: Theme.dark ? "#2dd4bf" : "#115e59"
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
    RoleConfirmDialog {}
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
    Connections {
        target: smartPick
        function onDone(message, error) { win.toast(message, error ? "error" : "success"); }
    }
    Connections {
        target: nodeCleanup
        function onDone(message, error) { win.toast(message, error ? "error" : "success"); }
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
        ruleTopoHost.item?.closeOverlays();
        win.clearToasts();
        if (win.remote && name !== "servers-remote" && !name.startsWith("terminal")) serverRemotes.switchLocal();
        const map = { overview: 0, "overview-guide": 0, "overview-checkup": 0, proxies: 1, "proxies-menu": 1, "proxies-speedtest": 1, "proxies-streaming": 1, "proxies-groupmenu": 1, "proxies-refused": 1, "proxies-hidden": 1, profiles: 2, "profiles-editor": 2,
                      "profiles-import": 2, connections: 3, rules: 4, "rules-expanded": 4, logs: 5, settings: 6, "settings-mid": 6, "settings-about": 6,
                      topology: 7, tests: 8, "tests-dialog": 8, "tests-menu": 8, nodes: 9, "nodes-residential": 9, "nodes-provider": 9, "nodes-channel": 9,
                      exit: 10, "exit-dialog": 10, relay: 11, "relay-lan": 11, "relay-secret": 11, "relay-entry": 11, "relay-service": 11,
                      "relay-service-edit": 11, "relay-tenant": 11, "relay-repin": 11, "relay-unused": 11, "relay-unused-confirm": 11,
                      servers: 12, "servers-add": 12, "servers-remote": 12, terminal: 13, "terminal-code": 13,
                      forwards: 14, "forwards-edit": 14, leak: 15, "leak-udp": 15, "leak-fixed": 15,
                      board: 16, "board-groups": 16, "board-consumers": 16, "board-flow": 16, "board-batch": 16,
                      "rule-topology": 17, "rule-topology-picker": 17, "rule-topology-group": 17,
                      "smart-pick": 18, "smart-pick-more": 18, "nodes-cleanup": 9, "nodes-cleanup-confirm": 9, "nodes-cleanup-done": 9,
                      "nodes-cleanup-deleted": 9 };
        page = map[name] !== undefined ? map[name] : 0;
        const profilesPage = profilesHost.item, proxiesPage = proxiesHost.item, settingsPage = settingsHost.item;
        if (name.startsWith("tests")) testsHost.item.demo(name);
        if (name.startsWith("nodes")) nodesHost.item.demo(name);
        if (name.startsWith("exit")) exitHost.item.demo(name);
        if (name.startsWith("relay")) relayHost.item.demo(name);
        if (name.startsWith("servers")) serversHost.item.demo(name);
        if (name.startsWith("terminal")) terminalHost.item.demo(name);
        if (name.startsWith("forwards")) forwardsHost.item.demo(name);
        if (name.startsWith("board")) boardHost.item.demo(name);
        if (name.startsWith("leak")) leakHost.item.demo(name);
        if (name.startsWith("rule-topology")) ruleTopoHost.item.demo(name);
        if (name.startsWith("smart-pick")) smartPickHost.item.demo(name);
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
        overviewHost.item?.demoGuide(name === "overview-guide");
        overviewHost.item?.demoCheckup(name === "overview-checkup");
        if (settingsPage) {
            settingsPage.contentY = name === "settings-about" ? Math.max(0, settingsPage.contentHeight - settingsPage.height) : 0;
            if (name === "settings-mid") settingsPage.contentY = Math.max(0, (settingsPage.contentHeight - settingsPage.height) / 2);
            if (name === "settings-agent") settingsPage.demoAgent();
        }
    }

    // the tray's 一键体检 (#190): 概览 with the checkup dialog running
    Connections {
        target: backend.checkup
        function onOpenRequested() {
            win.page = 0;
            if (overviewHost.item) return overviewHost.item.openCheckup();
            const once = () => { overviewHost.loaded.disconnect(once); overviewHost.item.openCheckup(); };
            overviewHost.loaded.connect(once);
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

    // a sidebar row bound to one section; the row of the section on screen becomes navTarget
    // (inline components do not see this file's ids, so the window state comes in through properties)
    component NavItem: SidebarItem {
        id: nav
        required property var entry
        property string section: ""
        property bool sliding: false
        readonly property bool current: section === entry.s
        signal pick(string s)
        signal becameCurrent(Item item)
        text: entry.t
        iconName: entry.i
        // while the indicator slides the row stays plain; it takes the selected look when the pill lands
        selected: current && !sliding
        onClicked: pick(entry.s)
        onCurrentChanged: if (current) becameCurrent(nav)
        Component.onCompleted: if (current) becameCurrent(nav)
    }

    // a group caption in the sidebar (HX-UI-Qt SidebarSection's look); a foldable one is a button with a chevron
    component NavSection: RowLayout {
        id: sec
        property string text
        property bool foldable: false
        property bool open: true
        property string hint: ""
        signal toggled()
        Layout.fillWidth: true
        Layout.topMargin: Theme.space3
        Layout.bottomMargin: 2
        Layout.leftMargin: 10
        Layout.rightMargin: 10
        spacing: 4
        activeFocusOnTab: foldable
        Accessible.role: foldable ? Accessible.Button : Accessible.StaticText
        Accessible.name: text + (foldable ? (open ? " 收起" : " 展开") : "")
        Keys.onSpacePressed: if (foldable) toggled()
        Keys.onReturnPressed: if (foldable) toggled()
        Text {
            Layout.fillWidth: true
            text: sec.text
            color: hover.hovered && sec.foldable ? Theme.mutedForeground : Theme.textFaint
            font.pixelSize: Theme.fontCaption
            font.letterSpacing: 0.4
        }
        Icon {
            visible: sec.foldable
            name: sec.open ? "chevron-down" : "chevron-right"
            size: 12
            color: hover.hovered || sec.activeFocus ? Theme.mutedForeground : Theme.textFaint
        }
        HoverHandler { id: hover; enabled: sec.foldable; cursorShape: Qt.PointingHandCursor }
        TapHandler { enabled: sec.foldable; onTapped: sec.toggled() }
        Tooltip { text: sec.hint; shown: hover.hovered && sec.hint !== "" }
    }

    sidebar: Sidebar {
        appName: "HX-Pxy"
        appIcon: "qrc:/icons/hx-pxy-256.png"
        onHeaderClicked: win.page = 0
        NavSection { text: "常用"; visible: !win.remote }
        NavItem {
            id: firstNav
            entry: navTable.sections[0]
            visible: win.tabsOf(entry.s).length > 0
            section: win.sectionOf(win.page)?.s ?? ""; sliding: navPill.sliding
            onPick: s => win.openSection(s)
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
                    radius: width / 2
                    anchors.verticalCenter: parent.verticalCenter
                    color: Theme.brand
                }
            }
        }
        Repeater {
            model: navTable.group("common").filter(e => e.s !== "overview")
            delegate: NavItem {
                required property var modelData
                entry: modelData
                visible: win.tabsOf(entry.s).length > 0
                section: win.sectionOf(win.page)?.s ?? ""; sliding: navPill.sliding
                onPick: s => win.openSection(s)
                onBecameCurrent: item => win.navTarget = item
                count: win.sectionCount(entry.s)
                badge: win.sectionBadge(entry.s); badgeTone: "danger"
            }
        }
        NavSection {
            text: "高级"
            // it stays open (no chevron) while the page on screen is one of its rows, so a click always does something
            foldable: !win.remote && win.sectionOf(win.page)?.g !== "advanced"
            open: win.advancedOpen
            hint: navTable.group("advanced").map(e => e.t).join(", ") + ": 平时用不到, 点这里" + (open ? "收起" : "展开")
            onToggled: backend.prefs.navAdvancedOpen = !backend.prefs.navAdvancedOpen
        }
        Repeater {
            model: navTable.group("advanced")
            delegate: NavItem {
                required property var modelData
                entry: modelData
                visible: win.advancedOpen && win.tabsOf(entry.s).length > 0
                section: win.sectionOf(win.page)?.s ?? ""; sliding: navPill.sliding
                onPick: s => win.openSection(s)
                onBecameCurrent: item => win.navTarget = item
                count: win.sectionCount(entry.s)
                badge: win.sectionBadge(entry.s); badgeTone: "danger"
            }
        }
        footer: [
            SidebarItem {
                text: backend.connected ? "已连接" : backend.restarting ? "正在重连…" : "未连接"
                iconName: backend.connected ? "plug" : "unplug"
                badge: backend.connected ? "" : "!"
                badgeTone: "danger"
                onClicked: win.page = 6
            },
            SidebarItem {
                readonly property bool current: win.page === 6
                text: navTable.settings.t
                iconName: navTable.settings.i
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
        // left out of the background warm-up (pagesArea): loading it does something, not just draw
        property bool lazy: false
        anchors.fill: parent
        active: current || wanted
        // while the window is hidden nobody sees a blocked frame: the background warm-up loads in one go there
        asynchronous: !screenshotMode && win.visible
        onCurrentChanged: if (current) wanted = true
        // an expected restart keeps the last values on screen, greyed (#109). Dimmed per page: an opacity on the
        // pages' container made every first page switch 3-10x slower (2026-12-23, 50 ms -> 500 ms)
        opacity: current && status === Loader.Ready ? (backend.restarting ? 0.6 : 1) : 0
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

        // a layout inside a layout fills height by default: with no banner shown it would push the pages off-screen
        DaemonBanners { id: daemonBanners; Layout.fillWidth: true; Layout.fillHeight: false }
        Banner {
            Layout.fillWidth: true
            Layout.leftMargin: Theme.space6
            Layout.rightMargin: Theme.space6
            Layout.topMargin: Theme.space3
            shown: !backend.connected && !daemonBanners.soft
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

        // the pages of the section on screen, as tabs (代理组 | 节点看板, 连接 | 流量拓扑 | 日志, ...); a section of one page
        // has none. The model follows the section, not the page, so switching tabs only slides the underline.
        TabBar {
            id: sectionTabs
            readonly property string section: win.sectionOf(win.page)?.s ?? ""
            readonly property var tabs: section !== "" ? win.tabsOf(section) : []
            visible: tabs.length > 1
            Layout.fillWidth: true
            Layout.leftMargin: Theme.space6
            Layout.rightMargin: Theme.space6
            Layout.topMargin: Theme.space3
            model: tabs.map(e => ({ text: e.t, icon: e.i }))
            onActivated: i => win.page = tabs[i].p
        }
        // re-asserted on every page change: a click sets currentIndex itself, which would end a plain binding
        Binding { target: sectionTabs; property: "currentIndex"; value: sectionTabs.tabs.findIndex(e => e.p === win.page) }

        Item {
            id: pagesArea
            property bool warmed: false
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            // Load the pages not visited yet in the background, one at a time while nothing else loads, so a first
            // visit is as quick as a return visit: a first visit used to fade the old page out, wait 0.6-1.2 s on
            // the new one and stutter meanwhile (2026-12-24). Mostly done while the window is still hidden (tray
            // start); on screen it waits 1.5 s after a page switch, since loading a page costs 50-100 ms frames (#123).
            property double lastSwitch: 0
            Connections { target: win; function onPageChanged() { pagesArea.lastSwitch = Date.now() } }
            Timer {
                interval: 300
                repeat: true
                running: !screenshotMode && !pagesArea.warmed
                onTriggered: {
                    if (win.visible && Date.now() - pagesArea.lastSwitch < 1500) return
                    const hosts = pagesArea.children
                    for (let i = 0; i < hosts.length; ++i)
                        if (hosts[i].status === Loader.Loading) return
                    for (let i = 0; i < hosts.length; ++i) {
                        const h = hosts[i]
                        if (h.lazy !== false || h.active) continue
                        h.wanted = true
                        return
                    }
                    pagesArea.warmed = true
                }
            }
            PageHost { id: overviewHost; current: win.page === 0; sourceComponent: Component { OverviewPage { onNavigate: p => win.page = p } } }
            PageHost { id: proxiesHost; current: win.page === 1; sourceComponent: Component { ProxiesPage { onNavigate: p => win.page = p } } }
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
            PageHost { id: terminalHost; lazy: true; current: win.page === 13; sourceComponent: Component { TerminalPage {} } }
            PageHost { id: forwardsHost; current: win.page === 14; sourceComponent: Component { ForwardsPage {} } }
            PageHost { id: leakHost; current: win.page === 15; sourceComponent: Component { LeakPage {} } }
            PageHost { id: boardHost; current: win.page === 16; sourceComponent: Component { NodeBoardPage {} } }
            PageHost { id: ruleTopoHost; current: win.page === 17; sourceComponent: Component { RuleTopologyPage {} } }
            PageHost { id: smartPickHost; current: win.page === 18; sourceComponent: Component { SmartPickPage {} } }
        }
    }
}

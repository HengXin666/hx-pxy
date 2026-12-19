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
        { t: "设置", i: "settings" }
    ]

    closeHides: trayAvailable
    titleText: live ? "配置 「" + backend.profiles.activeName + "」" : ""

    Binding { target: Theme; property: "mode"; value: backend.settings.theme }
    // The connections topic is heavy; subscribe only while a page that shows it is on screen.
    Binding {
        target: backend
        property: "wantConnections"
        value: win.visible && win.visibility !== Window.Minimized && (win.page === 0 || win.page === 3)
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

    // Screenshot mode drives the UI through this (ScreenshotRunner).
    function prepareShot(name) {
        profilesPage.closeOverlays();
        proxiesPage.closeOverlays();
        win.clearToasts();
        const map = { overview: 0, proxies: 1, "proxies-menu": 1, "proxies-speedtest": 1, "proxies-streaming": 1, "proxies-groupmenu": 1, "proxies-refused": 1, "proxies-hidden": 1, profiles: 2, "profiles-editor": 2,
                      "profiles-import": 2, connections: 3, rules: 4, "rules-expanded": 4, logs: 5, settings: 6, "settings-mid": 6, "settings-about": 6 };
        page = map[name] !== undefined ? map[name] : 0;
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
        rulesPage.demo(name === "rules-expanded");
        settingsPage.contentY = name === "settings-about" ? Math.max(0, settingsPage.contentHeight - settingsPage.height) : 0;
        if (name === "settings-mid") settingsPage.contentY = Math.max(0, (settingsPage.contentHeight - settingsPage.height) / 2);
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

    sidebar: Sidebar {
        appName: "HX-Pxy"
        appIcon: "qrc:/icons/hx-pxy-256.png"
        onHeaderClicked: win.page = 0
        SidebarSection { text: "代理" }
        Repeater {
            model: 3
            delegate: SidebarItem {
                required property int index
                text: win.pages[index].t
                iconName: win.pages[index].i
                selected: win.page === index
                count: index === 1 && backend.groups.count > 0 ? backend.groups.count : -1
                onClicked: win.page = index
            }
        }
        SidebarSection { text: "流量" }
        Repeater {
            model: 3
            delegate: SidebarItem {
                required property int index
                readonly property int p: index + 3
                text: win.pages[p].t
                iconName: win.pages[p].i
                selected: win.page === p
                count: p === 3 && backend.wantConnections && backend.connectionModel.count > 0 ? backend.connectionModel.count
                     : p === 4 && backend.ruleGroups.total > 0 ? backend.ruleGroups.total : -1
                onClicked: win.page = p
            }
        }
        footer: [
            SidebarItem {
                text: backend.connected ? "已连接 hx-pxyd" : "未连接"
                iconName: backend.connected ? "plug" : "unplug"
                onClicked: win.page = 6
            },
            SidebarItem {
                text: win.pages[6].t
                iconName: win.pages[6].i
                selected: win.page === 6
                onClicked: win.page = 6
            }
        ]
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
            title: "未连接 hx-pxyd"
            text: backend.settings.effectiveBaseUrl + (backend.connectionError.length > 0 ? " · " + backend.connectionError : " · 正在重试…")
            actionText: "立即重试"
            onAction: backend.reconnect()
        }

        StackLayout {
            Layout.fillWidth: true
            Layout.fillHeight: true
            currentIndex: win.page
            OverviewPage { onNavigate: p => win.page = p }
            ProxiesPage { id: proxiesPage }
            ProfilesPage { id: profilesPage }
            ConnectionsPage {}
            RulesPage { id: rulesPage }
            LogsPage {}
            SettingsPage { id: settingsPage }
        }
    }
}

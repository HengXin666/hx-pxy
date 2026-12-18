// Main window: sidebar navigation on the left, pages on the right. Closing hides to the tray.
// All state is read from `backend` (C++); QML only presents and forwards clicks.
import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Layouts

ApplicationWindow {
    id: win
    width: 1180
    height: 760
    minimumWidth: 940
    minimumHeight: 600
    visible: false
    title: "HX-Pxy"
    color: Theme.background
    font.pixelSize: 13

    property int page: 0
    property bool trayAvailable: false
    readonly property var pages: [
        { t: "概览", i: Icons.dashboard },
        { t: "代理", i: Icons.globe },
        { t: "配置", i: Icons.doc },
        { t: "连接", i: Icons.swap },
        { t: "规则", i: Icons.list },
        { t: "日志", i: Icons.article },
        { t: "设置", i: Icons.settings }
    ]

    // Basic style popups, menus and scroll bars follow the palette
    palette.window: Theme.popover
    palette.windowText: Theme.popoverForeground
    palette.base: Theme.card
    palette.text: Theme.foreground
    palette.button: Theme.secondary
    palette.buttonText: Theme.secondaryForeground
    palette.highlight: Theme.brand
    palette.highlightedText: Theme.brandForeground
    palette.mid: Theme.borderStrong
    palette.dark: Theme.mutedForeground

    Binding { target: Theme; property: "mode"; value: backend.settings.theme }
    Binding { target: Theme; property: "fontMono"; value: monoFamily }
    // The connections topic is heavy; subscribe only while a page that shows it is on screen.
    Binding {
        target: backend
        property: "wantConnections"
        value: win.visible && win.visibility !== Window.Minimized && (win.page === 0 || win.page === 3)
    }

    onClosing: close => {
        // Back to the tray; without a tray, closing quits.
        if (win.trayAvailable) {
            close.accepted = false;
            win.hide();
        }
    }

    Connections {
        target: backend
        function onToast(text, error) { toast.show(text, error); }
    }

    // Screenshot mode drives the UI through this (ScreenshotRunner).
    function prepareShot(name) {
        profilesPage.closeOverlays();
        const map = { overview: 0, proxies: 1, profiles: 2, "profiles-editor": 2, "profiles-import": 2,
                      connections: 3, rules: 4, logs: 5, settings: 6 };
        page = map[name] !== undefined ? map[name] : 0;
        if (name === "profiles-editor") profilesPage.demoEditor();
        if (name === "profiles-import") profilesPage.demoImport();
    }

    Shortcut { sequences: ["Ctrl+1"]; onActivated: win.page = 0 }
    Shortcut { sequences: ["Ctrl+2"]; onActivated: win.page = 1 }
    Shortcut { sequences: ["Ctrl+3"]; onActivated: win.page = 2 }
    Shortcut { sequences: ["Ctrl+4"]; onActivated: win.page = 3 }
    Shortcut { sequences: ["Ctrl+W"]; onActivated: win.close() }

    RowLayout {
        anchors.fill: parent
        spacing: 0

        // ---- sidebar ----
        Rectangle {
            Layout.preferredWidth: 216
            Layout.fillHeight: true
            color: Theme.sidebar
            Rectangle { anchors.right: parent.right; width: 1; height: parent.height; color: Theme.sidebarBorder }

            ColumnLayout {
                anchors.fill: parent
                anchors.margins: 12
                anchors.topMargin: 18
                spacing: 3

                RowLayout {
                    Layout.leftMargin: 6
                    Layout.bottomMargin: 18
                    spacing: 10
                    Rectangle {
                        width: 34; height: 34; radius: 10
                        gradient: Gradient {
                            orientation: Gradient.Horizontal
                            GradientStop { position: 0; color: Theme.brand }
                            GradientStop { position: 1; color: Theme.chart2 }
                        }
                        Text { anchors.centerIn: parent; text: "HX"; color: "#ffffff"; font.pixelSize: 13; font.weight: Font.Bold }
                    }
                    ColumnLayout {
                        spacing: 1
                        Text { text: "HX-Pxy"; color: Theme.sidebarForeground; font.pixelSize: 15; font.weight: Font.DemiBold }
                        RowLayout {
                            spacing: 5
                            Rectangle {
                                width: 7; height: 7; radius: 4
                                color: backend.connected ? Theme.success : Theme.destructive
                            }
                            Text {
                                text: backend.connected ? "已连接 hx-pxyd" : "未连接"
                                color: Theme.mutedForeground
                                font.pixelSize: 11
                            }
                        }
                    }
                }

                Repeater {
                    model: win.pages
                    delegate: NavItem {
                        required property var modelData
                        required property int index
                        text: modelData.t
                        icon: modelData.i
                        selected: win.page === index
                        trailing: index === 3 && backend.connected && backend.connectionModel.count > 0 && backend.wantConnections
                                  ? backend.connectionModel.count : ""
                        onClicked: win.page = index
                    }
                }

                Item { Layout.fillHeight: true }

                // live speed + mode at the bottom of the sidebar
                Rectangle {
                    Layout.fillWidth: true
                    implicitHeight: speedCol.implicitHeight + 20
                    radius: Theme.radiusLg
                    color: Theme.dark ? Theme.surface1 : Theme.card
                    border.color: Theme.sidebarBorder
                    ColumnLayout {
                        id: speedCol
                        anchors.fill: parent
                        anchors.margins: 10
                        spacing: 5
                        RowLayout {
                            spacing: 6
                            Icon { size: 13; path: Icons.up; color: Theme.chartUp }
                            Text { text: backend.traffic.upText; color: Theme.foreground; font.pixelSize: 12; font.family: Theme.fontMono; Layout.fillWidth: true }
                        }
                        RowLayout {
                            spacing: 6
                            Icon { size: 13; path: Icons.down; color: Theme.chartDown }
                            Text { text: backend.traffic.downText; color: Theme.foreground; font.pixelSize: 12; font.family: Theme.fontMono; Layout.fillWidth: true }
                        }
                        RowLayout {
                            spacing: 6
                            visible: backend.status.valid
                            Badge {
                                text: backend.status.mode === "global" ? "全局" : backend.status.mode === "direct" ? "直连" : "规则"
                            }
                            Badge {
                                visible: backend.status.systemProxyEnabled
                                text: "系统代理"
                                tint: Theme.success
                            }
                            Badge {
                                visible: backend.status.tunEnabled
                                text: "TUN"
                                tint: Theme.info
                            }
                        }
                    }
                }
            }
        }

        // ---- content ----
        ColumnLayout {
            Layout.fillWidth: true
            Layout.fillHeight: true
            spacing: 0

            OfflineBanner { Layout.fillWidth: true }

            StackLayout {
                Layout.fillWidth: true
                Layout.fillHeight: true
                currentIndex: win.page
                OverviewPage { onNavigate: p => win.page = p }
                ProxiesPage {}
                ProfilesPage { id: profilesPage }
                ConnectionsPage {}
                RulesPage {}
                LogsPage {}
                SettingsPage {}
            }
        }
    }

    Toast { id: toast; anchors.bottom: parent.bottom; anchors.bottomMargin: 24 }
}

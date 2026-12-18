// 概览: mode, system proxy and TUN, live speed chart, totals, active profile, data plane, ports
import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Layouts
import HxPxy

Flickable {
    id: page
    signal navigate(int page)
    readonly property var st: backend.status
    readonly property bool live: backend.connected && st.valid
    contentHeight: col.implicitHeight + 48
    clip: true
    boundsBehavior: Flickable.StopAtBounds
    ScrollBar.vertical: ScrollBar {}

    ColumnLayout {
        id: col
        x: 24
        y: 22
        width: page.width - 48
        spacing: 14

        PageHeader {
            title: "概览"
            subtitle: page.live ? "配置 「" + backend.profiles.activeName + "」 · 数据面 " + (page.st.dataplaneVersion || "-")
                                : "等待 hx-pxyd…"
        }

        // Another TUN would fight ours for the routes (docs/CLIENT.md §3)
        Rectangle {
            visible: page.st.foreignTun.length > 0
            Layout.fillWidth: true
            implicitHeight: warnRow.implicitHeight + 22
            radius: Theme.radiusLg
            color: Qt.rgba(Theme.warning.r, Theme.warning.g, Theme.warning.b, Theme.dark ? 0.12 : 0.1)
            border.color: Qt.rgba(Theme.warning.r, Theme.warning.g, Theme.warning.b, 0.45)
            RowLayout {
                id: warnRow
                anchors.fill: parent
                anchors.margins: 11
                anchors.leftMargin: 14
                spacing: 10
                Icon { size: 18; path: Icons.warning; color: Theme.warning }
                ColumnLayout {
                    spacing: 2
                    Layout.fillWidth: true
                    Text {
                        text: "发现外来 TUN: " + page.st.foreignTun.join(", ")
                        color: Theme.foreground
                        font.pixelSize: 13
                        font.weight: Font.DemiBold
                    }
                    Text {
                        Layout.fillWidth: true
                        text: "另一个代理 (如 Clash Verge) 的 TUN 还开着。两个 TUN 会互相抢路由形成回环, hx-pxy 的 TUN 已停用; 关掉它或退出 Verge 后自动恢复。"
                        color: Theme.mutedForeground
                        font.pixelSize: 12
                        wrapMode: Text.Wrap
                    }
                }
            }
        }

        GridLayout {
            Layout.fillWidth: true
            columns: 3
            columnSpacing: 14
            rowSpacing: 14

            // ---- row 1: mode / system proxy / TUN ----
            Card {
                title: "代理模式"
                icon: Icons.globe
                Layout.fillWidth: true
                Layout.preferredWidth: 1
                Layout.fillHeight: true
                Segmented {
                    enabled: page.live
                    itemWidth: 72
                    value: page.st.mode
                    options: [{ label: "规则", value: "rule" }, { label: "全局", value: "global" }, { label: "直连", value: "direct" }]
                    onPicked: v => backend.setMode(v)
                }
                Text {
                    Layout.fillWidth: true
                    text: page.st.mode === "global" ? "全部流量走 GLOBAL 组选中的节点"
                        : page.st.mode === "direct" ? "全部流量直连, 不经过代理"
                        : "按规则表分流 (" + backend.rules.count + " 条规则)"
                    color: Theme.mutedForeground
                    font.pixelSize: 12
                    wrapMode: Text.Wrap
                }
            }
            Card {
                title: "系统代理"
                icon: Icons.desktop
                Layout.fillWidth: true
                Layout.preferredWidth: 1
                Layout.fillHeight: true
                header: ToggleSwitch {
                    enabled: page.live
                    checked: page.st.systemProxyEnabled
                    onToggled: on => backend.setSystemProxy(on)
                }
                Text {
                    text: page.st.systemProxyEnabled ? "已开启 · 127.0.0.1:" + page.st.mixedPort : "已关闭"
                    color: page.st.systemProxyEnabled ? Theme.success : Theme.foreground
                    font.pixelSize: 15
                    font.weight: Font.DemiBold
                }
                Text {
                    Layout.fillWidth: true
                    text: page.live ? "写入 " + page.st.desktopText + ", 关闭时还原原值" : "-"
                    color: Theme.mutedForeground
                    font.pixelSize: 12
                    wrapMode: Text.Wrap
                }
            }
            Card {
                title: "TUN 模式"
                icon: Icons.shield
                Layout.fillWidth: true
                Layout.preferredWidth: 1
                Layout.fillHeight: true
                header: ToggleSwitch {
                    // turning off stays possible even when unavailable
                    enabled: page.live && (page.st.tunAvailable || page.st.tunEnabled)
                    checked: page.st.tunEnabled
                    onToggled: on => backend.setTun(on)
                }
                Text {
                    text: page.st.tunEnabled ? "已开启 · hx-pxy-tun" : page.st.tunAvailable || !page.live ? "已关闭" : "不可用"
                    color: page.st.tunEnabled ? Theme.success : (!page.st.tunAvailable && page.live ? Theme.warning : Theme.foreground)
                    font.pixelSize: 15
                    font.weight: Font.DemiBold
                }
                Text {
                    Layout.fillWidth: true
                    text: page.st.tunReasonText.length > 0 ? page.st.tunReasonText : "接管全部流量, 包括不认系统代理的程序"
                    color: page.st.tunReasonText.length > 0 ? Theme.warning : Theme.mutedForeground
                    font.pixelSize: 12
                    wrapMode: Text.Wrap
                }
            }

            // ---- row 2: speed chart + totals ----
            Card {
                title: "实时速率"
                icon: Icons.bolt
                Layout.columnSpan: 2
                Layout.fillWidth: true
                Layout.preferredWidth: 2
                header: [
                    Rectangle { width: 8; height: 8; radius: 4; color: Theme.chartUp },
                    Text { text: "上传"; color: Theme.mutedForeground; font.pixelSize: 11 },
                    Item { width: 6 },
                    Rectangle { width: 8; height: 8; radius: 4; color: Theme.chartDown },
                    Text { text: "下载"; color: Theme.mutedForeground; font.pixelSize: 11 }
                ]
                RowLayout {
                    spacing: 28
                    ColumnLayout {
                        spacing: 0
                        Text { text: "上传"; color: Theme.mutedForeground; font.pixelSize: 11 }
                        Text { text: backend.traffic.upText; color: Theme.chartUp; font.pixelSize: 22; font.weight: Font.DemiBold; font.family: Theme.fontMono }
                    }
                    ColumnLayout {
                        spacing: 0
                        Text { text: "下载"; color: Theme.mutedForeground; font.pixelSize: 11 }
                        Text { text: backend.traffic.downText; color: Theme.chartDown; font.pixelSize: 22; font.weight: Font.DemiBold; font.family: Theme.fontMono }
                    }
                }
                SpeedChart {
                    Layout.fillWidth: true
                    Layout.preferredHeight: 150
                    history: backend.traffic
                    upColor: Theme.chartUp
                    downColor: Theme.chartDown
                    gridColor: Theme.border
                    labelColor: Theme.textFaint
                }
            }
            Card {
                title: "流量统计"
                icon: Icons.swap
                Layout.fillWidth: true
                Layout.preferredWidth: 1
                Layout.fillHeight: true
                StatLine { label: "上传总量"; value: backend.formatBytes(backend.connectionModel.uploadTotal) }
                StatLine { label: "下载总量"; value: backend.formatBytes(backend.connectionModel.downloadTotal) }
                StatLine { label: "活动连接"; value: backend.connectionModel.count }
                StatLine { label: "近 2 分钟峰值"; value: backend.formatBytes(backend.traffic.peak) + "/s" }
                Item { Layout.fillHeight: true }
                PillButton {
                    Layout.fillWidth: true
                    text: "查看连接"
                    icon: Icons.swap
                    onClicked: page.navigate(3)
                }
            }

            // ---- row 3: profile / data plane / ports ----
            Card {
                title: "当前配置"
                icon: Icons.doc
                Layout.fillWidth: true
                Layout.preferredWidth: 1
                Layout.fillHeight: true
                ProfileSummary { Layout.fillWidth: true }
                Item { Layout.fillHeight: true }
                PillButton { text: "管理配置"; icon: Icons.edit; onClicked: page.navigate(2) }
            }
            Card {
                title: "数据面"
                icon: Icons.chip
                Layout.fillWidth: true
                Layout.preferredWidth: 1
                Layout.fillHeight: true
                RowLayout {
                    spacing: 8
                    Rectangle {
                        width: 10; height: 10; radius: 5
                        color: page.st.dataplaneRunning ? Theme.success : Theme.destructive
                        SequentialAnimation on opacity {
                            running: page.st.dataplaneRunning
                            loops: Animation.Infinite
                            NumberAnimation { to: 0.35; duration: 900 }
                            NumberAnimation { to: 1; duration: 900 }
                        }
                    }
                    Text {
                        text: !page.live ? "未知" : page.st.dataplaneRunning ? "Mihomo 运行中" : "Mihomo 未运行"
                        color: Theme.foreground
                        font.pixelSize: 15
                        font.weight: Font.DemiBold
                    }
                }
                StatLine { label: "版本"; value: page.st.dataplaneVersion || "-" }
                StatLine { label: "状态版本"; value: page.live ? "#" + page.st.revision : "-" }
                Text {
                    Layout.fillWidth: true
                    visible: page.st.lastApplyError.length > 0
                    text: "上次应用失败: " + page.st.lastApplyError
                    color: Theme.destructive
                    font.pixelSize: 12
                    wrapMode: Text.Wrap
                }
                Text {
                    Layout.fillWidth: true
                    visible: page.live && page.st.lastApplyError.length === 0
                    text: "最近一次配置已成功应用"
                    color: Theme.mutedForeground
                    font.pixelSize: 12
                }
            }
            Card {
                title: "端口"
                icon: Icons.lan
                Layout.fillWidth: true
                Layout.preferredWidth: 1
                Layout.fillHeight: true
                spacing: 4
                PortRow { label: "混合端口"; port: page.st.mixedPort }
                PortRow { label: "SOCKS5"; port: page.st.socksPort; scheme: "socks5" }
                PortRow { label: "HTTP"; port: page.st.httpPort }
                PortRow { label: "共享入口"; port: page.st.sharedInboundPort }
                PortRow { label: "统一入口"; port: page.st.entryPort }
                PillButton {
                    Layout.topMargin: 6
                    Layout.fillWidth: true
                    text: "复制终端代理命令"
                    icon: Icons.terminal
                    kind: "tint"
                    enabled: backend.proxyCommand.length > 0
                    tip: backend.proxyCommand
                    onClicked: backend.copyText(backend.proxyCommand, "终端代理命令")
                }
            }
        }
    }
}

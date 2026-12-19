// 概览: live speed with chart, mode, system proxy and TUN with their reasons, data plane, profile, ports
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page
    signal navigate(int page)
    readonly property var st: backend.status
    readonly property bool live: backend.connected && st.valid
    readonly property var modes: ["rule", "global", "direct"]

    // "1.89 MB/s" -> value "1.89 MB", unit "/s"
    function speedValue(t) { return t.endsWith("/s") ? t.slice(0, -2) : t; }
    function portText(p) { return p > 0 ? "127.0.0.1:" + p : "未启用"; }

    title: "概览"
    subtitle: live ? "配置 「" + backend.profiles.activeName + "」 · Mihomo " + (st.dataplaneVersion || "-") + " · 状态 #" + st.revision
                   : "等待 hx-pxyd…"
    actions: [
        SegmentedControl {
            id: modeSeg
            enabled: page.live
            model: [{ text: "规则", icon: "route" }, { text: "全局", icon: "globe" }, { text: "直连", icon: "arrow-right" }]
            currentIndex: Math.max(0, page.modes.indexOf(page.st.mode))
            onActivated: i => {
                backend.setMode(page.modes[i]);
                currentIndex = Qt.binding(() => Math.max(0, page.modes.indexOf(page.st.mode)));
            }
        }
    ]

    // Another TUN would fight ours for the routes (docs/CLIENT.md §3)
    Banner {
        Layout.fillWidth: true
        shown: page.st.foreignTun.length > 0
        tone: "warning"
        title: "发现外来 TUN: " + page.st.foreignTun.join(", ")
        text: "另一个代理 (如 Clash Verge) 的 TUN 还开着, 两个 TUN 会互相抢路由形成回环, 所以 hx-pxy 的 TUN 已停用; 关掉它或退出 Verge 后自动恢复。"
    }

    // ---- speed ----
    Card {
        title: "实时速率 (每秒)"
        actions: [
            Button { size: "sm"; kind: "ghost"; iconName: "arrow-up-right"; text: "查看连接"; onClicked: page.navigate(3) },
            Badge {
                anchors.verticalCenter: parent ? parent.verticalCenter : undefined
                text: !page.live ? "未连接" : page.st.mode === "global" ? "全局模式" : page.st.mode === "direct" ? "直连模式" : "规则模式"
                tone: page.live ? "brand" : "neutral"
                dot: true
            }
        ]
        RowLayout {
            id: stats
            Layout.fillWidth: true
            // narrow windows (1000 px) squeeze the gaps instead of pushing the card past the page
            spacing: page.width < 1100 ? Theme.space4 : Theme.space8
            StatTile { value: page.speedValue(backend.traffic.upText); unit: "/s"; caption: "上传"; tint: Theme.chart1; Layout.preferredWidth: 130 }
            StatTile { value: page.speedValue(backend.traffic.downText); unit: "/s"; caption: "下载"; tint: Theme.chart2; Layout.preferredWidth: 130 }
            StatTile { value: backend.formatBytes(backend.connectionModel.uploadTotal); caption: "上传总量" }
            StatTile { value: backend.formatBytes(backend.connectionModel.downloadTotal); caption: "下载总量" }
            StatTile { value: String(backend.connectionModel.count); caption: "活动连接" }
            Item { Layout.fillWidth: true }
        }
        // 直连 vs 代理 (vs 拒绝), up+down stacked: the top edge is the total (CLIENT_API §3.4.1); an older daemon
        // without the split keeps the plain up / down chart
        // a Flow: at 1000 px the three legends and 最忙出口 do not fit one line, wrap instead of widening the card
        Flow {
            visible: backend.traffic.hasSplit
            Layout.fillWidth: true
            spacing: Theme.space6
            Repeater {
                model: [
                    { name: "直连", hint: "DIRECT, 不经订阅", color: Theme.success, rate: backend.traffic.directRate, total: backend.traffic.directTotal },
                    { name: "代理", hint: "经代理节点", color: Theme.brand, rate: backend.traffic.proxyRate, total: backend.traffic.proxyTotal },
                    { name: "拒绝", hint: "REJECT", color: Theme.destructive, rate: backend.traffic.rejectRate, total: backend.traffic.rejectTotal }
                ]
                delegate: RowLayout {
                    required property var modelData
                    spacing: Theme.space2
                    Rectangle { implicitWidth: 10; implicitHeight: 10; radius: 3; color: modelData.color }
                    Column {
                        Text {
                            text: modelData.name + "  " + backend.formatBytes(modelData.rate) + "/s"
                            color: Theme.foreground
                            font.pixelSize: Theme.fontSmall
                            font.weight: Font.Medium
                            font.features: { "tnum": 1 }
                        }
                        Text {
                            text: modelData.hint + " · 本次共 " + backend.formatBytes(modelData.total)
                            color: Theme.textFaint
                            font.pixelSize: Theme.fontCaption
                        }
                    }
                }
            }
            Text {
                visible: backend.traffic.top.length > 0
                width: Math.min(implicitWidth, 360)
                height: 30
                verticalAlignment: Text.AlignVCenter
                text: {
                    const t = backend.traffic.top[0];
                    return t ? "最忙出口  " + (t.cls === "direct" ? "直连" : t.node) + (t.group && t.group !== t.node ? " · " + t.group : "")
                               + "  " + backend.formatBytes(t.up + t.down) + "/s" : "";
                }
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontCaption
                elide: Text.ElideRight
            }
        }
        AreaChart {
            Layout.fillWidth: true
            chartHeight: 110
            capacity: 60
            stacked: backend.traffic.hasSplit
            legend: !backend.traffic.hasSplit
            series: backend.traffic.hasSplit ? [
                { name: "直连", values: backend.traffic.directSeries, color: Theme.success },
                { name: "代理", values: backend.traffic.proxySeries, color: Theme.brand },
                { name: "拒绝", values: backend.traffic.rejectSeries, color: Theme.destructive }
            ] : [
                { name: "下载", values: backend.traffic.downSeries, color: Theme.chart2 },
                { name: "上传", values: backend.traffic.upSeries, color: Theme.chart1 }
            ]
            label: v => backend.formatBytes(v) + "/s"
        }
    }

    // ---- switches and data plane ----
    GridLayout {
        Layout.fillWidth: true
        columns: 3
        columnSpacing: Theme.space4
        rowSpacing: Theme.space4

        Card {
            Layout.fillHeight: true
            title: "系统代理"
            actions: [
                ToggleSwitch {
                    id: sysSwitch
                    enabled: page.live
                    checked: page.st.systemProxyEnabled
                    onToggled: {
                        backend.setSystemProxy(checked);
                        checked = Qt.binding(() => page.st.systemProxyEnabled);
                    }
                }
            ]
            StatusLine {
                iconName: "monitor"
                tone: page.st.systemProxyEnabled ? "success" : "neutral"
                text: page.st.systemProxyEnabled ? "已开启 · 127.0.0.1:" + page.st.mixedPort : "已关闭"
            }
            Text {
                Layout.fillWidth: true
                text: page.live ? "写入 " + page.st.desktopText + ", 关闭时还原原值" : "—"
                color: Theme.textFaint
                font.pixelSize: Theme.fontCaption
                wrapMode: Text.Wrap
            }
        }
        Card {
            Layout.fillHeight: true
            title: "TUN 模式"
            actions: [
                ToggleSwitch {
                    // turning off stays possible even when unavailable
                    enabled: page.live && (page.st.tunAvailable || page.st.tunEnabled)
                    checked: page.st.tunEnabled
                    onToggled: {
                        backend.setTun(checked);
                        checked = Qt.binding(() => page.st.tunEnabled);
                    }
                }
            ]
            StatusLine {
                iconName: "shield"
                tone: page.st.tunEnabled ? "success" : page.live && !page.st.tunAvailable ? "warning" : "neutral"
                text: page.st.tunEnabled ? "已开启 · hx-pxy-tun" : page.st.tunAvailable || !page.live ? "已关闭" : "不可用"
            }
            Text {
                Layout.fillWidth: true
                text: page.st.tunReasonText.length > 0 ? page.st.tunReasonText : "接管全部流量, 包括不认系统代理的程序"
                color: page.st.tunReasonText.length > 0 ? Theme.warning : Theme.textFaint
                font.pixelSize: Theme.fontCaption
                wrapMode: Text.Wrap
            }
            // 授权 TUN: pkexec setcap on the bundled Mihomo, then restart the daemon (DaemonLauncher::enableTun).
            // A daemon this client did not start is the user's to grant; the button says so instead.
            Button {
                visible: page.live && !page.st.tunEnabled && page.st.tunReason === "no_capability"
                size: "sm"
                kind: "soft"
                iconName: "shield-check"
                text: daemon.tunBusy ? "正在授权…" : "授权 TUN"
                loading: daemon.tunBusy
                enabled: daemon.managed
                tip: daemon.managed ? "用 pkexec 给 Mihomo 加 CAP_NET_ADMIN 后重启守护进程"
                                    : "守护进程不是本客户端启动的, 请自行 setcap cap_net_admin,cap_net_bind_service+ep"
                onClicked: if (!daemon.tunBusy) daemon.enableTun()
            }
        }
        Card {
            Layout.fillHeight: true
            title: "数据面"
            StatusLine {
                iconName: "cpu"
                tone: page.st.dataplaneRunning ? "success" : page.live ? "danger" : "neutral"
                text: !page.live ? "未知" : page.st.dataplaneRunning ? "Mihomo 运行中" : "Mihomo 未运行"
            }
            KeyValueRow { key: "版本"; value: page.st.dataplaneVersion || "—"; mono: true }
            Text {
                Layout.fillWidth: true
                text: page.st.lastApplyError.length > 0 ? "上次应用失败: " + page.st.lastApplyError
                    : page.live ? "最近一次配置已成功应用" : "—"
                color: page.st.lastApplyError.length > 0 ? Theme.destructive : Theme.textFaint
                font.pixelSize: Theme.fontCaption
                wrapMode: Text.Wrap
            }
        }
    }

    // ---- profile and ports ----
    GridLayout {
        Layout.fillWidth: true
        columns: 2
        columnSpacing: Theme.space4
        rowSpacing: Theme.space4

        Card {
            Layout.fillHeight: true
            title: "当前配置"
            actions: [ Button { size: "sm"; kind: "ghost"; iconName: "pencil"; text: "管理"; onClicked: page.navigate(2) } ]
            Repeater {
                model: backend.profiles
                delegate: ColumnLayout {
                    id: prof
                    required property bool active
                    required property string name
                    required property string type
                    required property bool hasUsage
                    required property real usageFraction
                    required property string usageText
                    required property string expireText
                    required property string updatedText
                    visible: active
                    Layout.fillWidth: true
                    spacing: Theme.space2
                    RowLayout {
                        Layout.fillWidth: true
                        spacing: Theme.space2
                        Avatar { name: prof.name; size: 28; round: false }
                        Text {
                            Layout.fillWidth: true
                            text: name
                            color: Theme.foreground
                            font.pixelSize: Theme.fontLarge
                            font.weight: Font.DemiBold
                            elide: Text.ElideRight
                        }
                        Badge { text: type === "remote" ? "订阅" : "本地"; tone: type === "remote" ? "info" : "neutral" }
                    }
                    ProgressBar {
                        visible: hasUsage
                        Layout.fillWidth: true
                        Layout.topMargin: Theme.space1
                        value: usageFraction
                        thickness: 6
                        tone: usageFraction > 0.9 ? "danger" : usageFraction > 0.75 ? "warning" : "brand"
                    }
                    RowLayout {
                        Layout.fillWidth: true
                        visible: hasUsage || expireText.length > 0
                        Text { text: usageText; visible: hasUsage; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall; font.family: Theme.fontMono }
                        Item { Layout.fillWidth: true }
                        Text { text: expireText; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
                    }
                    Text { text: "更新于 " + updatedText; color: Theme.textFaint; font.pixelSize: Theme.fontCaption }
                }
            }
            EmptyState {
                visible: backend.profiles.count === 0
                Layout.fillWidth: true
                iconName: "file-text"
                title: "还没有配置"
                text: "添加订阅, 或从 Clash Verge 一键导入"
                actionText: "去添加"
                onAction: page.navigate(2)
            }
        }
        Card {
            Layout.fillHeight: true
            title: "端口"
            spacing: Theme.space1
            actions: [
                Button {
                    size: "sm"
                    kind: "soft"
                    iconName: "terminal"
                    text: "复制终端代理命令"
                    enabled: backend.proxyCommand.length > 0
                    tip: backend.proxyCommand
                    onClicked: backend.copyText(backend.proxyCommand, "终端代理命令")
                }
            ]
            Repeater {
                model: [
                    { k: "混合端口 (HTTP + SOCKS5)", p: page.st.mixedPort },
                    { k: "SOCKS5", p: page.st.socksPort },
                    { k: "HTTP", p: page.st.httpPort },
                    { k: "共享入口", p: page.st.sharedInboundPort },
                    { k: "统一入口", p: page.st.entryPort }
                ]
                delegate: KeyValueRow {
                    required property var modelData
                    key: modelData.k
                    value: page.portText(modelData.p)
                    mono: modelData.p > 0
                    copyable: modelData.p > 0
                    valueColor: modelData.p > 0 ? Theme.foreground : Theme.textFaint
                    onCopied: backend.toast("已复制 " + value, false)
                }
            }
        }
    }
}

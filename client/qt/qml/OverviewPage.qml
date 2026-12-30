// 概览: whether this computer is online through hx-pxy (OverviewConnectionCard), the first-run wizard once
// (FirstRunDialog) and checklist (OverviewGuideCard) until it is done, the live speed chart, then cards: 当前节点, 出口 IP, 接管 (system proxy / TUN), 当前配置, 数据面, 端口.
// Each card is its own file (Overview*Card.qml); explanations live in tooltips, the cards carry labels and values.
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page
    signal navigate(int page)
    readonly property var st: backend.status
    readonly property bool live: backend.connected && st.valid
    readonly property var modes: ["rule", "global", "direct"]
    readonly property int columns: width < 900 ? 2 : 3

    function portText(p) { return p > 0 ? "127.0.0.1:" + p : "未启用"; }
    // screenshots: pin the chart's tooltip near the right edge, or clear it
    function demoHover(on) { speed.hoverIndex = on ? 52 : -1; }
    // called before every shot (Main.qml prepareShot), so it also closes the wizard of overview-firstrun
    function demoGuide(on) { guide.demo = on; firstRun.close(); }
    function demoCheckup(on) { on ? checkupDialog.openAndRun() : checkupDialog.close(); }
    function openCheckup() { checkupDialog.openAndRun(); }
    function demoFirstRun() { firstRun.demo(); }
    // the wizard opens by itself once: a first run, nothing imported yet (and not while taking screenshots)
    readonly property bool wantsFirstRun: live && st.activeProfile.length === 0 && backend.profiles.count === 0
                                          && !backend.prefs.firstRunShown && !screenshotMode
    onWantsFirstRunChanged: if (wantsFirstRun) firstRunTimer.restart()
    Component.onCompleted: if (wantsFirstRun) firstRunTimer.restart()

    title: "概览"
    subtitle: live ? "代理开没开, 走的哪个节点, 网站看到的 IP 是什么, 都在这一页" : "等待 hx-pxyd…"
    actions: [
        Button {
            anchors.verticalCenter: parent.verticalCenter
            kind: "secondary"
            iconName: "radar"
            text: "一键体检"
            enabled: backend.connected
            onClicked: checkupDialog.openAndRun()
        },
        InfoTip { anchors.verticalCenter: parent.verticalCenter; label: "了解更多"; text: "右边三个按钮是代理模式:\n规则: 按订阅里的规则分流, 国内直连, 国外走代理 (平时用这个)\n"
                + "全局: 所有流量都走当前节点\n直连: 所有流量都不走代理, 相当于临时关掉\n\n"
                + "模式只决定「怎么分流」; 程序的流量要先进来: 打开下面「代理开关」里的系统代理或 TUN。" },
        SegmentedControl {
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
        title: "外来 TUN: " + page.st.foreignTun.join(", ")
        text: "两个 TUN 会抢路由, hx-pxy 的 TUN 已停用; 关掉它后自动恢复。"
    }
    // hx-pxyd lost CAP_NET_ADMIN (an update replaced dataDir/bin/hx-pxyd): the bypass ip rules are not written.
    // 重新授权 = the one-time pkexec setcap, which restarts the daemon (DaemonLauncher::enableTun, tray/tun_cap_notice.h)
    Banner {
        Layout.fillWidth: true
        shown: page.live && page.st.tunBypassReason === "no_capability"
        tone: "warning"
        title: "TUN 权限缺失"
        text: daemon.managed ? "服务端多半刚更新过, 局域网与直连绕行规则没有生效"
                             : "服务端多半刚更新过, 局域网与直连绕行规则没有生效; 外部实例请给它的 hx-pxyd 执行 setcap cap_net_admin=+ep"
        actionText: !daemon.managed ? "" : daemon.tunBusy ? "正在授权…" : daemon.tunManualCommand.length > 0 ? "复制命令" : "重新授权"
        onAction: {
            if (daemon.tunBusy) return
            if (daemon.tunManualCommand.length === 0) return daemon.enableTun()
            clip.text = daemon.tunManualCommand
            clip.selectAll()
            clip.copy()
            backend.toast("已复制, 粘到终端执行", false)
        }
    }
    // no polkit agent to prompt with: the banner offers the same setcap as a sudo command instead
    Text {
        Layout.fillWidth: true
        visible: page.live && page.st.tunBypassReason === "no_capability" && daemon.tunManualCommand.length > 0
        text: daemon.tunManualCommand
        font.family: "monospace"
        color: Theme.textFaint
        wrapMode: Text.WrapAnywhere
        textFormat: Text.PlainText
    }
    TextEdit { id: clip; visible: false }

    OverviewConnectionCard {
        Layout.fillWidth: true
        node: nodeCard.now
        onAddProfile: firstRun.start()
        onCheckup: checkupDialog.openAndRun()
    }

    OverviewGuideCard {
        id: guide
        Layout.fillWidth: true
        exitKnown: exitCard.known
        onOpenProfiles: page.navigate(2)
        onCheckExit: exitCard.lookup()
    }

    OverviewSpeedCard { id: speed; onOpenConnections: page.navigate(3) }

    GridLayout {
        Layout.fillWidth: true
        columns: page.columns
        columnSpacing: Theme.space4
        rowSpacing: Theme.space4

        OverviewNodeCard {
            id: nodeCard
            Layout.fillWidth: true; Layout.fillHeight: true; Layout.preferredWidth: 100
            onOpenProxies: page.navigate(1)
        }
        OverviewExitIpCard {
            id: exitCard
            Layout.fillWidth: true; Layout.fillHeight: true; Layout.preferredWidth: 100
            nodeKey: nodeCard.now
        }
        OverviewNetworkCard { Layout.fillWidth: true; Layout.fillHeight: true; Layout.preferredWidth: 100 }

        Card {
            Layout.fillWidth: true; Layout.fillHeight: true; Layout.preferredWidth: 100
            title: "当前订阅"
            actions: [ IconButton { iconName: "pencil"; tip: "管理订阅"; onClicked: page.navigate(2) } ]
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
                            text: prof.name
                            color: Theme.foreground
                            font.pixelSize: Theme.fontLarge
                            font.weight: Font.DemiBold
                            elide: Text.ElideRight
                        }
                        Badge { text: prof.type === "remote" ? "订阅" : "本地"; tone: prof.type === "remote" ? "info" : "neutral" }
                    }
                    ProgressBar {
                        visible: prof.hasUsage
                        Layout.fillWidth: true
                        value: prof.usageFraction
                        thickness: 6
                        tone: prof.usageFraction > 0.9 ? "danger" : prof.usageFraction > 0.75 ? "warning" : "brand"
                    }
                    RowLayout {
                        Layout.fillWidth: true
                        Text {
                            visible: prof.hasUsage
                            text: prof.usageText
                            color: Theme.mutedForeground
                            font.pixelSize: Theme.fontSmall
                            font.family: Theme.fontMono
                        }
                        Item { Layout.fillWidth: true }
                        Text {
                            text: prof.expireText || ("更新于 " + prof.updatedText)
                            color: Theme.mutedForeground
                            font.pixelSize: Theme.fontSmall
                            elide: Text.ElideLeft
                        }
                    }
                }
            }
            EmptyState {
                visible: backend.profiles.count === 0
                Layout.fillWidth: true
                iconName: "file-text"
                title: "还没有订阅"
                text: "导入机场给的 Clash 订阅链接, 节点和规则都从订阅来"
                actionText: "导入订阅"
                onAction: page.navigate(2)
            }
        }

        OverviewCoreCard { Layout.fillWidth: true; Layout.fillHeight: true; Layout.preferredWidth: 100 }

        Card {
            Layout.fillWidth: true; Layout.fillHeight: true; Layout.preferredWidth: 100
            title: "本机代理端口"
            spacing: Theme.space1
            actions: [
                InfoTip {
                    anchors.verticalCenter: parent.verticalCenter
                    text: "程序手动填代理时用这些地址。\n混合端口 (mixed): HTTP 与 SOCKS5 共用一个端口, 系统代理也指向它\n"
                          + "共享入口: 给别的设备用的一个端口, 按用户名分到不同代理组 (「中转」页设置)\n"
                          + "统一入口: 一个端口聚合住宅代理, 订阅节点与直连, 按用户名里的参数挑出口 (「中转」页设置)\n"
                          + "右边的终端按钮复制 export http_proxy=... 命令。"
                },
                IconButton {
                    iconName: "terminal"
                    tip: "复制终端代理命令\n" + backend.proxyCommand
                    enabled: backend.proxyCommand.length > 0
                    onClicked: backend.copyText(backend.proxyCommand, "终端代理命令")
                }
            ]
            // only the ports in use; 未启用 ones add nothing at a glance
            Repeater {
                model: [
                    { k: "混合 (HTTP+SOCKS5)", p: page.st.mixedPort },
                    { k: "SOCKS5", p: page.st.socksPort },
                    { k: "HTTP", p: page.st.httpPort },
                    { k: "共享入口", p: page.st.sharedInboundPort },
                    { k: "统一入口", p: page.st.entryPort }
                ].filter(r => r.p > 0)
                delegate: KeyValueRow {
                    required property var modelData
                    Layout.fillWidth: true
                    key: modelData.k
                    value: page.portText(modelData.p)
                    mono: true
                    copyable: true
                    onCopied: backend.toast("已复制 " + value, false)
                }
            }
            Text {
                visible: page.live && Math.max(page.st.mixedPort, page.st.socksPort, page.st.httpPort, page.st.sharedInboundPort, page.st.entryPort) <= 0
                text: "没有启用的端口"
                color: Theme.textFaint
                font.pixelSize: Theme.fontSmall
            }
        }
    }

    CheckupDialog { id: checkupDialog }
    FirstRunDialog { id: firstRun }
    // a moment after connecting, so a slow first profile list does not open it for someone who has one
    Timer { id: firstRunTimer; interval: 1500; onTriggered: if (page.wantsFirstRun) firstRun.start() }
}

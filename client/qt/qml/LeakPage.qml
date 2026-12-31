// 泄露检测 (docs/CLIENT_API.md §3.11): hx-pxyd checks once, read-only, whether traffic leaves without the proxy (UDP a
// node cannot carry falling to DIRECT, IPv6 skipping the TUN, DNS upstreams dialed directly, time zone vs exit).
// The page leads with the verdict and the one fix that helps most (strict mode, the diagnosis listener, the TUN),
// then the path app → 入口 → 规则 → 代理组 → 节点 → 出口 overall and per protocol (ChainFlow, the leaking hops
// marked), then one card per check (出口 IP, DNS, WebRTC, IPv6, QUIC/UDP, 时区, DoH). leak_view.h folds the answer.
// While Clash Verge owns the TUN the page reports Clash's path and changes nothing; strict mode is stored and takes
// effect only under hx-pxy's TUN.
import QtQuick
import QtQuick.Layouts
import HxUi
import HxPxy.Backend

Page {
    id: page
    // inside LeakCheck a bare `backend` is its own (null) property, so the context's Backend goes in through the page
    readonly property QtObject daemon: backend
    LeakCheck { id: lc; backend: page.daemon }
    readonly property bool hxTun: lc.tunOwner === "hx-pxy"
    readonly property int okCount: lc.checks.filter(c => c.tone === "success").length
    readonly property string verdictTone: !lc.done ? "neutral" : lc.leaking ? "danger" : lc.warnCount > 0 ? "warning" : "success"
    // the chain shown: 总览 or one protocol, kept by id across re-checks
    property string chainId: "path"
    readonly property int chainIndex: Math.max(0, lc.chains.findIndex(c => c.id === chainId))
    readonly property var chain: lc.chains.length > 0 ? lc.chains[chainIndex] : null
    readonly property var chainRow: lc.protocols.find(p => p.id === chainId) ?? null

    function toneColor(tone) { return tone === "danger" ? Theme.destructive : tone === "warning" ? Theme.warning : tone === "success" ? Theme.success : Theme.mutedForeground; }

    title: "泄露检测"
    subtitle: lc.ownerText
    actions: [
        Button {
            size: "sm"; kind: lc.done ? "secondary" : "primary"; iconName: "refresh-cw"; text: lc.done ? "重新检测" : "开始检测"
            loading: lc.running; enabled: backend.connected && !lc.running
            onClicked: lc.start()
        }
    ]

    // first check once the page is shown and the daemon answers, in either order (opened with --page 15 at launch)
    property bool started: false
    function autoStart() { if (visible && !started && backend.connected) { started = true; lc.loadStrict(); lc.start(); } }
    onVisibleChanged: autoStart()
    Component.onCompleted: autoStart()
    Connections { target: backend; function onConnectedChanged() { page.autoStart(); } }

    // screenshots: leak (strict off, the overall path), leak-udp (the UDP path), leak-fixed (strict on)
    function demo(name) {
        started = true;
        chainId = name === "leak-udp" ? "udp" : "path";
        lc.setStrict(name === "leak-fixed", "block");
    }

    Banner { Layout.fillWidth: true; shown: lc.error.length > 0; tone: "error"; text: lc.error }

    // the verdict and the fix
    Card {
        Layout.fillWidth: true
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space4
            Rectangle {
                Layout.alignment: Qt.AlignTop
                implicitWidth: 52; implicitHeight: 52; radius: 26
                color: Qt.rgba(page.toneColor(page.verdictTone).r, page.toneColor(page.verdictTone).g, page.toneColor(page.verdictTone).b, 0.14)
                Behavior on color { ColorAnimation { duration: Theme.durBase } }
                Icon {
                    anchors.centerIn: parent
                    name: lc.running && !lc.done ? "radar" : lc.leaking ? "shield" : "shield-check"
                    size: 26
                    color: page.toneColor(page.verdictTone)
                }
            }
            ColumnLayout {
                Layout.fillWidth: true
                spacing: Theme.space1
                Text {
                    Layout.fillWidth: true
                    text: !lc.done ? (lc.running ? "正在检测…" : "还没有检测")
                          : lc.leaking ? lc.leakCount + " 处泄露" : lc.warnCount > 0 ? "没有确定的泄露" : "没有发现泄露"
                    color: page.verdictTone === "neutral" ? Theme.foreground : page.toneColor(page.verdictTone)
                    font.pixelSize: Theme.fontTitle
                    font.weight: Font.DemiBold
                }
                Text {
                    Layout.fillWidth: true
                    text: lc.done ? "出口 IP, DNS, WebRTC, IPv6, QUIC, 时区与 DoH 要指向同一个出口; 下面的链路图标出漏在哪一跳"
                                  : "约 10 秒; 只读, 不切换节点, 不改路由"
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall
                    wrapMode: Text.Wrap
                }
                RowLayout {
                    visible: lc.done
                    spacing: Theme.space2
                    Layout.topMargin: Theme.space1
                    Badge { visible: lc.leakCount > 0; tone: "danger"; dot: true; text: "泄露 " + lc.leakCount }
                    Badge { visible: lc.warnCount > 0; tone: "warning"; dot: true; text: "留意 " + lc.warnCount }
                    Badge { tone: "success"; dot: true; text: "通过 " + page.okCount + " / " + lc.checks.length + " 项" }
                    Badge { visible: lc.strictActive; tone: "info"; iconName: "shield-check"; text: "严格模式生效中" }
                }
            }
            // the one fix that helps most
            Rectangle {
                visible: lc.done && lc.fix.kind !== "none"
                Layout.preferredWidth: 380
                Layout.alignment: Qt.AlignTop
                implicitHeight: fixCol.implicitHeight + Theme.space3 * 2
                radius: Theme.radiusLg
                color: lc.fix.kind === "advice" ? Theme.muted : Theme.brandSoft
                ColumnLayout {
                    id: fixCol
                    anchors.fill: parent
                    anchors.margins: Theme.space3
                    spacing: Theme.space1
                    RowLayout {
                        spacing: Theme.space2
                        Icon { name: lc.fix.kind === "advice" ? "info" : "sparkles"; size: 14; color: lc.fix.kind === "advice" ? Theme.mutedForeground : Theme.brand }
                        Text { Layout.fillWidth: true; text: lc.fix.title ?? ""; color: Theme.foreground; font.pixelSize: Theme.fontSmall; font.weight: Font.DemiBold; elide: Text.ElideRight }
                    }
                    Text {
                        Layout.fillWidth: true
                        text: lc.fix.text ?? ""
                        color: Theme.mutedForeground
                        font.pixelSize: Theme.fontCaption
                        wrapMode: Text.Wrap
                    }
                    Button {
                        visible: (lc.fix.action ?? "").length > 0
                        Layout.topMargin: Theme.space1
                        size: "sm"; kind: "primary"; iconName: "shield-check"
                        text: lc.fix.action ?? ""
                        loading: lc.strictBusy || lc.running
                        enabled: backend.connected && !lc.strictBusy && !lc.running
                        onClicked: lc.applyFix()
                    }
                }
            }
        }
    }

    Card {
        Layout.fillWidth: true
        title: "链路"
        subtitle: "一条连接从左到右经过的每一跳; 红色标记是泄露所在。切到各协议看它自己的路"
        TabBar {
            Layout.fillWidth: true
            visible: lc.chains.length > 0
            model: lc.chains.map(c => ({ text: c.name, dot: c.tone === "danger" }))
            currentIndex: page.chainIndex
            onActivated: i => page.chainId = lc.chains[i].id
        }
        ChainFlow {
            Layout.fillWidth: true
            Layout.topMargin: Theme.space2
            visible: page.chain !== null
            model: page.chain ? page.chain.hops : []
            flowing: lc.running
        }
        Text {
            Layout.fillWidth: true
            visible: page.chainRow !== null && page.chainRow.detail.length > 0
            text: page.chainRow ? page.chainRow.detail : ""
            color: page.chainRow && page.chainRow.severity === "leak" ? Theme.destructive : Theme.mutedForeground
            font.pixelSize: Theme.fontCaption
            wrapMode: Text.Wrap
        }
        Banner {
            Layout.fillWidth: true
            shown: lc.proxySkipped && lc.fix.kind !== "proxy"
            tone: "warning"
            text: "经代理的 TCP 与 UDP 出口还没测: 诊断入口没开。打开它会应用一次配置, 之后检测都能测到"
            actionText: lc.running ? "" : "打开诊断入口并检测"
            onAction: lc.startWithProxy()
        }
        EmptyState {
            Layout.fillWidth: true
            visible: lc.chains.length === 0
            iconName: "route"
            title: lc.running ? "正在检测…" : "还没有检测"
            text: "约 10 秒; 检测只读, 不切换节点, 不改路由"
        }
    }

    // one card per check; placeholders spin while the first check runs
    GridLayout {
        id: grid
        Layout.fillWidth: true
        columns: width > 1100 ? 4 : width > 720 ? 3 : 2
        columnSpacing: Theme.space3
        rowSpacing: Theme.space3
        readonly property var placeholders: [
            { title: "出口 IP", iconName: "globe" }, { title: "DNS 解析器", iconName: "server" },
            { title: "WebRTC / STUN", iconName: "radar" }, { title: "IPv6", iconName: "network" },
            { title: "QUIC / UDP", iconName: "zap" }, { title: "时区 / 语言", iconName: "clock" }, { title: "DoH / DoT", iconName: "lock" }]
        Repeater {
            model: lc.checks.length > 0 ? lc.checks : grid.placeholders
            delegate: CheckCard {
                required property var modelData
                Layout.fillWidth: true
                Layout.fillHeight: true
                Layout.preferredWidth: 1
                iconName: modelData.iconName
                title: modelData.title
                tone: modelData.tone ?? "neutral"
                statusText: modelData.status ?? "未测"
                busy: lc.running && lc.checks.length === 0
                facts: modelData.facts ?? []
                detail: modelData.detail ?? ""
            }
        }
    }

    Card {
        Layout.fillWidth: true
        title: "严格模式"
        subtitle: page.hxTun || !lc.done ? "只在 hx-pxy 当桌面代理 (它的 TUN 打开) 时生效; 关掉后配置与原来完全一样"
                                         : "hx-pxy 现在不管 TUN, 开关会存下, 等它当桌面代理时才生效"
        SettingRow {
            iconName: "shield"
            title: "严格模式"
            text: "节点不支持 UDP 时拒绝而不是直连, IPv6 进 TUN, DNS 全劫持并按规则查询; hx-pxyd 与 hxoad 仍直连"
            ToggleSwitch {
                enabled: backend.connected && !lc.strictBusy
                checked: lc.strictEnabled
                onToggled: {
                    lc.setStrict(checked, lc.strictIpv6);
                    checked = Qt.binding(() => lc.strictEnabled);
                }
            }
        }
        SettingRow {
            iconName: "globe"
            title: "IPv6"
            text: "拒绝: IPv6 一律不出去; 代理: IPv6 照规则走节点"
            SegmentedControl {
                size: "sm"
                enabled: backend.connected && !lc.strictBusy
                model: ["拒绝", "代理"]
                currentIndex: lc.strictIpv6 === "proxy" ? 1 : 0
                onActivated: i => {
                    lc.setStrict(lc.strictEnabled, i === 1 ? "proxy" : "block");
                    currentIndex = Qt.binding(() => lc.strictIpv6 === "proxy" ? 1 : 0);
                }
            }
        }
    }

    Card {
        Layout.fillWidth: true
        visible: lc.processes.length > 0
        title: "每进程路径"
        subtitle: "hx-pxy 数据面里的活动连接; 兜底直连 = UDP 没命中代理规则, 走了 DIRECT"
        Repeater {
            model: lc.processes
            delegate: RowLayout {
                id: proc
                required property var modelData
                Layout.fillWidth: true
                spacing: Theme.space3
                Rectangle { implicitWidth: 8; implicitHeight: 8; radius: 4; color: proc.modelData.udpFallback > 0 ? Theme.destructive : Theme.success }
                Text { Layout.fillWidth: true; text: proc.modelData.process; color: Theme.foreground; font.pixelSize: Theme.fontSmall; elide: Text.ElideRight }
                Text {
                    text: proc.modelData.connections + " 条 · 直连 " + proc.modelData.direct
                          + (proc.modelData.udpFallback > 0 ? " · 兜底直连 " + proc.modelData.udpFallback : "")
                    color: proc.modelData.udpFallback > 0 ? Theme.destructive : Theme.mutedForeground
                    font.pixelSize: Theme.fontCaption
                    font.family: Theme.fontMono
                }
            }
        }
    }

    Card {
        Layout.fillWidth: true
        visible: lc.findings.length > 0
        title: "全部检查项"
        subtitle: "守护进程给出的每一条结论, 泄露在前"
        Repeater {
            model: lc.findings
            delegate: RowLayout {
                id: row
                required property var modelData
                Layout.fillWidth: true
                spacing: Theme.space3
                Badge {
                    Layout.preferredWidth: 56
                    text: row.modelData.hopName
                    tone: row.modelData.severity === "leak" ? "danger" : row.modelData.severity === "warn" ? "warning" : "success"
                }
                ColumnLayout {
                    Layout.fillWidth: true
                    spacing: 0
                    Text { text: row.modelData.title; color: Theme.foreground; font.pixelSize: Theme.fontSmall; font.weight: Font.Medium }
                    Text {
                        Layout.fillWidth: true
                        text: row.modelData.detail
                        color: Theme.mutedForeground
                        font.pixelSize: Theme.fontCaption
                        wrapMode: Text.Wrap
                    }
                }
            }
        }
    }
}

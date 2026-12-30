// 泄露检测 (docs/CLIENT_API.md §3.11): hx-pxyd checks once, read-only, whether traffic leaves without the proxy (UDP a
// node cannot carry falling to DIRECT, IPv6 skipping the TUN, DNS upstreams dialed directly, time zone vs exit). The
// path app → TUN → rule → group → node → exit carries a red dot where a leak sits; 各协议链路 draws it once per
// protocol (TCP, UDP/WebRTC, QUIC, DNS, DoH, IPv6) with the node's UDP flag. While Clash Verge owns the TUN
// the page reports Clash's path and changes nothing; strict mode is stored and takes effect only under hx-pxy's TUN.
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

    function toneOf(severity) { return severity === "leak" ? "danger" : severity === "warn" ? "warning" : "success"; }
    function colorOf(severity) { return severity === "leak" ? Theme.destructive : severity === "warn" ? Theme.warning : Theme.success; }

    title: "泄露检测"
    subtitle: lc.ownerText
    actions: [
        Button {
            size: "sm"; kind: "primary"; iconName: "shield-check"; text: lc.done ? "重新检测" : "开始检测"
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

    Banner { Layout.fillWidth: true; shown: lc.error.length > 0; tone: "error"; text: lc.error }
    Banner {
        Layout.fillWidth: true
        shown: lc.done
        tone: lc.leaking ? "error" : lc.warnCount > 0 ? "warning" : "success"
        title: lc.leaking ? lc.leakCount + " 处泄露" : lc.warnCount > 0 ? "没有确定的泄露, " + lc.warnCount + " 处要留意" : "没有发现泄露"
        text: lc.leaking && page.hxTun && !lc.strictEnabled ? "打开下面的严格模式可以堵住 UDP, IPv6 与 DNS 这几条路" : ""
    }

    Card {
        Layout.fillWidth: true
        title: "链路"
        subtitle: "一个程序的流量从左到右经过的每一跳; 红点是泄露所在"
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space1
            Repeater {
                model: lc.path
                delegate: RowLayout {
                    id: hop
                    required property var modelData
                    required property int index
                    Layout.fillWidth: true
                    spacing: Theme.space1
                    Icon { visible: hop.index > 0; name: "chevron-right"; size: 14; color: Theme.textFaint }
                    Rectangle {
                        Layout.fillWidth: true
                        implicitHeight: col.implicitHeight + Theme.space2 * 2
                        radius: Theme.radiusMd
                        color: Theme.card
                        border.color: hop.modelData.severity === "leak" ? Theme.destructive : Theme.border
                        ColumnLayout {
                            id: col
                            anchors.fill: parent
                            anchors.margins: Theme.space2
                            spacing: 2
                            RowLayout {
                                spacing: Theme.space1
                                Rectangle { implicitWidth: 8; implicitHeight: 8; radius: 4; color: page.colorOf(hop.modelData.severity) }
                                Text { text: hop.modelData.name; color: Theme.mutedForeground; font.pixelSize: Theme.fontCaption }
                            }
                            Text {
                                Layout.fillWidth: true
                                text: hop.modelData.label
                                color: Theme.foreground
                                font.pixelSize: Theme.fontSmall
                                elide: Text.ElideRight
                            }
                        }
                    }
                }
            }
        }
        EmptyState {
            Layout.fillWidth: true
            visible: lc.path.length === 0
            iconName: "shield"
            title: lc.running ? "正在检测…" : "还没有检测"
            text: "约 10 秒; 检测只读, 不切换节点, 不改路由"
        }
    }

    Card {
        Layout.fillWidth: true
        visible: lc.protocols.length > 0
        title: "各协议链路"
        subtitle: "每种流量各自走的路: 规则 → 代理组 → 节点 → 对方看到的出口"
        Banner {
            Layout.fillWidth: true
            shown: lc.proxySkipped
            tone: "warning"
            text: "经代理的 TCP 与 UDP 出口还没测: 诊断入口没开。打开它会应用一次配置, 之后检测都能测到"
            actionText: lc.running ? "" : "打开诊断入口并检测"
            onAction: lc.startWithProxy()
        }
        Repeater {
            model: lc.protocols
            delegate: ColumnLayout {
                id: proto
                required property var modelData
                Layout.fillWidth: true
                spacing: 2
                RowLayout {
                    Layout.fillWidth: true
                    spacing: Theme.space2
                    Rectangle { implicitWidth: 8; implicitHeight: 8; radius: 4; color: page.colorOf(proto.modelData.severity) }
                    Text {
                        Layout.preferredWidth: 150
                        text: proto.modelData.name
                        color: Theme.foreground
                        font.pixelSize: Theme.fontSmall
                        font.weight: Font.Medium
                        elide: Text.ElideRight
                    }
                    Text {
                        Layout.fillWidth: true
                        text: [proto.modelData.rule || "—"].concat(proto.modelData.chain).concat([proto.modelData.exit || "—"]).join("  →  ")
                        color: Theme.mutedForeground
                        font.pixelSize: Theme.fontCaption
                        font.family: Theme.fontMono
                        elide: Text.ElideMiddle
                    }
                    Badge {
                        visible: proto.modelData.nodeUdp >= 0
                        text: proto.modelData.nodeUdp === 1 ? "节点支持 UDP" : "节点不支持 UDP"
                        tone: proto.modelData.nodeUdp === 1 ? "success" : "warning"
                    }
                }
                Text {
                    Layout.fillWidth: true
                    Layout.leftMargin: 8 + Theme.space2
                    visible: text.length > 0
                    text: proto.modelData.detail
                    color: proto.modelData.severity === "leak" ? Theme.destructive : Theme.mutedForeground
                    font.pixelSize: Theme.fontCaption
                    wrapMode: Text.Wrap
                }
            }
        }
    }

    Card {
        Layout.fillWidth: true
        visible: lc.findings.length > 0
        title: "检查项"
        Repeater {
            model: lc.findings
            delegate: RowLayout {
                id: row
                required property var modelData
                Layout.fillWidth: true
                spacing: Theme.space3
                Badge { text: row.modelData.hopName; tone: page.toneOf(row.modelData.severity) }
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
}

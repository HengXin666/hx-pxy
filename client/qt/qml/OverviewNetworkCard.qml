// 概览 · 接管: system proxy and TUN, one row each (state + switch); the long explanations are tooltips.
// TUN shows why it is unavailable, and 授权 TUN when Mihomo lacks CAP_NET_ADMIN (DaemonLauncher::enableTun).
import QtQuick
import QtQuick.Layouts
import HxUi

Card {
    id: card
    readonly property var st: backend.status
    readonly property bool live: backend.connected && st.valid

    component SwitchRow: RowLayout {
        id: row
        property string iconName
        property string label
        property string statusText
        property string tone: "neutral"
        property string hint
        property alias toggle: sw
        signal toggled(bool on)
        Layout.fillWidth: true
        spacing: Theme.space3
        Rectangle {
            implicitWidth: 32
            implicitHeight: 32
            radius: Theme.radiusMd
            color: row.tone === "success" ? Theme.successSoft : row.tone === "warning" ? Theme.warningSoft : Theme.muted
            Behavior on color { ColorAnimation { duration: Theme.durBase } }
            Icon {
                anchors.centerIn: parent
                name: row.iconName
                size: 16
                color: row.tone === "success" ? Theme.success : row.tone === "warning" ? Theme.warning : Theme.mutedForeground
            }
        }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 1
            Text { text: row.label; color: Theme.foreground; font.pixelSize: Theme.fontBody; font.weight: Font.Medium }
            Text {
                Layout.fillWidth: true
                text: row.statusText
                color: row.tone === "success" ? Theme.success : row.tone === "warning" ? Theme.warning : Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
                font.features: { "tnum": 1 }
                elide: Text.ElideRight
            }
        }
        ToggleSwitch { id: sw; onToggled: row.toggled(checked) }
        HoverHandler { id: hover }
        Tooltip { text: row.hint; shown: hover.hovered && row.hint !== "" }
    }

    title: "代理开关"
    // header as tall as the cards beside it that carry icon buttons
    actions: [
        InfoTip {
            anchors.verticalCenter: parent.verticalCenter
            text: "决定这台电脑的哪些流量交给代理 (接管); 开一个就够:\n系统代理: 改桌面的代理设置, 浏览器等认它的程序走代理, 不需要权限\n"
                  + "TUN: 建一块虚拟网卡接管所有程序, 包括终端, 游戏等不认系统代理的; 第一次要授权"
        },
        Item { implicitWidth: 1; implicitHeight: 32 }
    ]

    // 角色 (CLIENT.md §18): 服务 runs beside another proxy and touches nothing; 桌面代理 takes the desktop over.
    RowLayout {
        visible: card.live && card.st.roleKnown
        Layout.fillWidth: true
        spacing: Theme.space3
        StatusLine {
            Layout.fillWidth: true
            iconName: card.st.serviceRole ? "server" : "monitor"
            tone: card.st.serviceRole ? "neutral" : "success"
            text: card.st.serviceRole ? "角色: 服务" : "角色: 桌面代理"
            HoverHandler { id: roleHover }
            Tooltip { text: card.st.roleSummary; shown: roleHover.hovered && card.st.roleSummary !== "" }
        }
        Button {
            size: "sm"
            kind: "soft"
            text: card.st.serviceRole ? "切到桌面代理…" : "切到服务"
            tip: card.st.serviceRole ? "hx-pxy 接管本机上网; 先列出要接管的东西再确认"
                                     : "只跑 hx-pxy 自己的服务, TUN 与系统代理停用 (开关保留), 不碰 Clash Verge"
            onClicked: backend.requestRole(card.st.serviceRole ? "desktop" : "service")
        }
    }
    Rectangle { visible: card.live && card.st.roleKnown; Layout.fillWidth: true; implicitHeight: 1; color: Theme.border }
    SwitchRow {
        iconName: "monitor"
        label: "系统代理"
        // while the PUT runs the switch shows the asked-for state and takes no click (core/switch_op.h)
        readonly property var op: backend.systemProxyOp
        tone: card.st.systemProxyEnabled ? "success" : "neutral"
        statusText: op.pending ? (op.target ? "正在开启…" : "正在关闭…")
                  : card.st.systemProxyEnabled ? "已开启 · :" + card.st.mixedPort : "已关闭"
        hint: card.st.serviceRole ? "服务角色不写系统代理; 切到桌面代理后可用"
            : card.live ? "浏览器等认系统代理的程序走代理; 写入 " + card.st.desktopText + ", 关闭时还原" : ""
        toggle.enabled: card.live && !op.pending && !card.st.serviceRole
        toggle.checked: (op.pending ? op.target : card.st.systemProxyEnabled)
        onToggled: on => {
            backend.setSystemProxy(on);
            toggle.checked = Qt.binding(() => (op.pending ? op.target : card.st.systemProxyEnabled));
        }
    }
    Rectangle { Layout.fillWidth: true; implicitHeight: 1; color: Theme.border }
    SwitchRow {
        iconName: "shield"
        label: "TUN 全局接管"
        readonly property var op: backend.tunOp
        tone: card.st.tunEnabled ? "success" : card.live && !card.st.tunAvailable ? "warning" : "neutral"
        statusText: op.pending ? (op.target ? "正在开启…" : "正在关闭…")
             : card.st.tunEnabled ? "已开启" : !card.live || card.st.tunAvailable ? "已关闭"
             : card.st.tunReasonText || "不可用"
        hint: "TUN (虚拟网卡): 接管全部流量, 包括不认系统代理的程序"
        // turning off stays possible even when unavailable
        toggle.enabled: card.live && !op.pending && (card.st.tunAvailable || card.st.tunEnabled)
        toggle.checked: (op.pending ? op.target : card.st.tunEnabled)
        onToggled: on => {
            backend.setTun(on);
            toggle.checked = Qt.binding(() => (op.pending ? op.target : card.st.tunEnabled));
        }
    }
    // A daemon this client did not start is the user's to grant; the button says so instead.
    Button {
        visible: card.live && !card.st.tunEnabled && card.st.tunReason === "no_capability"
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

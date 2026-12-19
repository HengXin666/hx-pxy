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

    title: "接管"
    // header as tall as the cards beside it that carry icon buttons
    actions: [ Item { implicitWidth: 1; implicitHeight: 32 } ]

    SwitchRow {
        iconName: "monitor"
        label: "系统代理"
        tone: card.st.systemProxyEnabled ? "success" : "neutral"
        statusText: card.st.systemProxyEnabled ? "已开启 · :" + card.st.mixedPort : "已关闭"
        hint: card.live ? "写入 " + card.st.desktopText + ", 关闭时还原" : ""
        toggle.enabled: card.live
        toggle.checked: card.st.systemProxyEnabled
        onToggled: on => {
            backend.setSystemProxy(on);
            toggle.checked = Qt.binding(() => card.st.systemProxyEnabled);
        }
    }
    Rectangle { Layout.fillWidth: true; implicitHeight: 1; color: Theme.border }
    SwitchRow {
        iconName: "shield"
        label: "TUN"
        tone: card.st.tunEnabled ? "success" : card.live && !card.st.tunAvailable ? "warning" : "neutral"
        statusText: card.st.tunEnabled ? "已开启" : !card.live || card.st.tunAvailable ? "已关闭"
             : card.st.tunReasonText || "不可用"
        hint: "接管全部流量, 包括不认系统代理的程序"
        // turning off stays possible even when unavailable
        toggle.enabled: card.live && (card.st.tunAvailable || card.st.tunEnabled)
        toggle.checked: card.st.tunEnabled
        onToggled: on => {
            backend.setTun(on);
            toggle.checked = Qt.binding(() => card.st.tunEnabled);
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

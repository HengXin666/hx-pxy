// 概览 · 出口 IP: the address sites see, looked up through the mixed port (ExitIpProbe, C++). Masked until the
// eye is pressed; looked up on first show, on the refresh button and when the current node changes. No polling.
import QtQuick
import QtQuick.Layouts
import HxUi
import HxPxy.Backend

Card {
    id: card
    property string nodeKey: ""     // the current node: a change means a new exit
    property bool reveal: false
    property bool stale: true
    readonly property var st: backend.status
    readonly property bool usable: backend.connected && st.valid && st.mixedPort > 0
    readonly property bool shown: visible && usable
    readonly property bool known: probe.valid  // 概览's checklist ticks 看出口 IP on it

    function lookup() { stale = false; probe.refresh(); }
    function hostOf(url) {
        const m = /^[a-z]+:\/\/\[?([^\]\/:]+)/i.exec(url || "");
        return m && m[1] !== "localhost" ? m[1] : "127.0.0.1";
    }

    onShownChanged: if (shown && stale) lookup()
    onNodeKeyChanged: { stale = true; if (shown) settle.restart(); }
    // a switch settles (and old connections drain) before asking again
    Timer { id: settle; interval: 1500; onTriggered: if (card.shown) card.lookup() }

    ExitIpProbe {
        id: probe
        proxyHost: card.hostOf(backend.settings.effectiveBaseUrl)
        proxyPort: card.st.mixedPort
    }

    title: "出口 IP"
    actions: [
        InfoTip {
            anchors.verticalCenter: parent.verticalCenter
            text: "网站看到的你的 IP: 经本机混合端口去查, 所以显示的是当前节点的出口; 显示成节点所在地说明代理通了; 换节点后自动重查"
        },
        IconButton {
            iconName: card.reveal ? "eye-off" : "eye"
            tip: card.reveal ? "隐藏" : "显示完整 IP"
            enabled: probe.valid
            onClicked: card.reveal = !card.reveal
        },
        IconButton {
            iconName: "refresh-cw"
            tip: "重新查询"
            busy: probe.loading
            enabled: card.usable
            onClicked: if (!probe.loading) card.lookup()
        }
    ]

    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.space3
        Text {
            visible: text !== ""
            text: probe.flag(probe.countryCode)
            font.pixelSize: Theme.fontDisplay
        }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 2
            Text {
                Layout.fillWidth: true
                text: !probe.valid ? (probe.loading ? "正在查询…" : "—") : card.reveal ? probe.ip : probe.maskedIp
                color: probe.valid ? Theme.foreground : Theme.textFaint
                font.pixelSize: Theme.fontLarge
                font.weight: Font.DemiBold
                font.family: Theme.fontMono
                elide: Text.ElideMiddle
                opacity: probe.loading && probe.valid ? 0.5 : 1
                Behavior on opacity { NumberAnimation { duration: Theme.durFast } }
                TapHandler { enabled: card.reveal && probe.valid; onTapped: backend.copyText(probe.ip, "出口 IP") }
            }
            Text {
                Layout.fillWidth: true
                text: [probe.city, probe.country].filter(s => s).join(", ") || (card.usable ? "" : "本机混合端口未启用, 查不了")
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
                elide: Text.ElideRight
            }
        }
    }
    KeyValueRow { visible: probe.isp !== ""; key: "运营商"; value: probe.isp }
    KeyValueRow { visible: probe.asn !== ""; key: "ASN"; value: probe.asn; mono: true }
    Text {
        visible: probe.error !== ""
        Layout.fillWidth: true
        text: probe.error
        color: Theme.warning
        font.pixelSize: Theme.fontCaption
        elide: Text.ElideRight
    }
}

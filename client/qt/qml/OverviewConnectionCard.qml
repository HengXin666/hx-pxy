// 概览 top: one line that says whether this computer is online through hx-pxy (from the facts in /status, not the
// switches: ClientStatus::connectionOf), why not, and the one button that fixes it; below it, once, what hx-pxyd
// changed without asking (status.modeNotice: a global mode nobody chose moved back to rule). Issue #192.
import QtQuick
import QtQuick.Layouts
import HxUi

ColumnLayout {
    id: card
    property string node: ""  // the entry group's current member (OverviewNodeCard.now)
    signal addProfile()
    signal checkup()

    readonly property var st: backend.status
    readonly property bool live: backend.connected && st.valid
    readonly property string action: st.connectionAction

    spacing: Theme.space2

    Banner {
        Layout.fillWidth: true
        shown: card.live && card.st.connection.length > 0
        tone: card.st.connectionTone
        title: card.st.connection === "connected" && card.node.length > 0
               ? card.st.connectionTitle + " · " + card.node : card.st.connectionTitle
        text: card.st.connectionText
        actionText: card.action === "add_profile" ? "添加订阅"
                  : card.action === "checkup" ? "诊断"
                  : card.action === "rule" ? "切到规则"
                  : card.action === "system_proxy" ? (card.st.systemProxyEnabled ? "重新写入" : "开系统代理")
                  : ""
        onAction: {
            if (card.action === "add_profile") card.addProfile();
            else if (card.action === "checkup") card.checkup();
            else if (card.action === "rule") backend.setMode("rule");
            else if (card.action === "system_proxy") backend.setSystemProxy(true);
        }
    }

    // picking any mode records the choice and clears the notice (PUT /mode, CLIENT_API §3.1)
    Banner {
        Layout.fillWidth: true
        shown: card.live && card.st.modeNotice === "left_global"
        tone: "info"
        title: "已从全局模式改回规则模式"
        text: "之前停在全局 (国内网站也绕道代理, 变慢), 又不是你选的, 所以改回了规则: 国内直连, 国外走代理"
        actionText: "切回全局"
        dismissible: true
        onAction: backend.setMode("global")
        onDismissed: backend.setMode("rule")
    }
}

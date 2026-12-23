// 概览 · 数据面: Mihomo running or not, its version (KeyValueRow: the key is never covered, a long version
// elides with a tooltip) and how the last apply went.
import QtQuick
import QtQuick.Layouts
import HxUi

Card {
    id: card
    readonly property var st: backend.status
    readonly property bool live: backend.connected && st.valid
    readonly property bool failed: st.lastApplyError.length > 0

    title: "代理内核"
    // header as tall as the cards beside it that carry icon buttons
    actions: [
        InfoTip {
            anchors.verticalCenter: parent.verticalCenter
            text: "真正转发流量的进程 (数据面, Mihomo), 由 hx-pxyd 启动和看护。\n上次应用: 最近一次把订阅, 模式, 开关等改动交给它是否成功; 失败时它继续用上一版。"
        },
        Item { implicitWidth: 1; implicitHeight: 32 }
    ]
    StatusLine {
        iconName: "cpu"
        tone: card.st.dataplaneRunning ? "success" : card.live ? "danger" : "neutral"
        text: !card.live ? "未知" : card.st.dataplaneRunning ? "Mihomo 运行中" : "Mihomo 未运行"
    }
    KeyValueRow {
        key: "版本"
        mono: true
        // Mihomo reports "Mihomo Meta v1.19.29 linux amd64 with go… \nUse tags: …"; the card shows v1.19.29
        value: {
            const v = card.st.dataplaneVersion || "";
            const m = v.match(/v\d+(\.\d+)+/);
            return m ? m[0] : (v.split("\n")[0] || "—");
        }
    }
    KeyValueRow {
        key: "上次应用"
        value: !card.live ? "—" : card.failed ? "失败" : "成功"
        valueColor: card.failed ? Theme.destructive : card.live ? Theme.success : Theme.textFaint
    }
    Text {
        visible: card.failed
        Layout.fillWidth: true
        text: card.st.lastApplyError
        color: Theme.destructive
        font.pixelSize: Theme.fontCaption
        wrapMode: Text.Wrap
        maximumLineCount: 3
        elide: Text.ElideRight
    }
}

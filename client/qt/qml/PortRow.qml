// A listening port with a copy button (copies 127.0.0.1:<port>)
import QtQuick
import QtQuick.Layouts

RowLayout {
    id: r
    property string label
    property int port
    property string scheme: "http"
    Layout.fillWidth: true
    spacing: 6
    opacity: port > 0 ? 1 : 0.5
    Text { text: r.label; color: Theme.mutedForeground; font.pixelSize: 12; Layout.fillWidth: true }
    Text {
        text: r.port > 0 ? "127.0.0.1:" + r.port : "未启用"
        color: Theme.foreground
        font.pixelSize: 12
        font.family: Theme.fontMono
    }
    IconButton {
        size: 24
        iconSize: 13
        path: Icons.copy
        enabled: r.port > 0
        tip: "复制 " + r.scheme + "://127.0.0.1:" + r.port
        onClicked: backend.copyText(r.scheme + "://127.0.0.1:" + r.port, r.label + "地址")
    }
}

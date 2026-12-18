// Shown across the top while hx-pxyd is unreachable: why, where we looked, and a retry
import QtQuick
import QtQuick.Layouts

Rectangle {
    visible: !backend.connected
    implicitHeight: visible ? row.implicitHeight + 16 : 0
    color: Qt.rgba(Theme.destructive.r, Theme.destructive.g, Theme.destructive.b, Theme.dark ? 0.14 : 0.08)
    Rectangle { anchors.bottom: parent.bottom; width: parent.width; height: 1; color: Qt.rgba(Theme.destructive.r, Theme.destructive.g, Theme.destructive.b, 0.3) }
    RowLayout {
        id: row
        anchors.fill: parent
        anchors.leftMargin: 20
        anchors.rightMargin: 16
        spacing: 10
        Icon { size: 16; path: Icons.error; color: Theme.destructive }
        Text {
            Layout.fillWidth: true
            text: "未连接 hx-pxyd (" + backend.settings.effectiveBaseUrl + ")" +
                  (backend.connectionError.length > 0 ? " · " + backend.connectionError : " · 正在重试…")
            color: Theme.foreground
            font.pixelSize: 12
            elide: Text.ElideRight
        }
        PillButton { text: "立即重试"; icon: Icons.refresh; size: 26; onClicked: backend.reconnect() }
    }
}

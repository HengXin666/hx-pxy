// The active profile at a glance (overview card): name, usage, expiry, last refresh
import QtQuick
import QtQuick.Layouts

ColumnLayout {
    spacing: 8
    Repeater {
        model: backend.profiles
        delegate: ColumnLayout {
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
            spacing: 6
            RowLayout {
                spacing: 8
                Text { text: name; color: Theme.foreground; font.pixelSize: 15; font.weight: Font.DemiBold; elide: Text.ElideRight; Layout.fillWidth: true }
                Badge { text: type === "remote" ? "订阅" : "本地"; tint: type === "remote" ? Theme.info : Theme.mutedForeground }
            }
            UsageBar { visible: hasUsage; Layout.fillWidth: true; fraction: usageFraction }
            RowLayout {
                visible: hasUsage
                Text { text: usageText; color: Theme.mutedForeground; font.pixelSize: 12; font.family: Theme.fontMono; Layout.fillWidth: true }
                Text { text: expireText; color: Theme.mutedForeground; font.pixelSize: 12 }
            }
            Text { text: "更新于 " + updatedText; color: Theme.textFaint; font.pixelSize: 12 }
        }
    }
    Text {
        visible: backend.profiles.count === 0
        text: "还没有配置"
        color: Theme.mutedForeground
        font.pixelSize: 13
    }
}

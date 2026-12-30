// A settings section's heading: brand icon and a bold label (设置 page, IpAuditSettings)
//   SectionTitle { text: "网络"; iconName: "wifi" }
import QtQuick
import QtQuick.Layouts
import HxUi

RowLayout {
    property string text
    property string iconName
    Layout.fillWidth: true
    Layout.topMargin: Theme.space3
    spacing: Theme.space2
    Icon { name: parent.iconName; size: 16; color: Theme.brand }
    Text { text: parent.text; color: Theme.foreground; font.pixelSize: Theme.fontBody + 1; font.weight: Font.DemiBold }
    Item { Layout.fillWidth: true }
}

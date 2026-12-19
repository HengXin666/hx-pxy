// One profile: name, active marker, source, usage bar with expiry, refresh time, last error and actions
import QtQuick
import QtQuick.Layouts
import HxUi

Card {
    id: row
    required property string profileId
    required property string name
    required property string type
    required property string url
    required property string updatedText
    required property string intervalText
    required property bool hasUsage
    required property real usageFraction
    required property string usageText
    required property string expireText
    required property string lastError
    required property bool active
    property bool editing: false
    signal editRequested()
    signal deleteRequested()

    padding: Theme.space4
    spacing: Theme.space2
    hoverable: true
    color: active ? Qt.tint(Theme.card, Qt.rgba(Theme.brand.r, Theme.brand.g, Theme.brand.b, 0.06)) : Theme.card
    border.color: active ? Qt.rgba(Theme.brand.r, Theme.brand.g, Theme.brand.b, 0.55)
                : editing || hovered ? Theme.borderStrong : Theme.border

    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.space2
        Avatar { name: row.name; size: 30; round: false }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 1
            Text {
                Layout.fillWidth: true
                text: row.name
                color: Theme.foreground
                font.pixelSize: Theme.fontBody + 1
                font.weight: Font.DemiBold
                elide: Text.ElideRight
            }
            Text {
                Layout.fillWidth: true
                text: row.type === "remote" ? row.url : "本地配置"
                color: Theme.textFaint
                font.pixelSize: Theme.fontCaption
                font.family: row.type === "remote" ? Theme.fontMono : Theme.fontSans
                elide: Text.ElideMiddle
            }
        }
        Badge { visible: row.active; text: "使用中"; tone: "success"; dot: true }
    }
    ProgressBar {
        visible: row.hasUsage
        Layout.fillWidth: true
        value: row.usageFraction
        tone: row.usageFraction > 0.9 ? "danger" : row.usageFraction > 0.75 ? "warning" : "brand"
    }
    RowLayout {
        visible: row.hasUsage || row.expireText.length > 0
        Layout.fillWidth: true
        Text { visible: row.hasUsage; text: row.usageText; color: Theme.mutedForeground; font.pixelSize: Theme.fontCaption; font.family: Theme.fontMono }
        Item { Layout.fillWidth: true }
        Text { text: row.expireText; color: Theme.mutedForeground; font.pixelSize: Theme.fontCaption }
    }
    Text {
        Layout.fillWidth: true
        text: "更新于 " + row.updatedText + (row.intervalText.length > 0 ? " · " + row.intervalText : "")
        color: Theme.textFaint
        font.pixelSize: Theme.fontCaption
        elide: Text.ElideRight
    }
    Text {
        visible: row.lastError.length > 0
        Layout.fillWidth: true
        text: row.lastError
        color: Theme.destructive
        font.pixelSize: Theme.fontCaption
        wrapMode: Text.Wrap
    }
    RowLayout {
        Layout.fillWidth: true
        Layout.topMargin: Theme.space1
        spacing: Theme.space1
        Button { visible: !row.active; size: "sm"; kind: "soft"; iconName: "check"; text: "设为当前"; onClicked: backend.setActiveProfile(row.profileId) }
        Button { size: "sm"; kind: row.editing ? "soft" : "ghost"; iconName: "code"; text: "增强"; onClicked: row.editRequested() }
        Item { Layout.fillWidth: true }
        IconButton { visible: row.type === "remote"; iconName: "refresh-cw"; size: 28; iconSize: 14; tip: "立即更新订阅"; onClicked: backend.refreshProfile(row.profileId) }
        IconButton {
            iconName: "trash-2"
            size: 28
            iconSize: 14
            kind: "danger"
            enabled: !row.active
            tip: row.active ? "正在使用, 不能删除" : "删除"
            onClicked: row.deleteRequested()
        }
    }
}

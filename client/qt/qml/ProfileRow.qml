// One profile: name, active marker, source, usage bar with expiry, refresh time, last error and actions
import QtQuick
import QtQuick.Layouts

Rectangle {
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

    implicitHeight: col.implicitHeight + 26
    radius: Theme.radiusXl
    color: Theme.card
    border.color: active ? Theme.brand : editing ? Theme.borderStrong : Theme.border
    border.width: active ? 1.5 : 1

    ColumnLayout {
        id: col
        x: 14
        y: 13
        width: parent.width - 28
        spacing: 7
        RowLayout {
            spacing: 8
            Layout.fillWidth: true
            Icon { size: 16; path: row.type === "remote" ? Icons.cloud : Icons.doc; color: row.active ? Theme.brand : Theme.mutedForeground }
            Text {
                text: row.name
                color: Theme.foreground
                font.pixelSize: 14
                font.weight: Font.DemiBold
                elide: Text.ElideRight
                Layout.fillWidth: true
            }
            Badge { visible: row.active; text: "使用中"; tint: Theme.success }
        }
        Text {
            Layout.fillWidth: true
            text: row.url
            color: Theme.textFaint
            font.pixelSize: 11
            font.family: Theme.fontMono
            elide: Text.ElideMiddle
        }
        UsageBar { visible: row.hasUsage; Layout.fillWidth: true; fraction: row.usageFraction }
        RowLayout {
            visible: row.hasUsage || row.expireText.length > 0
            Layout.fillWidth: true
            spacing: 8
            Text { visible: row.hasUsage; text: row.usageText; color: Theme.mutedForeground; font.pixelSize: 11; font.family: Theme.fontMono }
            Item { Layout.fillWidth: true }
            Text { visible: row.expireText.length > 0; text: row.expireText; color: Theme.mutedForeground; font.pixelSize: 11 }
        }
        RowLayout {
            Layout.fillWidth: true
            spacing: 6
            Text {
                text: "更新于 " + row.updatedText + (row.intervalText.length > 0 ? " · " + row.intervalText : "")
                color: Theme.textFaint
                font.pixelSize: 11
                Layout.fillWidth: true
                elide: Text.ElideRight
            }
        }
        Text {
            visible: row.lastError.length > 0
            Layout.fillWidth: true
            text: row.lastError
            color: Theme.destructive
            font.pixelSize: 11
            wrapMode: Text.Wrap
        }
        RowLayout {
            Layout.fillWidth: true
            spacing: 6
            PillButton {
                visible: !row.active
                text: "设为当前"
                kind: "tint"
                size: 28
                onClicked: backend.setActiveProfile(row.profileId)
            }
            PillButton {
                visible: row.type === "remote"
                text: "刷新"
                icon: Icons.refresh
                size: 28
                onClicked: backend.refreshProfile(row.profileId)
            }
            PillButton {
                text: "增强"
                icon: Icons.code
                size: 28
                kind: row.editing ? "tint" : "plain"
                onClicked: row.editRequested()
            }
            Item { Layout.fillWidth: true }
            IconButton {
                path: Icons.trash
                size: 28
                iconSize: 16
                tint: Theme.destructive
                enabled: !row.active
                tip: row.active ? "正在使用, 不能删除" : "删除"
                onClicked: row.deleteRequested()
            }
        }
    }
}

// One profile as a subscription card (Clash Verge Rev style): name and source, usage bar coloured by how much is
// used, expiry (amber under 7 days, red when expired), last update, and the row actions. Clicking the card
// makes it the active profile; the active card is tinted and pulses once when it becomes active.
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
    required property int expireDays
    required property string lastError
    required property bool active
    required property bool updating
    property bool editing: false
    signal editRequested()
    signal deleteRequested()

    readonly property bool hasExpiry: expireDays < 1048576 // ProfileModel::kNoExpiry
    readonly property string expiryTone: !hasExpiry ? "" : expireDays < 0 ? "danger" : expireDays < 7 ? "warning" : ""
    readonly property color brandTint: Qt.rgba(Theme.brand.r, Theme.brand.g, Theme.brand.b, 0.07)

    padding: Theme.space4
    spacing: Theme.space2
    hoverable: true
    color: active ? Qt.tint(Theme.card, brandTint) : Theme.card
    border.color: active ? Qt.rgba(Theme.brand.r, Theme.brand.g, Theme.brand.b, 0.6)
                : editing || hovered ? Theme.borderStrong : Theme.border
    Behavior on color { ColorAnimation { duration: Theme.durBase } }

    onActiveChanged: if (active && Theme.durBase > 0) pulse.restart()
    SequentialAnimation {
        id: pulse
        NumberAnimation { target: row; property: "scale"; to: 1.015; duration: Theme.durFast; easing.type: Easing.OutCubic }
        NumberAnimation { target: row; property: "scale"; to: 1; duration: Theme.durBase; easing.type: Easing.OutBack }
    }

    // the whole card is the "use this profile" target; the buttons above it take their own clicks
    MouseArea {
        parent: row
        anchors.fill: parent
        z: -1
        enabled: !row.active
        cursorShape: row.active ? Qt.ArrowCursor : Qt.PointingHandCursor
        hoverEnabled: true
        onClicked: backend.setActiveProfile(row.profileId)
        Tooltip { text: "点击改用这份订阅"; shown: parent.containsMouse && !row.active }
    }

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
                color: row.active ? Theme.brand : Theme.foreground
                font.pixelSize: Theme.fontBody + 1
                font.weight: Font.DemiBold
                elide: Text.ElideRight
                Behavior on color { ColorAnimation { duration: Theme.durBase } }
            }
            Text {
                Layout.fillWidth: true
                text: row.type === "remote" ? row.url : "本地文件"
                color: Theme.textFaint
                font.pixelSize: Theme.fontCaption
                font.family: row.type === "remote" ? Theme.fontMono : Theme.fontSans
                elide: Text.ElideMiddle
            }
        }
        Badge { visible: row.active; text: "使用中"; tone: "brand"; iconName: "check" }
    }

    ProgressBar {
        visible: row.hasUsage
        Layout.fillWidth: true
        Layout.topMargin: Theme.space1
        value: row.usageFraction
        tone: row.usageFraction >= 0.9 ? "danger" : row.usageFraction >= 0.7 ? "warning" : row.active ? "brand" : "success"
    }
    RowLayout {
        visible: row.hasUsage || row.hasExpiry
        Layout.fillWidth: true
        spacing: Theme.space2
        Text {
            visible: row.hasUsage
            text: row.usageText
            color: Theme.mutedForeground
            font.pixelSize: Theme.fontCaption
            font.family: Theme.fontMono
        }
        Text {
            visible: row.hasUsage
            text: Math.round(row.usageFraction * 100) + "%"
            color: Theme.textFaint
            font.pixelSize: Theme.fontCaption
            font.family: Theme.fontMono
        }
        Item { Layout.fillWidth: true }
        Badge {
            visible: row.hasExpiry
            iconName: row.expiryTone.length > 0 ? "triangle-alert" : "calendar"
            tone: row.expiryTone.length > 0 ? row.expiryTone : "neutral"
            text: row.expireDays < 0 ? "已过期" : row.expireDays < 7 ? row.expireDays + " 天后到期" : "剩 " + row.expireDays + " 天"
            HoverHandler { id: expHover }
            Tooltip { text: row.expireText; shown: expHover.hovered }
        }
    }
    Text {
        visible: row.lastError.length > 0
        Layout.fillWidth: true
        text: row.lastError
        color: Theme.destructive
        font.pixelSize: Theme.fontCaption
        maximumLineCount: 2
        elide: Text.ElideRight
        wrapMode: Text.Wrap
    }
    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.space1
        Icon { name: "clock"; size: 12; color: Theme.textFaint }
        Text {
            Layout.fillWidth: true
            text: row.updating ? "正在更新…" : row.updatedText + "更新"
            color: Theme.textFaint
            font.pixelSize: Theme.fontCaption
            elide: Text.ElideRight
            HoverHandler { id: updHover }
            Tooltip { text: row.intervalText.length > 0 ? row.intervalText : "不自动更新"; shown: updHover.hovered && row.type === "remote" }
        }
        IconButton {
            iconName: "code"
            size: 28
            iconSize: 14
            active: row.editing
            tip: "增强: 在这份订阅之上加自己的规则, 节点或改动, 订阅更新后保留"
            onClicked: row.editRequested()
        }
        IconButton {
            visible: row.type === "remote"
            iconName: "refresh-cw"
            size: 28
            iconSize: 14
            busy: row.updating
            tip: "立即更新订阅"
            onClicked: if (!row.updating) backend.refreshProfile(row.profileId)
        }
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

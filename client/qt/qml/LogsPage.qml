// 日志: live log lines (ring buffer in C++), level filter, search, pause and clear
import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Layouts

ColumnLayout {
    id: page
    spacing: 12
    property bool follow: true
    function levelTint(l) {
        return l === "error" ? Theme.destructive : l === "warning" ? Theme.warning : l === "debug" ? Theme.textFaint : Theme.info;
    }

    PageHeader {
        Layout.leftMargin: 24
        Layout.rightMargin: 24
        Layout.topMargin: 22
        title: "日志"
        subtitle: backend.logs.count + " 条" + (backend.logModel.paused ? " · 已暂停, 积压 " + backend.logModel.held + " 条" : " · 实时") + " · 最多保留 5000 条"
        Segmented {
            itemWidth: 58
            value: String(backend.logs.minLevel)
            options: [{ label: "全部", value: "0" }, { label: "信息", value: "1" }, { label: "警告", value: "2" }, { label: "错误", value: "3" }]
            onPicked: v => backend.logs.minLevel = parseInt(v)
        }
        FieldBox {
            icon: Icons.search
            placeholder: "搜索"
            implicitWidth: 180
            onTextChanged: backend.logs.text = text
        }
        PillButton {
            text: backend.logModel.paused ? "继续" : "暂停"
            icon: backend.logModel.paused ? Icons.play : Icons.pause
            kind: backend.logModel.paused ? "tint" : "plain"
            onClicked: backend.logModel.paused = !backend.logModel.paused
        }
        PillButton { text: "清空"; icon: Icons.clearAll; onClicked: backend.logModel.clear() }
    }

    Rectangle {
        Layout.fillWidth: true
        Layout.fillHeight: true
        Layout.leftMargin: 24
        Layout.rightMargin: 24
        Layout.bottomMargin: 24
        radius: Theme.radiusXl
        color: Theme.dark ? "#0c0d10" : Theme.card
        border.color: Theme.border
        clip: true

        ListView {
            id: list
            anchors.fill: parent
            anchors.margins: 8
            clip: true
            reuseItems: true
            boundsBehavior: Flickable.StopAtBounds
            model: backend.logs
            spacing: 3
            ScrollBar.vertical: ScrollBar {}
            // stick to the newest line unless the user scrolled up
            onCountChanged: if (page.follow && page.visible) Qt.callLater(positionViewAtEnd)
            onMovementEnded: page.follow = atYEnd
            onVisibleChanged: if (visible && page.follow) positionViewAtEnd()
            delegate: RowLayout {
                required property string timeText
                required property string level
                required property string source
                required property string message
                width: list.width - 12
                spacing: 10
                Text {
                    Layout.alignment: Qt.AlignTop
                    text: timeText
                    color: Theme.textFaint
                    font.pixelSize: 12
                    font.family: Theme.fontMono
                    lineHeightMode: Text.FixedHeight
                    lineHeight: 18
                }
                Text {
                    Layout.alignment: Qt.AlignTop
                    Layout.preferredWidth: 58
                    text: level.toUpperCase()
                    color: page.levelTint(level)
                    font.pixelSize: 12
                    font.family: Theme.fontMono
                    font.weight: Font.DemiBold
                    lineHeightMode: Text.FixedHeight
                    lineHeight: 18
                }
                Text {
                    Layout.alignment: Qt.AlignTop
                    Layout.preferredWidth: 70
                    text: source
                    color: Theme.mutedForeground
                    font.pixelSize: 12
                    font.family: Theme.fontMono
                    elide: Text.ElideRight
                    lineHeightMode: Text.FixedHeight
                    lineHeight: 18
                }
                Text {
                    Layout.fillWidth: true
                    text: message
                    color: level === "error" ? Theme.destructive : Theme.foreground
                    font.pixelSize: 12
                    font.family: Theme.fontMono
                    wrapMode: Text.WrapAnywhere
                    // fixed line box: emoji fallback glyphs would otherwise push the baseline down
                    lineHeightMode: Text.FixedHeight
                    lineHeight: 18
                }
            }
        }
        EmptyState {
            anchors.centerIn: parent
            visible: list.count === 0
            icon: Icons.article
            title: backend.connected ? "暂无日志" : "未连接"
        }
        PillButton {
            visible: !page.follow && list.count > 0
            anchors.right: parent.right
            anchors.bottom: parent.bottom
            anchors.margins: 14
            text: "回到最新"
            icon: Icons.down
            kind: "accent"
            size: 28
            onClicked: { page.follow = true; list.positionViewAtEnd(); }
        }
    }
}

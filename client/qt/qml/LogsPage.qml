// 日志: live log lines (ring buffer in C++), level chips, search, pause / resume, clear and follow-newest
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Page {
    id: page
    property bool follow: true
    readonly property var levels: [
        { text: "全部", icon: "list" },
        { text: "信息", icon: "info" },
        { text: "警告", icon: "triangle-alert" },
        { text: "错误", icon: "circle-x" }
    ]
    function levelColor(l) { return l === "error" ? Theme.destructive : l === "warning" ? Theme.warning : l === "debug" ? Theme.textFaint : Theme.info; }
    function levelTag(l) { return l === "error" ? "ERR" : l === "warning" ? "WRN" : l === "debug" ? "DBG" : "INF"; }
    function toEnd() { page.follow = true; list.positionViewAtEnd(); }

    scrollable: false
    title: "日志"
    subtitle: "代理内核的实时日志; 连不上, 规则没生效, 订阅更新失败时来这里看原因\n"
              + backend.logs.count + " 条" + (backend.logModel.paused ? " · 已暂停" + (backend.logModel.held > 0 ? ", 积压 " + backend.logModel.held : "") : " · 实时")
    actions: [
        InfoTip { anchors.verticalCenter: parent.verticalCenter; label: "了解更多"; text: "日志来自 hx-pxyd 托管的代理内核 (Mihomo)。\n上面的级别按钮只筛选显示: 选「警告」就只看警告和错误。" },
        SearchField { width: 220; size: "sm"; placeholderText: "搜索"; onTextChanged: backend.logs.text = text },
        IconButton {
            iconName: backend.logModel.paused ? "play" : "pause"
            active: backend.logModel.paused
            tip: backend.logModel.paused ? "继续" : "暂停"
            onClicked: backend.logModel.paused = !backend.logModel.paused
        },
        IconButton {
            iconName: "arrow-down"
            active: page.follow
            tip: page.follow ? "自动滚动: 开" : "自动滚动: 关"
            onClicked: page.follow ? page.follow = false : page.toEnd()
        },
        IconButton { iconName: "trash-2"; tip: "清空 (最多保留 5000 条)"; onClicked: backend.logModel.clear() }
    ]

    // level chips: each shows that level and above
    Row {
        spacing: Theme.space2
        Repeater {
            model: page.levels
            delegate: Tag {
                required property var modelData
                required property int index
                text: modelData.text
                selected: backend.logs.minLevel === index
                onClicked: backend.logs.minLevel = index
                iconName: modelData.icon
            }
        }
    }

    Card {
        Layout.fillHeight: true
        fillContent: true
        padding: Theme.space2
        Item {
            Layout.fillWidth: true
            Layout.fillHeight: true
            ListView {
                id: list
                anchors.fill: parent
                clip: true
                reuseItems: true
                boundsBehavior: Flickable.StopAtBounds
                // detached while off screen: lines keep arriving, and an attached view re-lays itself out (and asks the
                // window for a frame) on every one of them, keeping the window redrawing at full refresh rate (#123)
                model: page.visible ? backend.logs : null
                B.ScrollBar.vertical: ScrollBar {}
                // stick to the newest line unless the user scrolled up or turned following off
                onCountChanged: if (page.follow && page.visible) Qt.callLater(positionViewAtEnd)
                onMovementEnded: page.follow = atYEnd
                onVisibleChanged: if (visible && page.follow) Qt.callLater(positionViewAtEnd)
                delegate: Rectangle {
                    id: line
                    required property int index
                    required property string timeText
                    required property string level
                    required property string source
                    required property string message
                    width: list.width - 10
                    implicitHeight: msg.implicitHeight + 6
                    radius: Theme.radiusSm
                    color: hover.hovered ? Theme.hover : line.level === "error" ? Qt.rgba(Theme.destructive.r, Theme.destructive.g, Theme.destructive.b, 0.06) : "transparent"
                    HoverHandler { id: hover }
                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: Theme.space2
                        anchors.rightMargin: Theme.space2
                        spacing: Theme.space3
                        Text {
                            Layout.alignment: Qt.AlignTop
                            Layout.topMargin: 3
                            text: line.timeText
                            color: Theme.textFaint
                            font.pixelSize: Theme.fontSmall
                            font.family: Theme.fontMono
                        }
                        Text {
                            Layout.alignment: Qt.AlignTop
                            Layout.topMargin: 3
                            text: page.levelTag(line.level)
                            color: page.levelColor(line.level)
                            font.pixelSize: Theme.fontSmall
                            font.family: Theme.fontMono
                            font.weight: Font.DemiBold
                        }
                        Text {
                            Layout.alignment: Qt.AlignTop
                            Layout.topMargin: 3
                            Layout.preferredWidth: 64
                            text: line.source
                            color: Theme.mutedForeground
                            font.pixelSize: Theme.fontSmall
                            font.family: Theme.fontMono
                            elide: Text.ElideRight
                        }
                        Text {
                            id: msg
                            Layout.fillWidth: true
                            Layout.alignment: Qt.AlignTop
                            Layout.topMargin: 3
                            text: line.message
                            color: line.level === "error" ? Theme.destructive : line.level === "debug" ? Theme.mutedForeground : Theme.foreground
                            font.pixelSize: Theme.fontSmall
                            font.family: Theme.fontMono
                            wrapMode: Text.WrapAnywhere
                            // fixed line box: emoji fallback glyphs would otherwise push the baseline down
                            lineHeightMode: Text.FixedHeight
                            lineHeight: 18
                        }
                    }
                }
            }
            EmptyState {
                anchors.centerIn: parent
                visible: list.count === 0
                iconName: backend.connected ? "terminal" : "unplug"
                title: !backend.connected ? "未连接" : backend.logModel.count > 0 ? "没有匹配的日志" : "暂无日志"
                text: !backend.connected ? "" : backend.logModel.count > 0 ? "换个关键词, 或把级别调低" : "有连接或出错时会出现在这里"
            }
            Button {
                anchors.right: parent.right
                anchors.bottom: parent.bottom
                anchors.margins: Theme.space3
                opacity: !page.follow && list.count > 0 ? 1 : 0
                visible: opacity > 0
                Behavior on opacity { NumberAnimation { duration: Theme.durFast } }
                size: "sm"
                kind: "primary"
                iconName: "arrow-down"
                text: "回到最新"
                onClicked: page.toEnd()
            }
        }
    }
}

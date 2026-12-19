// 日志: live log lines (ring buffer in C++), level filter, search, pause and clear
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Page {
    id: page
    property bool follow: true
    function levelTone(l) { return l === "error" ? "danger" : l === "warning" ? "warning" : l === "debug" ? "neutral" : "info"; }

    scrollable: false
    title: "日志"
    subtitle: backend.logs.count + " 条" + (backend.logModel.paused ? " · 已暂停, 积压 " + backend.logModel.held + " 条" : " · 实时") + " · 最多保留 5000 条"
    actions: [
        SegmentedControl {
            size: "sm"
            model: ["全部", "信息", "警告", "错误"]
            currentIndex: backend.logs.minLevel
            onActivated: i => {
                backend.logs.minLevel = i;
                currentIndex = Qt.binding(() => backend.logs.minLevel);
            }
        },
        SearchField { width: 200; size: "sm"; placeholderText: "搜索日志"; onTextChanged: backend.logs.text = text },
        Button {
            size: "sm"
            kind: backend.logModel.paused ? "soft" : "secondary"
            iconName: backend.logModel.paused ? "play" : "pause"
            text: backend.logModel.paused ? "继续" : "暂停"
            onClicked: backend.logModel.paused = !backend.logModel.paused
        },
        Button { size: "sm"; kind: "ghost"; iconName: "trash-2"; text: "清空"; onClicked: backend.logModel.clear() }
    ]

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
                model: backend.logs
                B.ScrollBar.vertical: ScrollBar {}
                // stick to the newest line unless the user scrolled up
                onCountChanged: if (page.follow && page.visible) Qt.callLater(positionViewAtEnd)
                onMovementEnded: page.follow = atYEnd
                onVisibleChanged: if (visible && page.follow) positionViewAtEnd()
                delegate: Rectangle {
                    id: line
                    required property int index
                    required property string timeText
                    required property string level
                    required property string source
                    required property string message
                    width: list.width - 10
                    implicitHeight: msg.implicitHeight + 10
                    radius: Theme.radiusSm
                    color: hover.hovered ? Theme.hover : "transparent"
                    HoverHandler { id: hover }
                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: Theme.space2
                        anchors.rightMargin: Theme.space2
                        spacing: Theme.space3
                        Text {
                            Layout.alignment: Qt.AlignTop
                            Layout.topMargin: 5
                            text: line.timeText
                            color: Theme.textFaint
                            font.pixelSize: Theme.fontSmall
                            font.family: Theme.fontMono
                        }
                        Item {
                            Layout.alignment: Qt.AlignTop
                            Layout.topMargin: 4
                            implicitWidth: 64
                            implicitHeight: lv.implicitHeight
                            Badge { id: lv; text: line.level.toUpperCase(); tone: page.levelTone(line.level) }
                        }
                        Text {
                            Layout.alignment: Qt.AlignTop
                            Layout.topMargin: 5
                            Layout.preferredWidth: 72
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
                            Layout.topMargin: 5
                            text: line.message
                            color: line.level === "error" ? Theme.destructive : Theme.foreground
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
                title: backend.connected ? "暂无日志" : "未连接"
                text: backend.connected ? "hx-pxyd 与 Mihomo 的日志会实时出现在这里" : ""
            }
            Button {
                visible: !page.follow && list.count > 0
                anchors.right: parent.right
                anchors.bottom: parent.bottom
                anchors.margins: Theme.space3
                size: "sm"
                kind: "primary"
                iconName: "arrow-down"
                text: "回到最新"
                onClicked: { page.follow = true; list.positionViewAtEnd(); }
            }
        }
    }
}

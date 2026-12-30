// SiteTile: one 测试 page tile: brand mark, name, host and the result pill. Click retests; right click or the
// Menu key opens the item menu. Lifts on hover; a fresh result pops the pill once; `armed` plays the entry
// (fade + rise after entryDelay) the first time the page is shown, or at once for a tile added later.
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

B.AbstractButton {
    id: tile
    required property int index
    required property string itemId
    required property string name
    required property string url
    required property string host
    required property string brand
    required property string result
    required property string reason
    required property string detail
    required property int delay
    required property int httpStatus
    required property bool busy
    required property var testedAt
    property bool armed: false
    property int entryDelay: 0
    signal retest()
    signal menuRequested(real x, real y)

    readonly property string slug: brand !== "" ? brand : (HxBrands.brandFor(name) || HxBrands.brandFor(host))
    readonly property color mark: slug !== "" && HxBrands.has(slug) ? HxBrands.color(slug) : Theme.mutedForeground
    readonly property var reasons: ({ refused: "拒绝", dns: "DNS", tls: "TLS", proxy: "代理", closed: "断开",
                                      network: "网络", noproxy: "无代理" })
    readonly property var reasonTips: ({ refused: "连接被拒绝", dns: "域名解析失败", tls: "TLS 握手失败",
                                         proxy: "代理端口没有回应", closed: "对端关闭了连接", network: "网络错误",
                                         noproxy: "没拿到代理端口 (未连接 hx-pxyd?)", timeout: "超时, 没等到响应头" })
    readonly property string resultText: result === "ok" ? "HTTP " + httpStatus + " · " + delay + " ms"
        : result === "idle" ? "未测试" : (reasonTips[reason] || "失败") + (detail !== "" ? "\n" + detail : "")
    property real reveal: 0

    implicitHeight: 62
    implicitWidth: 220
    hoverEnabled: true
    focusPolicy: Qt.StrongFocus
    opacity: reveal
    Accessible.name: name + ", " + (busy ? "正在测试" : resultText)
    Accessible.description: "按回车重新测试, 菜单键打开操作"
    onClicked: tile.retest()
    Keys.onMenuPressed: tile.menuRequested(width - 12, height / 2)

    transform: [
        Translate { y: (1 - tile.reveal) * 10 },
        Translate {
            y: tile.hovered && !tile.pressed ? -2 : 0
            Behavior on y { NumberAnimation { duration: Theme.durFast; easing.type: Easing.OutCubic } }
        }
    ]

    function play() {
        entry.stop();
        reveal = 0;
        entry.start();
    }
    onArmedChanged: if (armed) play()
    Component.onCompleted: if (armed) play(); else reveal = 0
    SequentialAnimation {
        id: entry
        PauseAnimation { duration: Theme.reducedMotion ? 0 : tile.entryDelay }
        NumberAnimation { target: tile; property: "reveal"; to: 1; duration: Theme.durBase; easing.type: Easing.OutCubic }
    }

    // a new result (not the reset of an edited URL) pops the pill
    onTestedAtChanged: if (result !== "idle") pop.restart()
    SequentialAnimation {
        id: pop
        NumberAnimation { target: pill; property: "scale"; to: 1.14; duration: Theme.durFast; easing.type: Easing.OutCubic }
        NumberAnimation { target: pill; property: "scale"; to: 1; duration: Theme.durBase; easing.type: Easing.OutBack }
    }

    TapHandler {
        acceptedButtons: Qt.RightButton
        onTapped: (ev) => tile.menuRequested(ev.position.x, ev.position.y)
    }
    readonly property string tipText: url + "\n" + (busy ? "正在测试…" : resultText) + (busy ? "" : "\n点击重新测试")
    Tooltip { shown: tile.hovered && !latency.hovered; text: tile.tipText }

    background: Rectangle {
        radius: Theme.radiusLg
        color: tile.pressed ? Theme.pressed
             : tile.hovered ? Qt.rgba(tile.mark.r, tile.mark.g, tile.mark.b, Theme.dark ? 0.08 : 0.05) : Theme.card
        border.width: 1
        border.color: tile.hovered ? Qt.rgba(tile.mark.r, tile.mark.g, tile.mark.b, 0.45) : Theme.border
        Behavior on color { ColorAnimation { duration: Theme.durFast } }
        Behavior on border.color { ColorAnimation { duration: Theme.durFast } }
        FocusRing { shown: tile.visualFocus; radius: parent.radius + 3 }
    }

    contentItem: RowLayout {
        spacing: Theme.space3
        Rectangle {
            Layout.preferredWidth: 36
            Layout.preferredHeight: 36
            Layout.leftMargin: Theme.space3
            radius: Theme.radiusMd
            color: Qt.rgba(tile.mark.r, tile.mark.g, tile.mark.b, Theme.dark ? 0.14 : 0.1)
            BrandIcon {
                anchors.centerIn: parent
                size: 20
                brand: tile.slug
                name: tile.name
                colored: true
            }
        }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 1
            Text {
                Layout.fillWidth: true
                text: tile.name
                color: Theme.foreground
                font.pixelSize: Theme.fontBody
                font.weight: Font.DemiBold
                elide: Text.ElideRight
            }
            Text {
                Layout.fillWidth: true
                text: tile.host.replace(/^www\./, "")
                color: Theme.textFaint
                font.pixelSize: Theme.fontCaption
                elide: Text.ElideRight
            }
        }
        Item {
            id: pill
            Layout.rightMargin: Theme.space3
            implicitWidth: failBadge.visible ? failBadge.implicitWidth : latency.implicitWidth
            implicitHeight: 22
            LatencyPill {
                id: latency
                anchors.centerIn: parent
                visible: !failBadge.visible
                delay: tile.result === "ok" ? tile.delay : tile.result === "timeout" ? -1 : 0
                testing: tile.busy
                tip: tile.tipText
                onClicked: tile.retest()
            }
            Badge {
                id: failBadge
                anchors.centerIn: parent
                visible: tile.result === "fail" && !tile.busy
                text: tile.reasons[tile.reason] || "失败"
                tone: "danger"
                iconName: "circle-alert"
            }
        }
    }
}

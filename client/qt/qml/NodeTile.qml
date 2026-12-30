// One node in a group's grid: flag or product mark, name, protocol tag (+ UDP), latency pill (click = test only
// this node, spinner while it measures). A timed-out node stays quiet: grey 超时 outline and faded text, so a
// group with hundreds of dead nodes does not turn the page red (the red pill is for the group's current node,
// GroupCard). The current node carries a brand border, tint and check that ease in.
// Keyboard: Tab focus, Enter / Space select, T tests, the menu key opens the node menu. flash() pulses a ring
// (定位当前节点).
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

B.AbstractButton {
    id: tile
    property string name
    property string label: name
    property string flag: ""
    property string brand: ""
    property string type: ""
    property bool udp: false
    property int delay: 0
    property bool alive: true
    property bool testing: false
    property bool selected: false
    property bool selectable: true
    signal testRequested()
    signal menuRequested()

    readonly property bool plain: type === "direct" || type === "reject"
    readonly property bool timedOut: !plain && (!alive || delay < 0)
    function flash() { flashAnim.restart(); }

    implicitHeight: 56
    leftPadding: Theme.space2
    rightPadding: Theme.space2
    hoverEnabled: true
    focusPolicy: Qt.StrongFocus
    Accessible.name: name + (selected ? " (当前)" : "")
    Keys.onPressed: e => {
        if (e.key === Qt.Key_T && !tile.plain) { tile.testRequested(); e.accepted = true; }
        else if (e.key === Qt.Key_Menu) { tile.menuRequested(); e.accepted = true; }
    }
    scale: pressed ? 0.98 : 1
    Behavior on scale { NumberAnimation { duration: Theme.durFast; easing.type: Easing.OutCubic } }

    background: Rectangle {
        radius: Theme.radiusMd
        color: tile.selected ? Theme.brandSoft : tile.hovered ? Theme.hover : Theme.card
        border.width: tile.selected ? 1.5 : 1
        border.color: tile.selected ? Theme.brand : tile.hovered ? Theme.borderStrong : Theme.border
        Behavior on color { ColorAnimation { duration: Theme.durBase } }
        Behavior on border.color { ColorAnimation { duration: Theme.durBase } }
        // accent bar on the current node, grows in from the middle
        Rectangle {
            x: 0
            width: 3
            radius: width / 2
            anchors.verticalCenter: parent.verticalCenter
            height: tile.selected ? parent.height - 18 : 0
            color: Theme.brand
            visible: height > 0.5
            Behavior on height { NumberAnimation { duration: Theme.durBase; easing.type: Easing.BezierSpline; easing.bezierCurve: Theme.easeOut } }
        }
        Rectangle {
            id: flashRing
            anchors.fill: parent
            anchors.margins: -3
            radius: Theme.radiusMd + 3
            color: "transparent"
            border.width: 2
            border.color: Theme.brand
            opacity: 0
            SequentialAnimation {
                id: flashAnim
                loops: Theme.reducedMotion ? 1 : 2
                NumberAnimation { target: flashRing; property: "opacity"; to: 1; duration: Theme.reducedMotion ? 0 : 180 }
                NumberAnimation { target: flashRing; property: "opacity"; to: 0; duration: Theme.reducedMotion ? 900 : 380 }
            }
        }
        FocusRing { shown: tile.visualFocus; radius: Theme.radiusMd + 3 }
    }

    contentItem: RowLayout {
        spacing: Theme.space2
        // flag emoji, else the product mark, else a letter tile
        Item {
            Layout.preferredWidth: 24
            Layout.preferredHeight: 24
            opacity: tile.timedOut && !tile.selected ? 0.5 : 1
            Text {
                anchors.centerIn: parent
                visible: tile.flag !== ""
                text: tile.flag
                font.pixelSize: 19
            }
            BrandIcon {
                anchors.centerIn: parent
                visible: tile.flag === ""
                name: tile.label
                brand: tile.brand
                colored: true
                size: tile.brand !== "" ? 20 : 22
            }
        }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 3
            Text {
                Layout.fillWidth: true
                text: tile.label
                color: tile.timedOut && !tile.selected ? Theme.mutedForeground : Theme.foreground
                font.pixelSize: Theme.fontBody
                font.weight: tile.selected ? Font.DemiBold : Font.Normal
                elide: Text.ElideRight
            }
            Row {
                spacing: 4
                Rectangle {
                    width: typeText.implicitWidth + 8
                    height: 15
                    radius: height / 2
                    color: Theme.muted
                    border.color: Theme.border
                    Text {
                        id: typeText
                        anchors.centerIn: parent
                        text: tile.type
                        color: Theme.mutedForeground
                        font.pixelSize: Theme.fontCaption
                        font.family: Theme.fontMono
                    }
                }
                Text {
                    visible: tile.udp && !tile.plain
                    anchors.verticalCenter: parent.verticalCenter
                    text: "UDP"
                    color: Theme.textFaint
                    font.pixelSize: Theme.fontCaption
                    font.family: Theme.fontMono
                }
            }
        }
        Icon {
            name: "circle-check"
            size: 14
            color: Theme.brand
            opacity: tile.selected ? 1 : 0
            scale: tile.selected ? 1 : 0.4
            Layout.preferredWidth: tile.selected ? 14 : 0
            Behavior on opacity { NumberAnimation { duration: Theme.durBase } }
            Behavior on scale { NumberAnimation { duration: Theme.durBase; easing.type: Easing.BezierSpline; easing.bezierCurve: Theme.easeSpring } }
        }
        B.AbstractButton {
            id: quietPill
            visible: tile.timedOut
            implicitHeight: 18
            implicitWidth: Math.max(44, quietRow.implicitWidth + 12)
            hoverEnabled: true
            focusPolicy: Qt.NoFocus
            enabled: backend.connected
            opacity: enabled ? 1 : 0.4
            Accessible.name: "超时 · 点击重测"
            background: Rectangle {
                radius: height / 2
                color: quietPill.hovered ? Theme.hover : "transparent"
                border.width: 1
                border.color: quietPill.hovered ? Theme.borderStrong : Theme.border
                Behavior on color { ColorAnimation { duration: Theme.durFast } }
            }
            contentItem: Item {
                Row {
                    id: quietRow
                    anchors.centerIn: parent
                    spacing: 4
                    Spinner { visible: tile.testing; running: visible; size: 9; color: Theme.textFaint; anchors.verticalCenter: parent.verticalCenter }
                    Text {
                        text: "超时"
                        color: quietPill.hovered ? Theme.mutedForeground : Theme.textFaint
                        font.pixelSize: Theme.fontCaption
                    }
                }
            }
            onClicked: tile.testRequested()
            Tooltip { shown: quietPill.hovered; text: tile.testing ? "测速中…" : "超时 · 点击重测" }
        }
        LatencyPill {
            visible: !tile.plain && !tile.timedOut
            size: "sm"
            delay: tile.alive ? tile.delay : -1
            testing: tile.testing
            enabled: backend.connected
            onClicked: tile.testRequested()
        }
    }

    TapHandler {
        acceptedButtons: Qt.RightButton
        onTapped: tile.menuRequested()
    }
}

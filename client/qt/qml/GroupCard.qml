// One proxy group (Clash Verge Rev / Mihomo Party style): a header with the group's product mark (letter tile
// when no brand matches), name, Mihomo type tag, node count and current node, the current node's latency pill,
// 定位 (scroll the current node into view and flash it), test (spinner, "n/m", click again to stop), 优选 and a
// ⋯ menu; below, a NodeTile grid that opens and closes with a height animation. The header sticks to the top
// of the page while its grid scrolls under it. Expansion lives in GroupModel, so it survives refreshes; the grid
// is only built while open (and while it animates closed), and it is a GridView: a group of thousands builds only
// the tiles in view, scrolling inside a capped height.
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Card {
    id: card
    required property string name
    required property string type
    required property string now
    required property int nowDelay
    required property string nowDelayText
    required property var nodes
    required property int nodeCount
    required property bool selectable
    required property bool testing
    required property bool expanded
    required property string progress   // "3/18" while a group test runs
    required property int aliveCount
    required property bool userHidden
    required property string roleText   // what the group is used for (route_summary.h)
    required property bool onChain      // on the path unmatched traffic takes now
    property var nodeMenu: null
    property var groupMenu: null
    property var flick: null            // the page, for the sticky header and 定位

    readonly property var kinds: ({ "select": ["Selector", "手动选择"], "url-test": ["URLTest", "自动选最快"],
                                    "fallback": ["Fallback", "故障转移: 用第一个可用的"],
                                    "load-balance": ["LoadBalance", "负载均衡"], "relay": ["Relay", "链式代理"] })
    readonly property var kind: kinds[type] || [type, type]
    // the grid stays built while it animates closed
    property bool gridAlive: expanded
    onExpandedChanged: if (expanded) gridAlive = true; else closeTimer.restart()
    Timer { id: closeTimer; interval: Theme.durBase + 20; onTriggered: card.gridAlive = card.expanded }

    function testNode(n) {
        if (backend.prefs.latencyMode === "real") backend.testNodeReal(n); else backend.testNode(n);
    }
    // 定位当前节点: open the group, bring the current tile to the middle of the page, flash it
    function locate() {
        if (!card.expanded) {
            backend.groups.setExpanded(card.name, true);
            locateTimer.restart();
            return;
        }
        const g = gridLoader.item ? gridLoader.item.tileFor(card.now) : null;
        if (!g || !card.flick) return;
        const p = g.mapToItem(card.flick.contentItem, 0, 0);
        const target = Math.max(0, Math.min(p.y - card.flick.height / 2 + g.height / 2,
                                            card.flick.contentHeight - card.flick.height));
        scrollAnim.to = target;
        scrollAnim.restart();
        g.flash();
    }
    Timer { id: locateTimer; interval: Theme.durBase + 60; onTriggered: card.locate() }
    NumberAnimation {
        id: scrollAnim
        target: card.flick
        property: "contentY"
        duration: Theme.durSlow
        easing.type: Easing.OutCubic
    }

    // sticky header: how far the header slides down to stay at the top of the viewport
    property real stick: 0
    function updateStick() {
        if (!card.flick || !card.expanded) { stick = 0; return; }
        const top = card.mapToItem(card.flick.contentItem, 0, 0).y + card.padding;
        const max = Math.max(0, card.height - 2 * card.padding - header.height);
        stick = Math.max(0, Math.min(card.flick.contentY - top, max));
    }
    Connections {
        target: card.expanded ? card.flick : null
        function onContentYChanged() { card.updateStick(); }
    }
    onHeightChanged: updateStick()

    padding: Theme.space2
    spacing: 0
    opacity: userHidden ? 0.6 : 1
    z: stick > 0 ? 2 : 0

    Rectangle {
        id: header
        Layout.fillWidth: true
        implicitHeight: 52
        z: 2
        radius: Theme.radiusMd
        color: card.stick > 0 ? Theme.card : headHover.hovered ? Theme.hover : "transparent"
        transform: Translate { y: card.stick }
        Behavior on color { ColorAnimation { duration: Theme.durFast } }
        Rectangle {
            visible: card.stick > 0
            anchors.top: parent.bottom
            width: parent.width
            height: 1
            color: Theme.border
        }
        HoverHandler { id: headHover }
        TapHandler { onTapped: backend.groups.setExpanded(card.name, !card.expanded) }
        Keys.onPressed: e => {
            if (e.key === Qt.Key_Space || e.key === Qt.Key_Return || e.key === Qt.Key_Enter) {
                backend.groups.setExpanded(card.name, !card.expanded);
                e.accepted = true;
            }
        }
        activeFocusOnTab: true
        Accessible.role: Accessible.Button
        Accessible.name: card.name
        FocusRing { shown: header.activeFocus; radius: Theme.radiusMd + 3 }

        RowLayout {
            anchors.fill: parent
            anchors.leftMargin: Theme.space2
            anchors.rightMargin: Theme.space2
            spacing: Theme.space3
            Rectangle {
                Layout.preferredWidth: 34
                Layout.preferredHeight: 34
                radius: Theme.radiusMd
                color: Theme.muted
                BrandIcon { id: icon; anchors.centerIn: parent; name: card.name; colored: true; size: icon.matched ? 20 : 34 }
            }
            ColumnLayout {
                Layout.fillWidth: true
                spacing: 2
                RowLayout {
                    spacing: Theme.space2
                    Text {
                        Layout.maximumWidth: header.width * 0.4
                        text: card.name
                        color: Theme.foreground
                        font.pixelSize: Theme.fontBody + 1
                        font.weight: Font.DemiBold
                        elide: Text.ElideRight
                    }
                    Rectangle {
                        implicitWidth: kindText.implicitWidth + 10
                        implicitHeight: 17
                        radius: height / 2
                        color: Theme.muted
                        border.color: Theme.border
                        Text {
                            id: kindText
                            anchors.centerIn: parent
                            text: card.kind[0]
                            color: Theme.mutedForeground
                            font.pixelSize: Theme.fontCaption
                            font.family: Theme.fontMono
                        }
                        HoverHandler { id: kindHover }
                        Tooltip { shown: kindHover.hovered; text: card.kind[1] }
                    }
                    Badge { visible: card.userHidden; text: "已隐藏"; iconName: "eye-off" }
                    Badge { visible: card.onChain; text: "当前出口链"; iconName: "route"; tone: "brand" }
                    Text {
                        visible: card.roleText.length > 0
                        Layout.maximumWidth: header.width * 0.35
                        text: card.roleText
                        color: card.onChain ? Theme.foreground : Theme.mutedForeground
                        font.pixelSize: Theme.fontCaption
                        elide: Text.ElideRight
                    }
                }
                Text {
                    Layout.fillWidth: true
                    text: "共 " + card.nodeCount + " 个 · 可用 " + card.aliveCount + " 个"
                          + (card.now.length > 0 ? "  ›  " + card.now : "")
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontCaption
                    elide: Text.ElideRight
                }
            }
            Text {
                visible: card.progress.length > 0
                text: card.progress
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontCaption
                font.family: Theme.fontMono
            }
            LatencyPill {
                visible: card.now.length > 0 && card.nowDelayText.length > 0
                size: "sm"
                delay: card.nowDelayText === "超时" ? -1 : card.nowDelayText === "-" ? 0 : card.nowDelay
                tip: "当前节点 " + card.now + " · 点击测速"
                enabled: backend.connected
                onClicked: card.testNode(card.now)
            }
            IconButton {
                visible: card.now.length > 0
                iconName: "circle-dot"
                size: 28
                iconSize: 15
                tip: "定位当前节点"
                onClicked: card.locate()
            }
            IconButton {
                iconName: backend.prefs.latencyMode === "real" ? "timer" : "zap"
                size: 28
                iconSize: 15
                busy: card.testing
                tip: card.testing ? "测速中 " + card.progress + " · 点击停止"
                     : (backend.prefs.latencyMode === "real" ? "逐个测真延迟" : "测延迟") + ": 显示的 " + (card.nodes ? card.nodes.testableCount : 0) + " 个"
                enabled: backend.connected
                onClicked: card.testing ? backend.cancelGroupTest(card.name) : backend.testGroupLatency(card.name)
            }
            IconButton {
                visible: card.selectable
                iconName: "trophy"
                size: 28
                iconSize: 15
                tip: "优选: 测显示的 " + (card.nodes ? card.nodes.testableCount : 0) + " 个并选最快"
                enabled: backend.connected && !card.testing
                onClicked: backend.bestGroup(card.name)
            }
            IconButton {
                visible: card.name !== "GLOBAL"
                iconName: "ellipsis-vertical"
                size: 28
                iconSize: 15
                tip: "更多"
                enabled: backend.connected
                onClicked: if (card.groupMenu) card.groupMenu.openFor(card.name, card.userHidden, this)
            }
            Icon {
                name: "chevron-down"
                size: 16
                color: Theme.mutedForeground
                rotation: card.expanded ? 180 : 0
                Behavior on rotation { NumberAnimation { duration: Theme.durBase; easing.type: Easing.BezierSpline; easing.bezierCurve: Theme.easeOut } }
            }
        }
    }

    // the grid, revealed by height
    Item {
        id: clipper
        Layout.fillWidth: true
        implicitHeight: card.expanded && gridLoader.item ? gridLoader.item.implicitHeight + Theme.space2 : 0
        visible: implicitHeight > 0.5
        clip: true
        opacity: card.expanded ? 1 : 0
        Behavior on implicitHeight { NumberAnimation { duration: Theme.durBase; easing.type: Easing.BezierSpline; easing.bezierCurve: Theme.easeOut } }
        Behavior on opacity { NumberAnimation { duration: Theme.durFast } }
        Loader {
            id: gridLoader
            y: Theme.space2
            width: parent.width
            active: card.gridAlive
            sourceComponent: ColumnLayout {
                spacing: 0
                // the tile of member `n`, scrolled into the grid's own view first (only tiles in view exist)
                function tileFor(n) {
                    const row = card.nodes ? card.nodes.rowOf(n) : -1;
                    if (row < 0) return null;
                    grid.positionViewAtIndex(row, GridView.Center);
                    return grid.itemAtIndex(row);
                }
                // A GridView builds only the tiles in view: a group of thousands costs a screenful of tiles. Up to
                // kMaxRows rows the grid is as tall as its content and the page scrolls it; past that it keeps that
                // height and scrolls inside. Fixed cells: a delay changing on one tile never relayouts the grid.
                GridView {
                    id: grid
                    readonly property int kMaxRows: 8
                    readonly property real avail: card.width - 2 * card.padding - 2 * Theme.space1
                    readonly property int columns: Math.max(1, Math.floor((avail + Theme.space2) / (220 + Theme.space2)))
                    readonly property int rows: Math.ceil(count / columns)
                    Layout.fillWidth: true
                    Layout.leftMargin: Theme.space1
                    Layout.rightMargin: Theme.space1
                    implicitHeight: Math.min(rows, kMaxRows) * cellHeight
                    cellWidth: avail / columns
                    cellHeight: 56 + Theme.space2
                    clip: rows > kMaxRows
                    interactive: rows > kMaxRows
                    boundsBehavior: Flickable.StopAtBounds
                    reuseItems: true
                    model: card.nodes
                    B.ScrollBar.vertical: ScrollBar {}
                    move: Transition {
                        NumberAnimation { properties: "x,y"; duration: Theme.durBase; easing.type: Easing.OutCubic }
                    }
                    displaced: Transition {
                        NumberAnimation { properties: "x,y"; duration: Theme.durBase; easing.type: Easing.OutCubic }
                    }
                    delegate: Item {
                        required property var model // `selected` / `testing` would shadow the tile's own
                        width: grid.cellWidth
                        height: grid.cellHeight
                        function flash() { tile.flash(); }
                        NodeTile {
                            id: tile
                            width: parent.width - Theme.space2
                            name: model.name
                            label: model.label
                            flag: model.flag
                            brand: model.brand
                            source: model.source
                            type: model.type
                            udp: model.udp
                            delay: model.delay
                            alive: model.alive
                            testing: model.testing
                            selected: model.selected
                            selectable: card.selectable
                            onClicked: if (card.selectable && !model.selected) backend.selectNode(card.name, model.name)
                            onTestRequested: card.testNode(model.name)
                            onMenuRequested: if (card.nodeMenu) card.nodeMenu.openFor(card.name, model.name, card.selectable && !model.selected)
                        }
                    }
                }
                Text {
                    visible: card.nodes && card.nodes.count === 0
                    Layout.alignment: Qt.AlignHCenter
                    Layout.topMargin: Theme.space2
                    Layout.bottomMargin: Theme.space3
                    text: "没有匹配的节点"
                    color: Theme.textFaint
                    font.pixelSize: Theme.fontSmall
                }
            }
        }
    }
}

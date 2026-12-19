// 概览 · 当前节点: one manual group (the first by default, another from the group menu) and what it uses now,
// with its latency pill (click to retest), a node menu to switch in place, and a jump to 代理.
import QtQuick
import QtQuick.Layouts
import HxUi

Card {
    id: card
    signal openProxies()
    property string groupName: ""          // picked from the menu; "" = the first manual group
    property bool testing: false
    property bool nodeMenuActive: false
    readonly property var g: groupRep.count > 0 ? groupRep.pick(groupName, groupRep.count) : null
    readonly property string now: g ? g.now : ""

    // a test ends when the result arrives (or gives up after the test timeout)
    onNowChanged: testing = false
    Connections { target: card.g; ignoreUnknownSignals: true; function onNowDelayChanged() { card.testing = false; } }
    Timer { running: card.testing; interval: 12000; onTriggered: card.testing = false }

    title: "当前节点"
    actions: [
        IconButton {
            iconName: "chevrons-up-down"
            tip: "换一个代理组"
            enabled: groupRep.count > 1
            onClicked: groupMenu.popup()
        },
        IconButton { iconName: "arrow-up-right"; tip: "打开代理页"; onClicked: card.openProxies() }
    ]

    // the groups as plain rows; the card reads the one it shows
    Repeater {
        id: groupRep
        model: backend.groups
        function pick(name, n) {
            let first = null;
            for (let i = 0; i < n; ++i) {
                const it = itemAt(i);
                if (!it) continue;
                if (name !== "" && it.name === name) return it;
                if (!first && it.selectable) first = it;
            }
            return first || itemAt(0);
        }
        delegate: Item {
            required property string name
            required property string type
            required property string now
            required property int nowDelay
            required property string nowDelayText
            required property bool selectable
            required property int nodeCount
            required property var nodes
            visible: false
        }
    }

    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.space3
        BrandIcon { name: card.g ? card.g.name : ""; size: 36; colored: true }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 2
            Text {
                Layout.fillWidth: true
                text: card.now || "—"
                color: Theme.foreground
                font.pixelSize: Theme.fontLarge
                font.weight: Font.DemiBold
                elide: Text.ElideRight
            }
            Text {
                Layout.fillWidth: true
                text: card.g ? card.g.name + "  ·  " + card.g.nodeCount + " 个" : "暂无代理组"
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
                elide: Text.ElideRight
            }
        }
        LatencyPill {
            visible: !!card.g && card.g.nowDelayText !== ""
            delay: !card.g ? 0 : card.g.nowDelayText === "超时" ? -1 : card.g.nowDelayText === "-" ? 0 : card.g.nowDelay
            testing: card.testing
            tip: "重新测速"
            onClicked: if (!card.testing && card.now !== "") { card.testing = true; backend.testNode(card.now); }
        }
    }

    Button {
        id: switchBtn
        Layout.fillWidth: true
        size: "sm"
        kind: "secondary"
        iconName: "chevron-down"
        text: "切换节点"
        enabled: !!card.g && card.g.selectable && backend.connected
        tip: card.g && !card.g.selectable ? "自动选择的组不能手动切换" : ""
        onClicked: { card.nodeMenuActive = true; Qt.callLater(() => nodeMenu.popup(switchBtn, 0, switchBtn.height + 4)); }
    }

    Menu {
        id: groupMenu
        Instantiator {
            model: backend.groups
            delegate: MenuItem {
                required property string name
                text: name
                iconName: card.g && card.g.name === name ? "check" : ""
                onTriggered: card.groupName = name
            }
            onObjectAdded: (i, o) => groupMenu.insertItem(i, o)
            onObjectRemoved: (i, o) => groupMenu.removeItem(o)
        }
    }
    // built only while open: a group can hold hundreds of nodes
    Menu {
        id: nodeMenu
        onClosed: card.nodeMenuActive = false
        Instantiator {
            active: card.nodeMenuActive
            model: card.g ? card.g.nodes : null
            delegate: MenuItem {
                required property string name
                required property string delayText
                required property bool selected
                text: name
                shortcut: delayText === "-" ? "" : delayText
                iconName: selected ? "check" : ""
                onTriggered: if (card.g) backend.selectNode(card.g.name, name)
            }
            onObjectAdded: (i, o) => nodeMenu.insertItem(i, o)
            onObjectRemoved: (i, o) => nodeMenu.removeItem(o)
        }
    }
}

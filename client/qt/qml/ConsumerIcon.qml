// ConsumerIcon: one user of a node or group (CLIENT_API §3.4.2 consumers). A desktop app shows its product mark
// (a tinted letter tile when there is none); an Agent, a proxy service, a LAN device or this machine show the icon
// of their kind. Hover names it. chip: a NodeBoard consumer map {kind, kindLabel, iconName, label, process, user, live}
import QtQuick
import HxUi

Item {
    id: root
    property var chip: ({})
    property int size: 18
    readonly property bool app: chip.kind === "app"

    implicitWidth: size
    implicitHeight: size
    opacity: chip.live === false ? 0.55 : 1  // used earlier in the window, not now

    BrandIcon {
        anchors.fill: parent
        visible: root.app
        size: root.size
        colored: true
        name: (root.chip.label || "") + " " + (root.chip.process || "")
    }
    Icon {
        anchors.centerIn: parent
        visible: !root.app
        name: root.chip.iconName || "house"
        size: root.size - 2
        color: root.chip.kind === "agent" ? Theme.brand : root.chip.kind === "service" ? Theme.info : Theme.mutedForeground
    }
    HoverHandler { id: hover }
    Tooltip {
        shown: hover.hovered
        text: (root.chip.label || "") + " · " + (root.chip.kindLabel || "") + (root.chip.user ? " · " + root.chip.user : "")
              + (root.chip.live === false ? " · 窗口内用过" : "")
    }
}

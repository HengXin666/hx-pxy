// ConsumerIcon: one user of a node or group (CLIENT_API §3.4.2 consumers). Anything with a product mark shows it: a
// desktop app, and an Agent or proxy service whose app is known (Claude Code through the unified entry), with a small
// badge of its kind (Agent sparkles, proxy service send). The rest show the icon of their kind (LAN device wifi, this
// machine house); an app without a mark gets a tinted letter tile. Hover names it.
// chip: a NodeBoard consumer map {kind, kindLabel, iconName, brand, label, process, user, caller, chainText, live}
import QtQuick
import HxUi

Item {
    id: root
    property var chip: ({})
    property int size: 18
    readonly property bool app: chip.kind === "app"
    // the .desktop icon when it is a known mark, else a mark named by the label or process
    readonly property string slug: {
        const b = chip.brand || "";
        if (b !== "" && HxBrands.has(b)) return b;
        const n = HxBrands.brandFor((chip.label || "") + " " + (chip.process || ""));
        return n !== "" && HxBrands.has(n) ? n : "";
    }
    readonly property bool mark: app || slug !== ""
    readonly property color kindColor: chip.kind === "agent" ? Theme.brand : chip.kind === "service" ? Theme.info : Theme.mutedForeground

    implicitWidth: size
    implicitHeight: size
    opacity: chip.live === false ? 0.55 : 1  // used earlier in the window, not now

    BrandIcon {
        anchors.fill: parent
        visible: root.mark
        size: root.size
        colored: true
        brand: root.slug
        name: (root.chip.label || "") + " " + (root.chip.process || "")
    }
    Icon {
        anchors.centerIn: parent
        visible: !root.mark
        name: root.chip.iconName || "house"
        size: root.size - 2
        color: root.kindColor
    }
    Rectangle { // kind badge on a mark that is not a plain desktop app
        visible: root.mark && !root.app && root.size >= 18
        width: Math.round(root.size * 0.58)
        height: width
        radius: width / 2
        x: root.size - width * 0.7
        y: root.size - height * 0.7
        color: Theme.card
        border.color: Theme.border
        Icon {
            anchors.centerIn: parent
            name: root.chip.iconName || "sparkles"
            size: parent.width - 4
            color: root.kindColor
        }
    }
    // the hover text: name, kind, user, who runs it, and the call chain on a second line
    readonly property string tipText: (chip.label || "") + " · " + (chip.kindLabel || "") + (chip.user ? " · " + chip.user : "")
              + (chip.caller && chip.caller !== chip.label ? " · " + chip.caller
                 : chip.process && (chip.label || "").indexOf(chip.process) < 0 ? " · " + chip.process : "")
              + (chip.live === false ? " · 窗口内用过" : "")
              + (chip.chainText ? "\n" + chip.chainText : "")
    property bool tip: true  // false when a larger parent shows tipText itself
    HoverHandler { id: hover; enabled: root.tip }
    Tooltip { shown: root.tip && hover.hovered; text: root.tipText }
}

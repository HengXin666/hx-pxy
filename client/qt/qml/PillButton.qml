// Rounded button: accent (brand, main action), danger (red), tint (soft brand), plain (outlined); optional icon
import QtQuick
import QtQuick.Layouts

Rectangle {
    id: root
    property string text
    property string icon: ""
    property string kind: "plain"       // accent | danger | tint | plain
    property int size: 32
    property string tip: ""
    property bool busy: false
    signal clicked()

    readonly property bool hot: area.containsMouse && enabled
    readonly property bool solid: kind === "accent" || kind === "danger"
    readonly property color ink: solid ? Theme.brandForeground
                               : kind === "tint" ? Theme.brand
                               : kind === "dangerSoft" ? Theme.destructive
                               : (hot ? Theme.foreground : Theme.mutedForeground)

    implicitWidth: row.implicitWidth + (size >= 32 ? 28 : 20)
    implicitHeight: size
    radius: Theme.radiusMd
    opacity: enabled ? 1 : 0.45
    color: kind === "danger" ? (area.pressed ? Qt.darker(Theme.destructive, 1.15) : Theme.destructive)
         : kind === "accent" ? (area.pressed ? Qt.darker(Theme.brand, 1.12) : hot ? Qt.lighter(Theme.brand, 1.06) : Theme.brand)
         : kind === "tint" ? (hot ? Qt.rgba(Theme.brand.r, Theme.brand.g, Theme.brand.b, 0.24) : Theme.brandSoft)
         : (area.pressed ? Theme.surface2 : hot ? Theme.surface1 : "transparent")
    border.color: kind === "plain" || kind === "dangerSoft" ? Theme.input : "transparent"
    Behavior on color { ColorAnimation { duration: Theme.durFast } }

    RowLayout {
        id: row
        anchors.centerIn: parent
        spacing: 6
        Icon {
            id: glyph
            visible: root.icon !== "" || root.busy
            size: 15
            path: root.busy ? Icons.refresh : root.icon
            color: root.ink
            RotationAnimator on rotation {
                running: root.busy
                from: 0; to: 360; duration: 900
                loops: Animation.Infinite
                onStopped: glyph.rotation = 0
            }
        }
        Text {
            visible: root.text.length > 0
            text: root.text
            color: root.ink
            font.pixelSize: root.size >= 32 ? 13 : 12
            font.weight: root.solid ? Font.DemiBold : Font.Medium
        }
    }
    MouseArea {
        id: area
        anchors.fill: parent
        hoverEnabled: true
        cursorShape: Qt.PointingHandCursor
        onClicked: if (!root.busy) root.clicked()
    }
    ToolTipLite { text: root.tip; shown: area.containsMouse && root.tip.length > 0 }
}

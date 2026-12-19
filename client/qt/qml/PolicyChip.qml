// A rule's or connection's policy as a coloured chip: DIRECT green, REJECT red, a proxy group in the brand
// colour with its product mark when the name matches one (🎥 Netflix → netflix).
//   PolicyChip { text: "DIRECT" }   PolicyChip { text: "🎥 Netflix"; brand: "netflix" }
import QtQuick
import QtQuick.Layouts
import HxUi

Rectangle {
    id: chip
    property string text
    property string brand: ""
    property bool small: true
    property real maxWidth: 180

    readonly property string upper: text.toUpperCase()
    readonly property color tone: upper === "DIRECT" ? Theme.success
        : upper.indexOf("REJECT") === 0 ? Theme.destructive : Theme.brand

    implicitHeight: small ? 20 : 24
    implicitWidth: Math.min(maxWidth, row.implicitWidth + (small ? 12 : 16))
    radius: height / 2
    color: Qt.rgba(tone.r, tone.g, tone.b, Theme.dark ? 0.16 : 0.11)
    border.width: 1
    border.color: Qt.rgba(tone.r, tone.g, tone.b, 0.3)
    Behavior on color { ColorAnimation { duration: Theme.durBase } }

    RowLayout {
        id: row
        anchors.centerIn: parent
        width: Math.min(implicitWidth, chip.width - (chip.small ? 12 : 16))
        spacing: 4
        BrandIcon {
            visible: chip.brand !== ""
            brand: chip.brand
            size: chip.small ? 12 : 14
            color: chip.tone
        }
        Text {
            Layout.fillWidth: true
            Layout.maximumWidth: chip.maxWidth - 30
            text: chip.text
            color: chip.tone
            font.pixelSize: chip.small ? Theme.fontCaption : Theme.fontSmall
            font.weight: Font.Medium
            elide: Text.ElideRight
        }
    }
}

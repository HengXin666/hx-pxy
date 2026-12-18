// Confirmation: title, one line, cancel and confirm; destructive confirms are red
import QtQuick
import QtQuick.Layouts

HxDialog {
    id: dlg
    width: 400
    property string text
    property string confirmText: "确定"
    property bool danger: false
    signal confirmed()

    Text {
        Layout.fillWidth: true
        text: dlg.text
        color: Theme.mutedForeground
        font.pixelSize: 13
        wrapMode: Text.Wrap
    }
    footer: [
        Item { Layout.fillWidth: true },
        PillButton { text: "取消"; onClicked: dlg.close() },
        PillButton { text: dlg.confirmText; kind: dlg.danger ? "danger" : "accent"; onClicked: { dlg.close(); dlg.confirmed(); } }
    ]
}

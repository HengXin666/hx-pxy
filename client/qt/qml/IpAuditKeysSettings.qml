// 设置 > 纯净度数据源密钥 (docs/CLIENT_API.md §3.12, docs/IP_QUALITY.md): the keyed IP-audit sources, each with
// whether hx-pxyd holds a key. Write-only: a key is typed, sent and cleared from the field; hx-pxyd never returns it.
// Hidden against a hx-pxyd without /ip-audit/keys.
//   IpAuditKeysSettings {}
import QtQuick
import QtQuick.Layouts
import HxUi
import HxPxy.Backend

ColumnLayout {
    id: root
    readonly property QtObject daemon: backend
    Layout.fillWidth: true
    spacing: Theme.space2

    IpAuditKeys {
        id: keys
        backend: root.daemon
        onSaved: text => win.toast(text, "success")
    }
    Connections {
        target: root.daemon
        function onConnectedChanged() { if (root.daemon.connected) keys.load(); }
    }

    SectionTitle { text: "纯净度数据源密钥"; iconName: "key"; visible: keys.loaded }
    Card {
        visible: keys.loaded
        spacing: Theme.space3
        Text {
            Layout.fillWidth: true
            text: "可选: 填了密钥的来源才参与 IP 验货; 密钥只存在 hx-pxyd, 保存后这里只显示 已设"
            color: Theme.mutedForeground
            font.pixelSize: Theme.fontSmall
            wrapMode: Text.Wrap
        }
        Repeater {
            model: keys.sources
            delegate: SettingRow {
                id: src
                required property var modelData
                required property int index
                divider: index > 0
                title: modelData.label
                text: modelData.hint
                Badge { text: src.modelData.set ? "已设" : "未设"; tone: src.modelData.set ? "success" : "neutral" }
                TextField {
                    id: keyField
                    implicitWidth: 200
                    size: "sm"
                    echoMode: TextInput.Password
                    placeholderText: src.modelData.set ? "输入新密钥替换" : "粘贴密钥"
                    enabled: root.daemon.connected && !keys.busy
                    onAccepted: saveBtn.clicked()
                }
                Button {
                    id: saveBtn
                    size: "sm"
                    kind: "secondary"
                    text: "保存"
                    enabled: root.daemon.connected && !keys.busy && keyField.text.trim().length > 0
                    onClicked: { keys.setKey(src.modelData.id, keyField.text); keyField.text = ""; }
                }
                IconButton {
                    size: 28
                    iconSize: 14
                    iconName: "trash"
                    kind: "danger"
                    visible: src.modelData.set
                    enabled: root.daemon.connected && !keys.busy
                    tip: "删除这个密钥"
                    onClicked: keys.clearKey(src.modelData.id)
                }
            }
        }
        Text {
            Layout.fillWidth: true
            visible: keys.error.length > 0
            text: keys.error
            color: Theme.destructive
            font.pixelSize: Theme.fontSmall
            wrapMode: Text.Wrap
        }
    }
}

// Add a profile: a remote subscription (URL + refresh interval) or a local Clash YAML
import QtQuick
import QtQuick.Layouts

HxDialog {
    id: dlg
    title: "添加配置"
    width: 520
    property string kind: "remote"
    property string error: ""
    property bool busy: false
    function openAs(k) {
        kind = k;
        error = "";
        busy = false;
        nameField.text = "";
        urlField.text = "";
        intervalField.text = "1440";
        content.text = "";
        open();
    }
    Connections {
        target: backend
        function onProfileAdded(ok, error) {
            if (!dlg.opened) return;
            dlg.busy = false;
            if (ok) dlg.close(); else dlg.error = error;
        }
    }

    Segmented {
        itemWidth: 96
        value: dlg.kind
        options: [{ label: "远程订阅", value: "remote" }, { label: "本地配置", value: "local" }]
        onPicked: v => dlg.kind = v
    }
    Text { text: "名称"; color: Theme.mutedForeground; font.pixelSize: 12 }
    FieldBox { id: nameField; Layout.fillWidth: true; placeholder: dlg.kind === "remote" ? "例如 良心云" : "例如 本地测试" }
    Text { visible: dlg.kind === "remote"; text: "订阅地址"; color: Theme.mutedForeground; font.pixelSize: 12 }
    FieldBox { id: urlField; visible: dlg.kind === "remote"; Layout.fillWidth: true; mono: true; placeholder: "https://…" }
    RowLayout {
        visible: dlg.kind === "remote"
        spacing: 8
        Text { text: "自动更新间隔"; color: Theme.mutedForeground; font.pixelSize: 12 }
        FieldBox { id: intervalField; implicitWidth: 90; mono: true; text: "1440"; field.validator: IntValidator { bottom: 0; top: 100000 } }
        Text { text: "分钟 (0 = 不自动更新)"; color: Theme.textFaint; font.pixelSize: 12 }
    }
    Text { visible: dlg.kind === "local"; text: "配置内容 (Clash / Mihomo YAML)"; color: Theme.mutedForeground; font.pixelSize: 12 }
    CodeEditor { id: content; visible: dlg.kind === "local"; Layout.fillWidth: true; Layout.preferredHeight: 220 }
    Text {
        visible: dlg.error.length > 0
        Layout.fillWidth: true
        text: dlg.error
        color: Theme.destructive
        font.pixelSize: 12
        wrapMode: Text.Wrap
    }
    footer: [
        Item { Layout.fillWidth: true },
        PillButton { text: "取消"; onClicked: dlg.close() },
        PillButton {
            text: "添加"
            kind: "accent"
            busy: dlg.busy
            enabled: nameField.text.trim().length > 0 && (dlg.kind === "local" || urlField.text.trim().length > 0)
            onClicked: {
                dlg.busy = true;
                dlg.error = "";
                if (dlg.kind === "remote")
                    backend.addRemoteProfile(nameField.text.trim(), urlField.text.trim(), parseInt(intervalField.text) || 0);
                else
                    backend.addLocalProfile(nameField.text.trim(), content.text);
            }
        }
    ]
}

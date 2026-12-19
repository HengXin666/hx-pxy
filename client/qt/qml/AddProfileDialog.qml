// Add a profile: a remote subscription (URL + refresh interval) or a local Clash YAML
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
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
    // a subscription link dropped on the 配置 page
    function openWithUrl(u) {
        openAs("remote");
        urlField.text = u;
        try { nameField.text = new URL(u).hostname.replace(/^www\./, ""); } catch (e) {}
    }
    function submit() {
        busy = true;
        error = "";
        if (kind === "remote")
            backend.addRemoteProfile(nameField.text.trim(), urlField.text.trim(), parseInt(intervalField.text) || 0);
        else
            backend.addLocalProfile(nameField.text.trim(), content.text);
    }
    Connections {
        target: backend
        function onProfileAdded(ok, error) {
            if (!dlg.opened) return;
            dlg.busy = false;
            if (ok) dlg.close(); else dlg.error = error;
        }
    }

    title: "添加配置"
    text: dlg.kind === "remote" ? "自己的改动放进增强层, 更新订阅不会覆盖" : "Clash / Mihomo YAML"
    iconName: dlg.kind === "remote" ? "cloud" : "file-text"
    dialogWidth: 540

    SegmentedControl {
        size: "sm"
        model: [{ text: "远程订阅", icon: "cloud" }, { text: "本地配置", icon: "file-text" }]
        currentIndex: dlg.kind === "remote" ? 0 : 1
        onActivated: i => {
            dlg.kind = i === 0 ? "remote" : "local";
            currentIndex = Qt.binding(() => dlg.kind === "remote" ? 0 : 1);
        }
    }
    Text { text: "名称"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    TextField { id: nameField; Layout.fillWidth: true; placeholderText: dlg.kind === "remote" ? "例如 良心云" : "例如 本地测试" }
    Text { visible: dlg.kind === "remote"; text: "订阅地址"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    TextField { id: urlField; visible: dlg.kind === "remote"; Layout.fillWidth: true; iconName: "link"; font.family: Theme.fontMono; placeholderText: "https://…" }
    RowLayout {
        visible: dlg.kind === "remote"
        spacing: Theme.space2
        Text { text: "自动更新间隔"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        TextField { id: intervalField; implicitWidth: 90; font.family: Theme.fontMono; text: "1440"; validator: IntValidator { bottom: 0; top: 100000 } }
        Text { text: "分钟"; color: Theme.textFaint; font.pixelSize: Theme.fontSmall }
        InfoTip { text: "0 = 不自动更新; 1440 = 每天" }
    }
    CodeEditor { id: content; visible: dlg.kind === "local"; Layout.fillWidth: true; Layout.preferredHeight: 220; placeholderText: "mixed-port: 7890\nproxies: …" }
    Banner { Layout.fillWidth: true; shown: dlg.error.length > 0; tone: "error"; text: dlg.error }

    buttons: [
        Button { text: "取消"; kind: "ghost"; onClicked: dlg.close() },
        Button {
            text: "添加"
            kind: "primary"
            loading: dlg.busy
            enabled: !dlg.busy && nameField.text.trim().length > 0 && (dlg.kind === "local" || urlField.text.trim().length > 0)
            onClicked: dlg.submit()
        }
    ]
}

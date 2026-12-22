// New / edit SSH port forward (端口映射 page): ssh target, local port, remote host and port, optional key, name and
// note. The daemon runs `ssh -N -L <本机>:<远端>` with the user's ~/.ssh/config and agent; clientForwards.save
// answers with saved(ok, error), shown inline.
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    property string forwardId: ""
    property string error: ""
    property bool busy: false
    readonly property var form: ({ name: nameField.text, target: targetField.text, identity: identityField.text,
                                   localHost: localHostField.text, localPort: localPortField.text,
                                   remoteHost: remoteHostField.text, remotePort: remotePortField.text, note: noteField.text })
    readonly property string preview: (localHostField.text.trim() || "127.0.0.1") + ":" + (localPortField.text.trim() || "端口")
                                      + "  →  经 " + (targetField.text.trim() || "SSH 目标") + "  →  "
                                      + (remoteHostField.text.trim() || "127.0.0.1") + ":" + (remotePortField.text.trim() || "端口")
    function openFor(id) {
        forwardId = id;
        error = "";
        busy = false;
        const f = id.length > 0 ? clientForwards.formOf(id) : {};
        nameField.text = f.name || "";
        targetField.text = f.target || "";
        identityField.text = f.identity || "";
        localHostField.text = f.localHost && f.localHost !== "127.0.0.1" ? f.localHost : "";
        localPortField.text = f.localPort || "";
        remoteHostField.text = f.remoteHost && f.remoteHost !== "127.0.0.1" ? f.remoteHost : "";
        remotePortField.text = f.remotePort || "";
        noteField.text = f.note || "";
        open();
    }
    // screenshot mode: a new forward as a user would fill it
    function demoFill() {
        openFor("");
        nameField.text = "开发机 8787";
        targetField.text = "loli@192.0.2.10";
        localPortField.text = "18787";
        remotePortField.text = "8787";
    }
    function submit() {
        const e = clientForwards.formError(form);
        if (e.length > 0) { error = e; return; }
        busy = true;
        error = "";
        clientForwards.save(forwardId, form);
    }
    Connections {
        target: clientForwards
        function onSaved(ok, error) {
            if (!dlg.opened) return;
            dlg.busy = false;
            if (ok) dlg.close(); else dlg.error = error;
        }
    }

    component Label: Text { color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }

    title: forwardId.length > 0 ? "编辑端口映射" : "新建端口映射"
    text: "hx-pxyd 用系统的 ssh 运行 ssh -N -L, 读你的 ~/.ssh/config, known_hosts 与 ssh-agent; 断线自动重连"
    iconName: "link"
    dialogWidth: 580

    Label { text: "SSH 目标" }
    TextField { id: targetField; Layout.fillWidth: true; font.family: Theme.fontMono; placeholderText: "user@host, user@host:2222 或 ~/.ssh/config 里的别名" }
    GridLayout {
        Layout.fillWidth: true
        columns: 4
        columnSpacing: Theme.space2
        rowSpacing: Theme.space2
        Label { text: "本机端口" }
        TextField { id: localPortField; Layout.fillWidth: true; font.family: Theme.fontMono; placeholderText: "18787"; validator: IntValidator { bottom: 1; top: 65535 } }
        Label { text: "本机地址" }
        TextField { id: localHostField; Layout.fillWidth: true; font.family: Theme.fontMono; placeholderText: "127.0.0.1 (只能是环回)" }
        Label { text: "远端端口" }
        TextField { id: remotePortField; Layout.fillWidth: true; font.family: Theme.fontMono; placeholderText: "8787"; validator: IntValidator { bottom: 1; top: 65535 } }
        Label { text: "远端主机" }
        TextField { id: remoteHostField; Layout.fillWidth: true; font.family: Theme.fontMono; placeholderText: "127.0.0.1 (目标机器自己)" }
    }
    Text {
        Layout.fillWidth: true
        text: dlg.preview
        elide: Text.ElideMiddle
        color: Theme.info
        font.family: Theme.fontMono
        font.pixelSize: Theme.fontSmall
    }
    Label { text: "名称 (可选)" }
    TextField { id: nameField; Layout.fillWidth: true; placeholderText: "留空则用 主机:远端端口" }
    Label { text: "私钥 (可选)" }
    TextField { id: identityField; Layout.fillWidth: true; font.family: Theme.fontMono; placeholderText: "~/.ssh/id_ed25519; 留空用 ssh 配置与 agent" }
    Label { text: "备注 (可选)" }
    TextField { id: noteField; Layout.fillWidth: true }
    Banner { Layout.fillWidth: true; shown: dlg.error.length > 0; tone: "error"; text: dlg.error }

    buttons: [
        Button { text: "取消"; kind: "ghost"; onClicked: dlg.close() },
        Button {
            text: dlg.forwardId.length > 0 ? "保存" : "添加"
            kind: "primary"
            loading: dlg.busy
            enabled: !dlg.busy && targetField.text.trim().length > 0 && localPortField.text.length > 0 && remotePortField.text.length > 0
            onClicked: dlg.submit()
        }
    ]
}

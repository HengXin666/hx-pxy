// Register a remote hx-pxyd (服务器 page): HTTPS with an API key, or an SSH tunnel the local daemon opens with the
// system ssh (the user's ~/.ssh/config and agent). The key goes to the daemon in the request and is not kept here.
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    property string kind: "https"
    property string error: ""
    property bool busy: false
    readonly property var form: ({ name: nameField.text, transport: dlg.kind, url: urlField.text, apiKey: keyField.text,
                                   host: hostField.text, port: portField.text, user: userField.text,
                                   identityFile: identityField.text, remotePort: remotePortField.text })
    function openAs(k) {
        kind = k;
        error = "";
        busy = false;
        for (const f of [nameField, urlField, keyField, hostField, portField, userField, identityField, remotePortField]) f.text = "";
        open();
    }
    // screenshot mode: an ssh form as a user would fill it (no key)
    function demoFill() {
        openAs("ssh");
        nameField.text = "法兰克福";
        hostField.text = "fra";
        userField.text = "hx";
        identityField.text = "~/.ssh/id_ed25519";
    }
    function submit() {
        busy = true;
        error = "";
        serverRemotes.add(form);
        keyField.text = "";  // the daemon has it now; the dialog does not hold on to it
    }
    Connections {
        target: serverRemotes
        function onAdded(ok, error) {
            if (!dlg.opened) return;
            dlg.busy = false;
            if (ok) dlg.close(); else dlg.error = error;
        }
    }

    title: "添加服务器"
    text: dlg.kind === "https" ? "服务器上的 hx-pxyd 经 HTTPS 可达; API Key 在它的 Web 控制台 → 登录 → API Key 新建"
                               : "本机守护进程用系统的 ssh 打开隧道, 读你的 ~/.ssh/config 与 ssh-agent, 不需要在服务器上开公网端口"
    iconName: dlg.kind === "https" ? "globe" : "terminal"
    dialogWidth: 560

    SegmentedControl {
        size: "sm"
        model: [{ text: "HTTPS + API Key", icon: "globe" }, { text: "SSH 隧道", icon: "terminal" }]
        currentIndex: dlg.kind === "https" ? 0 : 1
        onActivated: i => {
            dlg.kind = i === 0 ? "https" : "ssh";
            currentIndex = Qt.binding(() => dlg.kind === "https" ? 0 : 1);
        }
    }
    Text { text: "名称"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    TextField { id: nameField; Layout.fillWidth: true; placeholderText: "东京 VPS" }
    Text { visible: dlg.kind === "https"; text: "地址"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    TextField { id: urlField; visible: dlg.kind === "https"; Layout.fillWidth: true; font.family: Theme.fontMono; placeholderText: "https://pxy.example.com" }
    GridLayout {
        visible: dlg.kind === "ssh"
        Layout.fillWidth: true
        columns: 4
        columnSpacing: Theme.space2
        rowSpacing: Theme.space2
        Text { text: "主机"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        TextField { id: hostField; Layout.fillWidth: true; font.family: Theme.fontMono; placeholderText: "主机名或 ~/.ssh/config 里的别名" }
        Text { text: "端口"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        TextField { id: portField; implicitWidth: 80; font.family: Theme.fontMono; placeholderText: "22"; validator: IntValidator { bottom: 1; top: 65535 } }
        Text { text: "用户"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        TextField { id: userField; Layout.fillWidth: true; font.family: Theme.fontMono; placeholderText: "按 ssh 配置" }
        Text { text: "远程端口"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        TextField { id: remotePortField; implicitWidth: 80; font.family: Theme.fontMono; placeholderText: "19090"; validator: IntValidator { bottom: 1; top: 65535 } }
        Text { text: "私钥"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        TextField { id: identityField; Layout.fillWidth: true; Layout.columnSpan: 3; font.family: Theme.fontMono; placeholderText: "~/.ssh/id_ed25519 (可选, 默认用 agent)" }
    }
    Text { text: dlg.kind === "https" ? "API Key" : "API Key (可选; 远程设了管理员时需要)"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    TextField { id: keyField; Layout.fillWidth: true; font.family: Theme.fontMono; echoMode: TextInput.Password; placeholderText: "hxk_…" }
    Text {
        Layout.fillWidth: true
        wrapMode: Text.Wrap
        text: "API Key 由本机守护进程用主密钥加密保存, 之后只显示掩码; 不写进界面的设置文件"
        color: Theme.textFaint
        font.pixelSize: Theme.fontCaption
    }
    Banner { Layout.fillWidth: true; shown: dlg.error.length > 0; tone: "error"; text: dlg.error }

    buttons: [
        Button { text: "取消"; kind: "ghost"; onClicked: dlg.close() },
        Button {
            text: "添加并测试"
            kind: "primary"
            loading: dlg.busy
            enabled: !dlg.busy && nameField.text.trim().length > 0
                     && (dlg.kind === "https" ? urlField.text.trim().length > 0 : hostField.text.trim().length > 0)
            onClicked: dlg.submit()
        }
    ]
}

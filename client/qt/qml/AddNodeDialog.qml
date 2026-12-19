// Add nodes to the daemon's own pool (节点 page): paste share links / Clash YAML, or fill an SSH server that
// becomes a Mihomo `type: ssh` proxy. Each add is one inline source the daemon refreshes like a subscription.
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    property string kind: "links"
    property string error: ""
    property bool busy: false
    function openAs(k) {
        kind = k;
        error = "";
        busy = false;
        for (const f of [nameField, linksField, hostField, portField, userField, passField, keyField]) f.text = "";
        open();
    }
    function submit() {
        busy = true;
        error = "";
        if (kind === "links")
            serverNodes.addLinks(nameField.text, linksField.text);
        else
            serverNodes.addSsh({ name: nameField.text, host: hostField.text, port: portField.text, user: userField.text,
                                 password: passField.text, privateKey: keyField.text });
    }
    Connections {
        target: serverNodes
        function onAdded(ok, error) {
            if (!dlg.opened) return;
            dlg.busy = false;
            if (ok) dlg.close(); else dlg.error = error;
        }
    }

    title: "添加节点"
    text: dlg.kind === "links" ? "vless:// vmess:// trojan:// ss:// hy2:// 等分享链接, 或一段 Clash YAML" : "能 SSH 登录的服务器, 作为 SSH 代理节点"
    iconName: dlg.kind === "links" ? "link" : "terminal"
    dialogWidth: 560

    SegmentedControl {
        size: "sm"
        model: [{ text: "分享链接 / YAML", icon: "link" }, { text: "SSH 服务器", icon: "terminal" }]
        currentIndex: dlg.kind === "links" ? 0 : 1
        onActivated: i => {
            dlg.kind = i === 0 ? "links" : "ssh";
            currentIndex = Qt.binding(() => dlg.kind === "links" ? 0 : 1);
        }
    }
    Text { text: "名称"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    TextField { id: nameField; Layout.fillWidth: true; placeholderText: dlg.kind === "links" ? "默认 手动节点" : "默认 用户名@主机" }
    CodeEditor {
        id: linksField
        visible: dlg.kind === "links"
        Layout.fillWidth: true
        Layout.preferredHeight: 200
        placeholderText: "vless://…\ntrojan://…\n或 proxies: …"
    }
    GridLayout {
        visible: dlg.kind === "ssh"
        Layout.fillWidth: true
        columns: 4
        columnSpacing: Theme.space2
        rowSpacing: Theme.space2
        Text { text: "主机"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        TextField { id: hostField; Layout.fillWidth: true; font.family: Theme.fontMono; placeholderText: "1.2.3.4 或 example.com" }
        Text { text: "端口"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        TextField { id: portField; implicitWidth: 80; font.family: Theme.fontMono; placeholderText: "22"; validator: IntValidator { bottom: 1; top: 65535 } }
        Text { text: "用户"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        TextField { id: userField; Layout.fillWidth: true; Layout.columnSpan: 3; font.family: Theme.fontMono; placeholderText: "root" }
        Text { text: "密码"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        TextField { id: passField; Layout.fillWidth: true; Layout.columnSpan: 3; echoMode: TextInput.Password; placeholderText: "用私钥时留空" }
    }
    Text { visible: dlg.kind === "ssh"; text: "私钥 (可选, PEM 全文)"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    CodeEditor { id: keyField; visible: dlg.kind === "ssh"; Layout.fillWidth: true; Layout.preferredHeight: 110; placeholderText: "-----BEGIN OPENSSH PRIVATE KEY-----" }
    Text {
        visible: dlg.kind === "ssh"
        Layout.fillWidth: true
        wrapMode: Text.Wrap
        text: "密码和私钥由守护进程加密保存, 不写进界面的设置文件"
        color: Theme.textFaint
        font.pixelSize: Theme.fontCaption
    }
    Banner { Layout.fillWidth: true; shown: dlg.error.length > 0; tone: "error"; text: dlg.error }

    buttons: [
        Button { text: "取消"; kind: "ghost"; onClicked: dlg.close() },
        Button {
            text: "添加"
            kind: "primary"
            loading: dlg.busy
            enabled: !dlg.busy && (dlg.kind === "links" ? linksField.text.trim().length > 0
                                                        : hostField.text.trim().length > 0 && userField.text.trim().length > 0)
            onClicked: dlg.submit()
        }
    ]
}

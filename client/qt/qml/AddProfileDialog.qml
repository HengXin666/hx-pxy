// Add a profile: a remote subscription (URL + refresh interval) or a local Clash YAML.
// The interval defaults to 跟随订阅: hx-pxyd takes the server's Profile-Update-Interval, else a day; an empty name
// for a remote one is taken from the subscription too (CLIENT_API §3.2)
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    property string kind: "remote"
    property string error: ""
    property bool busy: false
    readonly property var intervals: [-1, 360, 1440, 0]  // minutes; -1 = 跟随订阅
    property int intervalIndex: 0
    function openAs(k) {
        kind = k;
        error = "";
        busy = false;
        nameField.text = "";
        urlField.text = "";
        intervalIndex = 0;
        content.text = "";
        open();
    }
    // a subscription link dropped on the 配置 page
    function openWithUrl(u) {
        openAs("remote");
        urlField.text = u;  // the name is left to hx-pxyd: the subscription's own, else the host
    }
    function submit() {
        busy = true;
        error = "";
        if (kind === "remote")
            backend.addRemoteProfile(nameField.text.trim(), urlField.text.trim(), dlg.intervals[dlg.intervalIndex]);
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
    TextField { id: nameField; Layout.fillWidth: true; placeholderText: dlg.kind === "remote" ? "留空就用订阅自带的名字" : "例如 本地测试" }
    Text { visible: dlg.kind === "remote"; text: "订阅地址"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    TextField { id: urlField; visible: dlg.kind === "remote"; Layout.fillWidth: true; iconName: "link"; font.family: Theme.fontMono; placeholderText: "https://…" }
    RowLayout {
        visible: dlg.kind === "remote"
        spacing: Theme.space2
        Text { text: "自动更新间隔"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        SegmentedControl {
            size: "sm"
            model: ["跟随订阅", "每 6 小时", "每天", "不自动更新"]
            currentIndex: dlg.intervalIndex
            onActivated: i => {
                dlg.intervalIndex = i;
                currentIndex = Qt.binding(() => dlg.intervalIndex);
            }
        }
        InfoTip { text: "跟随订阅: 用机场在订阅里写的更新间隔, 没写就每天一次" }
    }
    CodeEditor { id: content; visible: dlg.kind === "local"; Layout.fillWidth: true; Layout.preferredHeight: 220; placeholderText: "mixed-port: 7890\nproxies: …" }
    Banner { Layout.fillWidth: true; shown: dlg.error.length > 0; tone: "error"; text: dlg.error }

    buttons: [
        Button { text: "取消"; kind: "ghost"; onClicked: dlg.close() },
        Button {
            text: "添加"
            kind: "primary"
            loading: dlg.busy
            enabled: !dlg.busy && (dlg.kind === "local" ? nameField.text.trim().length > 0 : urlField.text.trim().length > 0)
            onClicked: dlg.submit()
        }
    ]
}

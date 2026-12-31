// One proxy service on the 中转 page: name, protocol, group, address, auth, and the loopback / LAN switch; the
// menu copies `export http_proxy=…`, the connection URL, the Clash subscription and the Docker address, or resets
// the share token, or opens the edit dialog. Rows come from serverRelay.services; `lanAsked`, `resetAsked` and
// `editAsked` go to the page's dialogs. 最近使用 (CLIENT_API §3.10.2) sits before the address when this machine's
// daemon reports it: a dot (green in use, grey used, hollow never) and "3 天前" / "从未", the counters on hover.
import QtQuick
import QtQuick.Layouts
import HxUi

RowLayout {
    id: row
    required property string rowId
    required property string name
    required property string kindText
    required property string target
    required property string address
    required property bool lan
    required property string lanNote
    required property bool auth
    required property bool shared
    required property string dockerFor
    required property bool hasShare
    required property bool enabled
    required property var model
    // shared-inbound members show their username instead of the port they share
    property bool memberView: false
    signal lanAsked(string id, bool on)
    signal resetAsked(string id, string name)
    signal editAsked(string id)

    spacing: Theme.space3
    opacity: enabled ? 1 : 0.6

    Icon { name: row.shared ? "users" : row.dockerFor.length > 0 ? "package" : "plug"; size: 16; color: Theme.mutedForeground }
    ColumnLayout {
        Layout.fillWidth: true
        spacing: 2
        RowLayout {
            spacing: Theme.space2
            Text { Layout.maximumWidth: 260; text: row.name; elide: Text.ElideRight; color: Theme.foreground; font.pixelSize: Theme.fontBody; font.weight: Font.Medium }
            Badge { text: row.kindText; tone: "neutral" }
            Badge { visible: row.dockerFor.length > 0; text: "Docker 入口"; tone: "info" }
            Badge { visible: !row.memberView; text: row.auth ? "账号认证" : "无认证"; tone: row.auth ? "neutral" : "warning" }
            Badge { visible: !row.enabled; text: "已停用"; tone: "neutral" }
        }
        Text {
            Layout.fillWidth: true
            text: row.memberView ? ((row.model.username ?? "").length > 0 ? row.model.username : "读取用户名…") + "  →  " + row.target
                                 : "→ " + row.target
            elide: Text.ElideRight
            color: Theme.mutedForeground
            font.pixelSize: Theme.fontSmall
            font.family: row.memberView ? Theme.fontMono : Theme.fontSans
        }
    }
    Item {
        id: lastUse
        visible: row.model.usageKnown === true
        Layout.preferredWidth: 92
        implicitHeight: lastUseRow.implicitHeight
        readonly property string tone: row.model.lastUsedTone ?? "muted"
        RowLayout {
            id: lastUseRow
            anchors.verticalCenter: parent.verticalCenter
            spacing: 6
            Rectangle {
                Layout.preferredWidth: 7
                Layout.preferredHeight: 7
                radius: 3.5
                color: lastUse.tone === "success" ? Theme.success : lastUse.tone === "neutral" ? Theme.mutedForeground : "transparent"
                border.width: lastUse.tone === "muted" ? 1 : 0
                border.color: Theme.mutedForeground
                SequentialAnimation on opacity {
                    running: lastUse.tone === "success" && lastUse.visible
                    loops: Animation.Infinite
                    NumberAnimation { to: 0.35; duration: 900; easing.type: Easing.InOutSine }
                    NumberAnimation { to: 1; duration: 900; easing.type: Easing.InOutSine }
                }
            }
            Text {
                text: row.model.lastUsed ?? ""
                color: lastUse.tone === "success" ? Theme.success : lastUse.tone === "muted" ? Theme.mutedForeground : Theme.foreground
                font.pixelSize: Theme.fontSmall
            }
        }
        HoverHandler { id: lastUseHover }
        Tooltip { shown: lastUseHover.hovered; text: row.model.lastUsedTip ?? "" }
    }
    Text {
        visible: !row.memberView
        Layout.preferredWidth: 150
        text: row.address
        elide: Text.ElideRight
        color: row.lan ? Theme.warning : Theme.foreground
        font.family: Theme.fontMono
        font.pixelSize: Theme.fontSmall
    }
    RowLayout {
        visible: !row.memberView
        Layout.preferredWidth: 96
        spacing: Theme.space2
        Text { text: row.lan ? "局域网" : row.dockerFor.length > 0 ? "网桥" : "仅本机"; color: row.lan ? Theme.warning : Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        ToggleSwitch {
            id: lanSwitch
            checked: row.lan
            enabled: row.lanNote.length === 0 || row.lan
            onToggled: {
                const want = checked;
                checked = Qt.binding(() => row.lan);  // the page flips it once the daemon agrees
                row.lanAsked(row.rowId, want);
            }
            Tooltip { shown: parent.hovered; text: row.lanNote.length > 0 ? row.lanNote : row.lan ? "改回只监听 127.0.0.1" : "监听 0.0.0.0, 局域网里的设备可用" }
        }
    }
    IconButton {
        iconName: "copy"; size: 28; iconSize: 14; tip: "复制终端代理命令 (export http_proxy=…)"
        onClicked: serverRelay.copyExport(row.rowId)
    }
    IconButton {
        id: more
        iconName: "ellipsis"; size: 28; iconSize: 14; tip: "更多"
        onClicked: menu.popup(more, 0, more.height)
    }
    Menu {
        id: menu
        MenuItem { text: "编辑服务"; iconName: "pencil"; onTriggered: row.editAsked(row.rowId) }
        MenuSeparator {}
        MenuItem { text: "复制终端代理命令"; iconName: "terminal"; onTriggered: serverRelay.copyExport(row.rowId) }
        MenuItem { text: "复制连接 URL"; iconName: "link"; enabled: row.hasShare; onTriggered: serverRelay.copyUri(row.rowId) }
        MenuItem { text: "复制 Clash 订阅链接"; iconName: "cloud"; enabled: row.hasShare; onTriggered: serverRelay.copyClash(row.rowId) }
        MenuItem { text: "复制 Docker 访问地址"; iconName: "package"; enabled: row.dockerFor.length === 0; onTriggered: serverRelay.copyDocker(row.rowId) }
        MenuSeparator {}
        MenuItem { text: "重置分享令牌"; iconName: "rotate-ccw"; danger: true; enabled: row.hasShare; onTriggered: row.resetAsked(row.rowId, row.name) }
    }
}

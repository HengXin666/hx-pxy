// One remote hx-pxyd on the 服务器 page: status light, name, transport, address, version, data plane and today's
// traffic, with test, 系统更新, 打开终端, "切换到此服务器" and delete. Rows come from serverRemotes.remotes;
// `removeAsked` and `updateAsked` go to the page's confirm dialogs, `terminalAsked` to the page (switch, then 终端).
// 打开终端 needs the remote to serve "terminal"; 系统更新 is offered unless its features are known and lack
// "system-update" (a remote too old to list features is exactly the one to update).
import QtQuick
import QtQuick.Layouts
import HxUi

RowLayout {
    id: row
    required property string rowId
    required property string name
    required property string transportText
    required property string address
    required property string keyMasked
    required property string status
    required property string statusText
    required property string version
    required property string dataplaneText
    required property string todayText
    required property bool current
    required property bool testing
    required property var features
    required property bool updating
    required property string updateText
    readonly property bool canUpdate: !features || features.length === 0 || features.indexOf("system-update") >= 0
    readonly property bool canTerminal: !!features && features.indexOf("terminal") >= 0
    signal removeAsked(string id, string name)
    signal updateAsked(string id, string name, string version)
    signal terminalAsked(string id)

    spacing: Theme.space3

    Item {
        implicitWidth: 16
        implicitHeight: 16
        Spinner { anchors.centerIn: parent; size: 14; visible: row.testing; running: visible }
        Rectangle {
            anchors.centerIn: parent
            visible: !row.testing
            width: 10
            height: 10
            radius: height / 2
            color: row.status === "ok" ? Theme.success : row.status === "error" ? Theme.destructive : Theme.textFaint
        }
    }
    ColumnLayout {
        Layout.fillWidth: true
        Layout.preferredWidth: 1  // fill by the row's width, not the text's, so the columns below line up
        Layout.minimumWidth: 180
        spacing: 2
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space2
            Text { Layout.maximumWidth: 220; text: row.name; elide: Text.ElideRight; color: Theme.foreground; font.pixelSize: Theme.fontBody; font.weight: Font.Medium }
            Badge { text: row.transportText; tone: "neutral" }
            Badge { visible: row.current; text: "当前"; tone: "brand"; dot: true }
            Badge { visible: row.keyMasked.length === 0; text: "无 API Key"; tone: "warning" }
            Item { Layout.fillWidth: true }
        }
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space2
            Text {
                Layout.fillWidth: true
                Layout.maximumWidth: implicitWidth
                text: row.address
                elide: Text.ElideRight
                color: Theme.mutedForeground
                font.family: Theme.fontMono
                font.pixelSize: Theme.fontSmall
            }
            Text {
                visible: row.keyMasked.length > 0
                text: "·  " + row.keyMasked
                color: Theme.mutedForeground
                font.family: Theme.fontMono
                font.pixelSize: Theme.fontSmall
            }
            Item { Layout.fillWidth: true }
        }
        Text {
            Layout.fillWidth: true
            text: row.updating ? row.updateText : row.testing ? "正在测试…" : row.statusText
            elide: Text.ElideRight
            color: row.updating ? Theme.info : row.status === "error" && !row.testing ? Theme.destructive : Theme.mutedForeground
            font.pixelSize: Theme.fontSmall
        }
    }
    ColumnLayout {
        Layout.preferredWidth: 72
        Layout.minimumWidth: 72
        spacing: 2
        Text { text: "版本"; color: Theme.textFaint; font.pixelSize: Theme.fontCaption }
        Text { text: row.version.length > 0 ? row.version : "—"; color: Theme.foreground; font.family: Theme.fontMono; font.pixelSize: Theme.fontSmall }
    }
    ColumnLayout {
        Layout.preferredWidth: 116
        Layout.minimumWidth: 116
        spacing: 2
        Text { text: "数据面"; color: Theme.textFaint; font.pixelSize: Theme.fontCaption }
        Text { text: row.dataplaneText; color: row.dataplaneText.startsWith("运行中") ? Theme.success : Theme.foreground; font.pixelSize: Theme.fontSmall }
    }
    ColumnLayout {
        Layout.preferredWidth: 150
        Layout.minimumWidth: 150
        spacing: 2
        Text { text: "今日流量"; color: Theme.textFaint; font.pixelSize: Theme.fontCaption }
        Text { text: row.todayText; color: Theme.foreground; font.family: Theme.fontMono; font.pixelSize: Theme.fontSmall }
    }
    IconButton {
        iconName: "refresh-cw"; size: 28; iconSize: 14; tip: "测试连接"
        enabled: !row.testing
        onClicked: serverRemotes.test(row.rowId)
    }
    IconButton {
        iconName: "download"; size: 28; iconSize: 14; tip: row.updating ? "正在更新" : "系统更新"
        busy: row.updating
        enabled: row.canUpdate && !row.testing && !row.updating
        onClicked: row.updateAsked(row.rowId, row.name, row.version)
    }
    IconButton {
        iconName: "terminal"; size: 28; iconSize: 14; tip: "打开终端"
        enabled: row.canTerminal && !row.testing && !row.updating
        onClicked: row.terminalAsked(row.rowId)
    }
    Button {
        Layout.preferredWidth: 120  // same width as current or not, so the columns stay aligned
        size: "sm"
        kind: row.current ? "ghost" : "secondary"
        text: row.current ? "返回本机" : "切换到此服务器"
        enabled: !row.testing
        onClicked: row.current ? serverRemotes.switchLocal() : serverRemotes.switchTo(row.rowId)
    }
    IconButton {
        iconName: "trash-2"; size: 28; iconSize: 14; tip: "删除"
        onClicked: row.removeAsked(row.rowId, row.name)
    }
}

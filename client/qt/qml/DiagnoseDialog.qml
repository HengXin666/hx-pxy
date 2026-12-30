// 诊断: one URL measured stage by stage by hx-pxyd (POST /diagnose): DNS, the local listener, the proxied request
// (CONNECT, TLS, first byte), the node's and DIRECT's URL tests, and the daemon's verdict in bold. Answers "is it
// the node, the target, DNS or hx-pxy itself". docs/CLIENT.md 排查.
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    readonly property var dg: backend.diagnose

    function openFor(url) {
        if (!dg.running) dg.reset();
        field.text = url && url.length > 0 ? url : "https://www.google.com";
        open();
    }
    function toneOf(verdict) {
        return verdict === "ok" ? "success" : verdict === "blocked_by_rule" ? "neutral" : verdict === "node_down" ? "danger" : "warning";
    }

    title: "诊断"
    text: "逐段测一个网址: DNS, hx-pxy 本机, 节点, 目标; 最长约 20 秒"
    iconName: "activity"
    dialogWidth: 620
    onClosed: if (dg.running) dg.cancel()

    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.space2
        TextField {
            id: field
            Layout.fillWidth: true
            placeholderText: "https://www.google.com"
            font.family: Theme.fontMono
            enabled: !dlg.dg.running
            onAccepted: if (text.length > 0) dlg.dg.start(text)
        }
        Button {
            kind: dlg.dg.running ? "secondary" : "primary"
            iconName: dlg.dg.running ? "x" : "play"
            text: dlg.dg.running ? "停止" : "开始"
            enabled: backend.connected && field.text.length > 0
            onClicked: dlg.dg.running ? dlg.dg.cancel() : dlg.dg.start(field.text)
        }
    }

    Text {
        Layout.fillWidth: true
        visible: dlg.dg.route.length > 0
        text: "链路: " + dlg.dg.route
        color: Theme.mutedForeground
        font.pixelSize: Theme.fontSmall
        elide: Text.ElideRight
    }

    ColumnLayout {
        Layout.fillWidth: true
        spacing: 2
        visible: dlg.dg.stages.length > 0
        Repeater {
            model: dlg.dg.stages
            delegate: RowLayout {
                id: row
                required property var modelData
                Layout.fillWidth: true
                spacing: Theme.space3
                Rectangle {
                    implicitWidth: 8
                    implicitHeight: 8
                    radius: height / 2
                    color: row.modelData.skipped ? Theme.textFaint : row.modelData.ok ? Theme.success : Theme.destructive
                }
                Text {
                    Layout.preferredWidth: 96
                    text: row.modelData.label
                    color: Theme.foreground
                    font.pixelSize: Theme.fontSmall
                }
                Text {
                    Layout.preferredWidth: 72
                    horizontalAlignment: Text.AlignRight
                    text: row.modelData.skipped ? "跳过" : row.modelData.ms > 0 ? row.modelData.ms + " ms" : row.modelData.ok ? "<1 ms" : "失败"
                    color: row.modelData.ok || row.modelData.skipped ? Theme.foreground : Theme.destructive
                    font.pixelSize: Theme.fontSmall
                    font.family: Theme.fontMono
                }
                Text {
                    Layout.fillWidth: true
                    text: row.modelData.detail
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontCaption
                    elide: Text.ElideRight
                }
            }
        }
    }

    RowLayout {
        Layout.fillWidth: true
        visible: dlg.dg.done
        spacing: Theme.space2
        Badge { text: dlg.dg.verdictLabel; tone: dlg.toneOf(dlg.dg.verdict) }
        Text {
            Layout.fillWidth: true
            text: dlg.dg.summary
            color: Theme.foreground
            font.pixelSize: Theme.fontBody
            font.weight: Font.Bold
            wrapMode: Text.Wrap
        }
    }

    Text {
        Layout.fillWidth: true
        visible: dlg.dg.running
        text: "正在诊断 " + dlg.dg.url + " …"
        color: Theme.mutedForeground
        font.pixelSize: Theme.fontSmall
        elide: Text.ElideMiddle
    }

    Text {
        Layout.fillWidth: true
        visible: dlg.dg.error.length > 0
        text: dlg.dg.error
        wrapMode: Text.Wrap
        color: Theme.destructive
        font.pixelSize: Theme.fontSmall
    }

    buttons: [
        Button { text: "关闭"; onClicked: dlg.close() }
    ]
}

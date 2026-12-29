// 一键诊断: hx-pxyd checks the whole chain at once (POST /checkup): daemon, Mihomo, config, subscriptions, conflicts,
// system proxy, TUN, DNS, direct, the exit the rules pick, the remote tunnel. Only the first broken link is red; what
// stands on it reads 跳过. Each red or amber link says why and what to do, 修复 when the daemon offers a repair
// (打开修复环境 for the system-level ones, over this dialog), and 导出报告 copies the redacted text. docs/CLIENT.md 排查, CLIENT_API §3.10.
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    readonly property var ck: backend.checkup

    // a system-level red link opens the 修复环境 preview instead of changing anything here
    Connections {
        target: dlg.ck
        function onEnvFixRequested() { envFixDialog.openPreview(); }
    }
    EnvFixDialog { id: envFixDialog }

    function openAndRun() {
        open();
        if (!ck.running) ck.start();
    }
    function toneOf(verdict) { return verdict === "ok" ? "success" : verdict === "fail" ? "danger" : "warning"; }
    function colorOf(status) {
        return status === "pass" ? Theme.success : status === "fail" ? Theme.destructive : status === "warn" ? Theme.warning : Theme.textFaint;
    }

    title: "一键诊断"
    text: "从守护进程一路查到出口, 指出哪一层断了; 约 10 秒"
    iconName: "radar"
    dialogWidth: 680
    onClosed: if (ck.running) ck.cancel()

    RowLayout {
        Layout.fillWidth: true
        visible: dlg.ck.done
        spacing: Theme.space2
        Badge { text: dlg.ck.verdictLabel; tone: dlg.toneOf(dlg.ck.verdict) }
        Text {
            Layout.fillWidth: true
            text: dlg.ck.summary
            color: Theme.foreground
            font.pixelSize: Theme.fontBody
            font.weight: Font.Bold
            wrapMode: Text.Wrap
        }
    }

    ColumnLayout {
        Layout.fillWidth: true
        spacing: Theme.space2
        visible: dlg.ck.checks.length > 0
        Repeater {
            model: dlg.ck.checks
            delegate: ColumnLayout {
                id: link
                required property var modelData
                readonly property bool bad: modelData.status === "fail" || modelData.status === "warn"
                Layout.fillWidth: true
                spacing: 2
                RowLayout {
                    Layout.fillWidth: true
                    spacing: Theme.space3
                    Rectangle {
                        implicitWidth: 8
                        implicitHeight: 8
                        radius: 4
                        color: dlg.colorOf(link.modelData.status)
                    }
                    Text {
                        Layout.preferredWidth: 96
                        text: link.modelData.title
                        color: link.modelData.status === "skip" ? Theme.mutedForeground : Theme.foreground
                        font.pixelSize: Theme.fontSmall
                        font.weight: link.bad ? Font.Bold : Font.Normal
                    }
                    Text {
                        Layout.fillWidth: true
                        text: link.modelData.detail
                        color: Theme.mutedForeground
                        font.pixelSize: Theme.fontCaption
                        elide: Text.ElideRight
                    }
                    Button {
                        visible: link.modelData.repairable
                        kind: "secondary"
                        iconName: link.modelData.opensEnvFix ? "shield" : "zap"
                        text: link.modelData.opensEnvFix ? "打开修复环境" : dlg.ck.repairing === link.modelData.action ? "修复中…" : "修复"
                        enabled: !dlg.ck.running
                        onClicked: dlg.ck.repair(link.modelData.action)
                    }
                }
                Text {
                    Layout.fillWidth: true
                    Layout.leftMargin: 8 + Theme.space3
                    visible: link.bad && link.modelData.cause.length > 0
                    text: link.modelData.cause
                    color: link.modelData.status === "fail" ? Theme.destructive : Theme.foreground
                    font.pixelSize: Theme.fontSmall
                    wrapMode: Text.Wrap
                }
                Text {
                    Layout.fillWidth: true
                    Layout.leftMargin: 8 + Theme.space3
                    visible: link.bad && link.modelData.fix.length > 0
                    text: "建议: " + link.modelData.fix
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontCaption
                    wrapMode: Text.Wrap
                }
            }
        }
    }

    Text {
        Layout.fillWidth: true
        visible: dlg.ck.running
        text: dlg.ck.repairing.length > 0 ? "正在修复, 修完再查一遍…" : "正在逐层检查…"
        color: Theme.mutedForeground
        font.pixelSize: Theme.fontSmall
    }

    Text {
        Layout.fillWidth: true
        visible: dlg.ck.error.length > 0
        text: dlg.ck.error
        wrapMode: Text.Wrap
        color: Theme.destructive
        font.pixelSize: Theme.fontSmall
    }

    TextEdit { id: clip; visible: false }

    buttons: [
        Button {
            kind: "secondary"
            iconName: "copy"
            text: "导出报告"
            enabled: dlg.ck.done && !dlg.ck.running
            onClicked: {
                clip.text = dlg.ck.reportText();
                clip.selectAll();
                clip.copy();
                backend.toast("诊断报告已复制 (已去掉订阅链接, 令牌与家目录)", false);
            }
        },
        Button {
            kind: "secondary"
            iconName: "refresh-cw"
            text: "重新诊断"
            enabled: backend.connected && !dlg.ck.running
            onClicked: dlg.ck.start()
        },
        Button { text: "关闭"; onClicked: dlg.close() }
    ]
}

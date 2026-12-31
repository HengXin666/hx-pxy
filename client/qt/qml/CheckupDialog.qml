// 一键体检: hx-pxyd checks the whole chain at once (POST /checkup): daemon, Mihomo, config, mode, subscriptions (and
// their traffic and expiry), conflicts, system proxy (and git's proxy), TUN, DNS, the clock, direct, the exit the rules
// pick, the remote tunnel. Only the first broken link is red; what stands on it reads 跳过. Each red or amber link
// says why in one sentence and has one button: 修复 when the daemon offers a repair, 修复 with the 修复环境 preview
// inline under the link for the system-level ones, or 复制命令 for what hx-pxy leaves to the person (their own files,
// root, another program). 导出报告 copies the redacted text. docs/CLIENT.md 排查, CLIENT_API §3.10, #190.
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    readonly property var ck: backend.checkup

    // the link whose 修复环境 preview is open inline, or ""
    property string inlineFor: ""
    EnvFixDialog { id: envFixDialog }
    // repin_listeners is previewed and ticked here instead of moving every pin blind (CLIENT_API §3.10.1)
    RepinDialog { id: repinDialog; onChangedPins: dlg.ck.start() }
    function opensRepin(check) { return check.action === "repin_listeners"; }

    // screenshots overview-checkup-envfix / -repair: once the report is in, press the first link that opens
    // 修复环境 inline, or the first one hx-pxyd repairs itself
    property string demoPress: ""
    function demoEnvFix() { demoPress = "envfix"; }
    function demoRepair() { demoPress = "repair"; }
    function demoRepin() { repinDialog.openPreview(); repinDemoTick.start(); }
    Connections {
        target: dlg.ck
        function onChanged() {
            if (dlg.demoPress.length === 0 || !dlg.ck.done || dlg.ck.running) return;
            const kind = dlg.demoPress;
            dlg.demoPress = "";
            for (const c of dlg.ck.checks)
                if (kind === "envfix" ? c.opensEnvFix : c.repairable && !c.opensEnvFix && !dlg.opensRepin(c)) { dlg.press(c); return; }
        }
    }

    function openAndRun() {
        open();
        inlineFor = "";
        if (!ck.running) ck.start();
    }
    // the one button of a red or amber link
    function press(check) {
        if (opensRepin(check)) {
            repinDialog.openPreview();
        } else if (check.opensEnvFix) {
            inlineFor = inlineFor === check.id ? "" : check.id;
            if (inlineFor.length > 0) envFix.preview();
        } else if (check.repairable) {
            ck.repair(check.action);
        } else {
            backend.copyText(check.manual, "修复命令");
        }
    }
    function toneOf(verdict) { return verdict === "ok" ? "success" : verdict === "fail" ? "danger" : "warning"; }
    function colorOf(status) {
        return status === "pass" ? Theme.success : status === "fail" ? Theme.destructive : status === "warn" ? Theme.warning : Theme.textFaint;
    }

    title: "一键体检"
    text: "从守护进程一路查到出口, 第一条红线就是原因; 10 秒内出结果"
    iconName: "radar"
    dialogWidth: 680
    // the repin preview belongs to the report and closes with it, so it cannot outlive it into later shots
    onClosed: { demoPress = ""; repinDialog.close(); if (ck.running) ck.cancel(); }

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
                        radius: height / 2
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
                        readonly property bool copies: !link.modelData.repairable
                        visible: link.bad && (link.modelData.repairable || link.modelData.manual.length > 0)
                        size: "sm"
                        kind: link.modelData.status === "fail" && !copies ? "primary" : "secondary"
                        iconName: copies ? "copy" : link.modelData.opensEnvFix ? "shield" : dlg.opensRepin(link.modelData) ? "route" : "zap"
                        text: copies ? "复制命令" : dlg.ck.repairing === link.modelData.action ? "正在修复…"
                            : link.modelData.opensEnvFix && dlg.inlineFor === link.modelData.id ? "收起"
                            : dlg.opensRepin(link.modelData) ? "预览改钉" : "修复"
                        enabled: !dlg.ck.running
                        onClicked: dlg.press(link.modelData)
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
                Text {
                    Layout.fillWidth: true
                    Layout.leftMargin: 8 + Theme.space3
                    visible: link.bad && link.modelData.manual.length > 0
                    text: link.modelData.manual
                    color: Theme.mutedForeground
                    font.family: Theme.fontMono
                    font.pixelSize: Theme.fontCaption
                    elide: Text.ElideMiddle
                }
                Loader {
                    Layout.fillWidth: true
                    Layout.leftMargin: 8 + Theme.space3
                    Layout.topMargin: Theme.space1
                    active: dlg.inlineFor === link.modelData.id
                    visible: active
                    sourceComponent: Component {
                        CheckupEnvFixInline {
                            onFixed: { dlg.inlineFor = ""; dlg.ck.start(); }
                            onOpenFull: envFixDialog.openPreview()
                        }
                    }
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

    // screenshot overview-checkup-repin: the preview opens over the report and ticks one stranded row once the plan is in, so both buttons carry a count
    Timer { id: repinDemoTick; interval: 600; onTriggered: repinDialog.demoTickStranded() }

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
                backend.toast("体检报告已复制 (已去掉订阅链接, 令牌与家目录)", false);
            }
        },
        Button {
            kind: "secondary"
            iconName: "refresh-cw"
            text: "重新体检"
            enabled: backend.connected && !dlg.ck.running
            onClicked: dlg.ck.start()
        },
        Button { text: "关闭"; onClicked: dlg.close() }
    ]
}

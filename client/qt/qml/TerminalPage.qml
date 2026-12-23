// 终端 (docs/CLIENT_UNIFY.md §8 U6): the shell of the remote hx-pxyd being managed (服务器 →「切换到此服务器」),
// through this machine's daemon. State is in remoteTerminal (C++): the 2FA code goes to the daemon, which keeps the
// remote session; output lines come from remoteTerminal.screen (a line renderer, not a terminal emulator). The
// input line is sent on Enter; Tab sends what is typed so far plus a tab (the remote shell completes it and echoes
// the result), Ctrl-C sends ^C, ↑ / ↓ on an empty line walk the remote shell's history.
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Page {
    id: page
    property bool follow: true
    property bool demoRun: false  // screenshot mode: verify with the mock's code and run a few commands
    property string demoName: ""   // screenshot mode: the shot waiting for the switch to the remote
    readonly property string st: remoteTerminal.state
    readonly property bool busy: st === "checking" || st === "verifying" || st === "connecting"
    readonly property string stateText: st === "connected" ? "已连接" + (remoteTerminal.reconnects > 0 ? " · 重连 " + remoteTerminal.reconnects + " 次" : "")
                                      : st === "reconnecting" ? "正在重连…"
                                      : st === "code" ? "需要 2FA 验证码"
                                      : st === "verifying" ? "正在验证…"
                                      : st === "checking" ? "正在检查…"
                                      : st === "connecting" ? "正在连接…"
                                      : st === "failed" ? "无法打开" : "未连接"
    readonly property string stateTone: st === "connected" ? "success" : st === "reconnecting" || st === "code" ? "warning"
                                      : st === "failed" ? "danger" : "neutral"

    function closeOverlays() {}
    function toEnd() { page.follow = true; list.positionViewAtEnd(); }
    function openTarget() { if (serverRemotes.remote) remoteTerminal.open(serverRemotes.targetId); }
    function sendKey(seq) { remoteTerminal.send(seq); }
    // screenshot mode: "terminal" shows a session with output, "terminal-code" the 2FA prompt
    function demo(name) {
        page.demoName = name;
        if (serverRemotes.remote) return demoOpen();
        for (let i = 0; i < serverRemotes.remotes.count; ++i) {
            const id = serverRemotes.remotes.idAt(i);
            if (id.length > 0) { serverRemotes.switchTo(id); return; }  // onTargetChanged continues
        }
    }
    function demoOpen() {
        const name = page.demoName;
        page.demoName = "";
        page.demoRun = name === "terminal";
        if (name !== "terminal-code") return openTarget();
        // forget acts on the open remote: open it, then have the daemon drop the session, so the reopen asks for a code
        remoteTerminal.open(serverRemotes.targetId);
        remoteTerminal.forget();
        demoReopen.start();
    }
    Timer { id: demoReopen; interval: 400; onTriggered: page.openTarget() }
    function demoStep() {
        if (!page.demoRun) return;
        if (st === "code") {
            remoteTerminal.verify("123456");  // the mock's fixed code (client/qt/mock/terminal.go)
        } else if (st === "connected") {
            page.demoRun = false;
            remoteTerminal.sendLine("cd /srv/hx-pxy");
            remoteTerminal.sendLine("ls");
            remoteTerminal.sendLine("uname -a");
        }
    }

    scrollable: false
    title: "远程终端"
    subtitle: serverRemotes.remote ? "「" + serverRemotes.targetName + "」 · " + page.stateText
                                     + ((st === "connected" || st === "reconnecting") && remoteTerminal.cwd.length > 0 ? " · " + remoteTerminal.cwd : "")
                                   : "远程服务器的命令行; 先在「远程服务器」页切换到一台"
    actions: [
        Badge { visible: serverRemotes.remote; text: page.stateText; tone: page.stateTone; dot: true },
        IconButton {
            iconName: "arrow-down"
            active: page.follow
            tip: page.follow ? "自动滚动: 开" : "自动滚动: 关"
            onClicked: page.follow ? page.follow = false : page.toEnd()
        },
        IconButton { iconName: "trash-2"; tip: "清屏 (只清本地)"; onClicked: remoteTerminal.screen.clear() },
        IconButton {
            iconName: "refresh-cw"
            tip: "重新连接"
            enabled: serverRemotes.remote && !page.busy
            onClicked: { remoteTerminal.close(); page.openTarget(); }
        },
        IconButton {
            iconName: "log-out"
            tip: "断开并结束远程 2FA 会话"
            enabled: serverRemotes.remote && page.st !== "idle"
            onClicked: remoteTerminal.forget()
        }
    ]

    onVisibleChanged: if (visible && serverRemotes.remote && st === "idle") openTarget()
    Component.onCompleted: if (serverRemotes.remote && !screenshotMode) openTarget()
    Connections {
        target: serverRemotes
        // the terminal belongs to the managed remote: follow the target, close on 返回本机
        function onTargetChanged() {
            if (serverRemotes.targetId === remoteTerminal.remoteId) return;
            remoteTerminal.close();
            if (page.demoName.length > 0) page.demoOpen();
            else if (serverRemotes.remote && page.visible) page.openTarget();
        }
    }
    Connections {
        target: remoteTerminal
        function onStateChanged() {
            if (page.st === "connected" && page.visible) input.forceActiveFocus();
            if (page.st === "code" && page.visible) codeField.forceActiveFocus();
            page.demoStep();
        }
    }

    Banner {
        Layout.fillWidth: true
        shown: page.st === "failed" || page.st === "reconnecting"
        tone: page.st === "failed" ? "error" : "warning"
        title: page.st === "failed" ? "终端没有打开" : "连接断开, 正在重连"
        text: remoteTerminal.message
        actionText: page.st === "failed" ? "重试" : ""
        onAction: page.openTarget()
    }

    // 2FA: the remote's own TOTP code; the daemon keeps the session it opens and this client never sees it
    Card {
        Layout.fillWidth: true
        visible: page.st === "code" || page.st === "verifying"
        title: "远程服务器的 2FA 验证码"
        subtitle: "终端只在通过远程服务器自己的两步验证后打开; 会话由本机守护进程保管, 过期后再次输入"
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space3
            TextField {
                id: codeField
                Layout.preferredWidth: 180
                iconName: "shield-check"
                placeholderText: "6 位验证码"
                maximumLength: 8
                inputMethodHints: Qt.ImhDigitsOnly
                font.family: Theme.fontMono
                validator: RegularExpressionValidator { regularExpression: /[0-9 ]*/ }
                error: remoteTerminal.message.length > 0 && page.st === "code"
                enabled: page.st === "code"
                onAccepted: if (text.trim().length >= 6) { remoteTerminal.verify(text); text = ""; }
            }
            Button {
                kind: "primary"
                text: "验证并打开终端"
                iconName: "terminal"
                loading: page.st === "verifying"
                enabled: page.st === "code" && codeField.text.trim().length >= 6
                onClicked: { remoteTerminal.verify(codeField.text); codeField.text = ""; }
            }
            Item { Layout.fillWidth: true }
        }
        Text {
            Layout.fillWidth: true
            visible: text.length > 0
            text: remoteTerminal.message
            wrapMode: Text.Wrap
            color: Theme.destructive
            font.pixelSize: Theme.fontSmall
        }
    }

    Card {
        Layout.fillHeight: true
        fillContent: true
        padding: Theme.space2
        Item {
            id: screenArea
            Layout.fillWidth: true
            Layout.fillHeight: true
            FontMetrics { id: mono; font.family: Theme.fontMono; font.pixelSize: Theme.fontSmall }
            readonly property int cols: Math.floor((list.width - 2 * Theme.space2 - 10) / Math.max(1, mono.averageCharacterWidth))
            readonly property int rows: Math.floor(list.height / 18)
            onColsChanged: resizeTimer.restart()
            onRowsChanged: resizeTimer.restart()
            TapHandler { onTapped: if (input.enabled) input.forceActiveFocus() }
            Timer { id: resizeTimer; interval: 200; onTriggered: if (screenArea.cols > 0 && screenArea.rows > 0) remoteTerminal.resize(screenArea.cols, screenArea.rows) }

            ListView {
                id: list
                anchors.fill: parent
                clip: true
                reuseItems: true
                boundsBehavior: Flickable.StopAtBounds
                model: remoteTerminal.screen
                B.ScrollBar.vertical: ScrollBar {}
                onCountChanged: if (page.follow && page.visible) Qt.callLater(positionViewAtEnd)
                onMovementEnded: page.follow = atYEnd
                onVisibleChanged: if (visible && page.follow) positionViewAtEnd()
                delegate: Text {
                    required property var model  // roles text, notice (TerminalBuffer)
                    width: list.width - 10
                    leftPadding: Theme.space2
                    rightPadding: Theme.space2
                    text: model.text
                    color: model.notice ? Theme.info : Theme.foreground
                    font.family: Theme.fontMono
                    font.pixelSize: Theme.fontSmall
                    font.italic: model.notice
                    textFormat: Text.PlainText
                    wrapMode: Text.WrapAnywhere
                    lineHeightMode: Text.FixedHeight
                    lineHeight: 18
                }
            }
            EmptyState {
                anchors.centerIn: parent
                visible: list.count <= 1 && page.st !== "connected"
                iconName: serverRemotes.remote ? "terminal" : "hard-drive"
                title: !serverRemotes.remote ? "没有正在管理的远程服务器" : page.busy ? page.stateText : page.st === "code" ? "输入验证码后打开" : "终端未打开"
                text: !serverRemotes.remote ? "在服务器页对一台远程点「打开终端」或「切换到此服务器」" : ""
            }
            Button {
                anchors.right: parent.right
                anchors.bottom: parent.bottom
                anchors.margins: Theme.space3
                opacity: !page.follow && list.count > 0 ? 1 : 0
                visible: opacity > 0
                Behavior on opacity { NumberAnimation { duration: Theme.durFast } }
                size: "sm"
                iconName: "arrow-down"
                text: "回到最新"
                onClicked: page.toEnd()
            }
        }

        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space2
            Text {
                text: "›"
                color: page.st === "connected" ? Theme.brand : Theme.textFaint
                font.family: Theme.fontMono
                font.pixelSize: Theme.fontBody
                font.weight: Font.DemiBold
            }
            TextField {
                id: input
                Layout.fillWidth: true
                size: "sm"
                enabled: page.st === "connected"
                font.family: Theme.fontMono
                font.pixelSize: Theme.fontSmall
                echoMode: remoteTerminal.echo ? TextInput.Normal : TextInput.Password
                placeholderText: !remoteTerminal.echo ? "输入不回显 (密码), Enter 发送"
                               : "输入命令, Enter 发送 · Tab 补全 · Ctrl+C 中断 · 空行时 ↑ ↓ 翻历史"
                onAccepted: { remoteTerminal.sendLine(text); text = ""; page.toEnd(); }
                Keys.onPressed: event => {
                    if (event.key === Qt.Key_Tab) {
                        remoteTerminal.send(text + "\t");
                        text = "";
                        event.accepted = true;
                    } else if (event.key === Qt.Key_C && (event.modifiers & Qt.ControlModifier) && selectedText.length === 0) {
                        page.sendKey("\x03");
                        text = "";
                        page.toEnd();
                        event.accepted = true;
                    } else if (event.key === Qt.Key_D && (event.modifiers & Qt.ControlModifier) && text.length === 0) {
                        page.sendKey("\x04");
                        event.accepted = true;
                    } else if ((event.key === Qt.Key_Up || event.key === Qt.Key_Down) && text.length === 0) {
                        page.sendKey(event.key === Qt.Key_Up ? "\x1b[A" : "\x1b[B");
                        event.accepted = true;
                    }
                }
            }
            Button {
                size: "sm"
                kind: "ghost"
                text: "Ctrl+C"
                enabled: page.st === "connected"
                onClicked: { page.sendKey("\x03"); input.text = ""; }
            }
        }
    }

    Text {
        Layout.fillWidth: true
        wrapMode: Text.Wrap
        text: "行式终端: 只画 shell 的行编辑, 颜色等控制序列被丢弃; vim, top, less 等全屏程序不显示。断线后自动重连并回到原目录。"
        color: Theme.textFaint
        font.pixelSize: Theme.fontCaption
    }
}

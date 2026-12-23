// 服务器 (docs/CLIENT_UNIFY.md §6.3, §7): the remote hx-pxyd servers this machine's daemon manages, each with a
// status light, version, data plane and today's traffic; add (HTTPS + API key or SSH tunnel), test, delete, and
// "切换到此服务器", which points 节点 / 出口 / 中转 at that server until 返回本机; per remote also 系统更新
// (serverRemotes.update) and 打开终端, which makes it the target and opens the 终端 page (remoteTerminal).
// State is in serverRemotes (C++).
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page
    signal navigate(int p)
    property string terminalFor: ""  // 打开终端 on a remote that is not the target yet: open once it is
    function openTerminal(rid) {
        if (serverRemotes.targetId === rid) { page.navigate(13); return; }
        page.terminalFor = rid;
        serverRemotes.switchTo(rid);
    }
    function closeOverlays() { addDlg.close(); removeDlg.close(); updateDlg.close(); }
    // screenshot mode: "servers-add" opens the filled add dialog, "servers-remote" switches to the first live remote
    function demo(name) {
        contentY = 0;
        if (name === "servers-add") addDlg.demoFill();
        if (name === "servers-remote") {
            for (let i = 0; i < serverRemotes.remotes.count; ++i) {
                const id = serverRemotes.remotes.idAt(i);
                if (id.length > 0) { serverRemotes.switchTo(id); return; }
            }
        }
    }

    title: "远程服务器"
    subtitle: "管理你自己部署在 VPS 上的服务器版 hx-pxy: 登记后可以切过去, 改它的节点, 出口与中转; 只用本机代理不需要这页\n"
              + (serverRemotes.remote ? "正在管理 「" + serverRemotes.targetName + "」 · 节点, 出口与中转页作用于这台服务器"
                                   : serverRemotes.remotes.count + " 台远程服务器 · 节点, 出口与中转页现在作用于本机")
    actions: [
        InfoTip { anchors.verticalCenter: parent.verticalCenter; label: "了解更多"; text: "本机的 hx-pxyd 是客户端形态, 只管这台电脑; 服务器形态的 hx-pxyd 跑在 VPS 上, 给别的设备做中转和出口。\n"
                + "「切换到此服务器」后, 节点, 出口, 中转三页读写那台服务器, 顶部横幅「返回本机」切回; 远程终端也只在这时出现。\n"
                + "管理请求经本机守护进程转发 (HTTPS + API Key 或 SSH 隧道), 不经过代理流量。" },
        Button { size: "sm"; kind: "ghost"; iconName: "refresh-cw"; text: "刷新并测试"; loading: serverRemotes.loading; onClicked: serverRemotes.refresh() },
        Button { size: "sm"; kind: "primary"; iconName: "plus"; text: "添加服务器"; onClicked: addDlg.openAs("https") }
    ]

    onVisibleChanged: if (visible) serverRemotes.refresh()
    Component.onCompleted: serverRemotes.refresh()
    Connections {
        target: serverRemotes
        function onTargetChanged() {
            if (page.terminalFor.length > 0 && serverRemotes.targetId === page.terminalFor) page.navigate(13);
            page.terminalFor = "";
        }
        function onResult(text, error) { if (error) page.terminalFor = ""; }  // the switch failed
    }

    Banner { Layout.fillWidth: true; shown: serverRemotes.error.length > 0; tone: "error"; text: serverRemotes.error }

    Card {
        Layout.fillWidth: true
        title: "本机"
        subtitle: "桌面上的 hx-pxyd; 远程服务器经它登记与转发, 界面只连它"
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space3
            Rectangle { width: 10; height: 10; radius: 5; color: backend.connected ? Theme.success : Theme.destructive }
            ColumnLayout {
                Layout.fillWidth: true
                spacing: 2
                RowLayout {
                    spacing: Theme.space2
                    Text { text: "本机 hx-pxyd"; color: Theme.foreground; font.pixelSize: Theme.fontBody; font.weight: Font.Medium }
                    Badge { visible: !serverRemotes.remote; text: "当前"; tone: "brand"; dot: true }
                }
                Text { text: backend.settings.effectiveBaseUrl; color: Theme.mutedForeground; font.family: Theme.fontMono; font.pixelSize: Theme.fontSmall }
            }
            Button {
                visible: serverRemotes.remote
                size: "sm"
                kind: "secondary"
                iconName: "house"
                text: "返回本机"
                onClicked: serverRemotes.switchLocal()
            }
        }
    }

    Card {
        Layout.fillWidth: true
        title: "远程服务器"
        subtitle: "服务器形态的 hx-pxyd; 管理请求经本机守护进程转发, 不经过任何代理流量"
        Repeater {
            model: serverRemotes.remotes
            delegate: RemoteRow {
                Layout.fillWidth: true
                onRemoveAsked: (rid, name) => { removeDlg.targetId = rid; removeDlg.title = "删除服务器「" + name + "」"; removeDlg.open(); }
                onUpdateAsked: (rid, name, version) => {
                    updateDlg.targetId = rid;
                    updateDlg.title = "更新服务器「" + name + "」";
                    updateDlg.text = "让远程 hx-pxyd 下载并安装最新版本 (当前 " + (version.length > 0 ? version : "—")
                                     + "); 安装时它会重启, 管理与终端连接会断开片刻, 代理流量由数据面继续承载";
                    updateDlg.open();
                }
                onTerminalAsked: rid => page.openTerminal(rid)
            }
        }
        EmptyState {
            Layout.fillWidth: true
            visible: serverRemotes.remotes.count === 0 && !serverRemotes.loading
            iconName: "hard-drive"
            title: "还没有远程服务器"
            text: "添加一台 hx-pxyd: 经 HTTPS + API Key, 或经 SSH 隧道 (不用在服务器上开公网端口)"
            actionText: "添加服务器"
            actionIcon: "plus"
            onAction: addDlg.openAs("https")
        }
    }

    Text {
        Layout.fillWidth: true
        wrapMode: Text.Wrap
        text: "API Key 由本机守护进程用主密钥加密保存, 只显示掩码, 不写进界面的设置文件。SSH 隧道由守护进程按需打开, 闲置 10 分钟关闭。"
        color: Theme.textFaint
        font.pixelSize: Theme.fontCaption
    }

    AddRemoteDialog { id: addDlg }
    ConfirmDialog {
        id: removeDlg
        property string targetId: ""
        text: "只删除本机的登记与保存的 API Key; 远程服务器上的配置不受影响"
        confirmText: "删除"
        danger: true
        onAccepted: serverRemotes.remove(targetId)
    }
    ConfirmDialog {
        id: updateDlg
        property string targetId: ""
        confirmText: "开始更新"
        onAccepted: serverRemotes.update(targetId)
    }
}

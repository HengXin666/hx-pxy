// 端口映射 (docs/CLIENT_API.md §3.8): SSH local forwards (ssh -N -L) this machine's hx-pxyd runs and watches. The list
// and every status dot come from clientForwards (C++), which follows the SSE topic `forwards` while this page is on
// screen. New / edit (ForwardDialog), switch, restart, delete, and the banner that takes over hand-written systemd
// user units running the same kind of ssh (接管, with rollback when a unit cannot be taken over).
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page
    function closeOverlays() { editDlg.close(); removeDlg.close(); releaseDlg.close(); }
    // screenshot mode: "forwards-edit" opens the filled new-forward dialog
    function demo(name) {
        contentY = 0;
        if (name === "forwards-edit") editDlg.demoFill();
    }
    readonly property var rows: clientForwards.forwards

    title: "端口映射"
    subtitle: rows.count === 0 ? "SSH 本地转发 (ssh -N -L), 由 hx-pxyd 看护"
              : rows.count + " 条 · " + clientForwards.runningCount + " 条运行中" + (clientForwards.failedCount > 0 ? " · " + clientForwards.failedCount + " 条失败" : "")
                + (clientForwards.live ? "" : " · 实时状态未连接")
    actions: [
        Button { size: "sm"; kind: "ghost"; iconName: "refresh-cw"; text: "刷新"; loading: clientForwards.loading; onClicked: clientForwards.refresh() },
        Button { size: "sm"; kind: "primary"; iconName: "plus"; text: "新建映射"; onClicked: editDlg.openFor("") }
    ]

    onVisibleChanged: clientForwards.active = visible
    Component.onCompleted: clientForwards.active = visible
    Component.onDestruction: clientForwards.active = false
    Connections {
        target: backend
        // the daemon came back (restart, update): read the list again; the stream reconnects by itself
        function onConnectedChanged() { if (backend.connected && page.visible) clientForwards.refresh(); }
    }

    Banner { Layout.fillWidth: true; shown: clientForwards.error.length > 0; tone: "error"; text: clientForwards.error }
    Banner {
        Layout.fillWidth: true
        shown: clientForwards.adoptable > 0
        tone: "info"
        title: "发现 " + clientForwards.adoptable + " 个手写的 SSH 转发单元, 一键接管"
        text: clientForwards.adoptNames.join(", ")
              + " · 接管后由 hx-pxyd 运行并在这里显示状态, 单元被停用 (文件不改); 失败的单元会交还并重新启动"
              + (clientForwards.adoptUnsupported > 0 ? " · 另有 " + clientForwards.adoptUnsupported + " 个单元无法接管 (-R, -D, 多个 -L 等)" : "")
        actionText: clientForwards.adopting ? "正在接管…" : "一键接管"
        onAction: clientForwards.adopt()
    }
    Banner {
        Layout.fillWidth: true
        shown: clientForwards.adoptResult.length > 0
        tone: clientForwards.adoptResultError ? "error" : "success"
        title: clientForwards.adoptResultError ? "接管未全部完成" : "接管完成"
        text: clientForwards.adoptResult
        dismissible: true
        onDismissed: clientForwards.dismissAdoptResult()
    }

    Card {
        Layout.fillWidth: true
        title: "映射"
        subtitle: "本机访问「本机」地址, 就等于在 SSH 目标上访问「远端」地址"
        Repeater {
            model: page.rows
            delegate: ForwardRow {
                Layout.fillWidth: true
                onEditAsked: rid => editDlg.openFor(rid)
                onRemoveAsked: (rid, name) => { removeDlg.targetId = rid; removeDlg.title = "删除端口映射「" + name + "」"; removeDlg.open(); }
                onReleaseAsked: (rid, name, unit) => {
                    releaseDlg.targetId = rid;
                    releaseDlg.title = "交还「" + name + "」";
                    releaseDlg.text = "关闭这条映射, 重新启用并启动 systemd 用户单元 " + unit + "; 单元起来后删除这条映射, 起不来则保持原样";
                    releaseDlg.open();
                }
            }
        }
        EmptyState {
            Layout.fillWidth: true
            visible: page.rows.count === 0 && !clientForwards.loading
            iconName: "link"
            title: "还没有端口映射"
            text: "把远端机器的端口映射到本机, 本机访问 127.0.0.1:端口 就等于访问远端"
            actionText: "新建映射"
            actionIcon: "plus"
            onAction: editDlg.openFor("")
        }
    }

    Text {
        Layout.fillWidth: true
        wrapMode: Text.Wrap
        text: "hx-pxyd 为每条打开的映射跑一个 ssh (BatchMode, 读你的 ~/.ssh/config 与 ssh-agent), 只监听本机环回地址; ssh 退出后按 1 秒起翻倍到 60 秒退避重连。数据只经 ssh, 不经代理。"
        color: Theme.textFaint
        font.pixelSize: Theme.fontCaption
    }

    ForwardDialog { id: editDlg }
    ConfirmDialog {
        id: removeDlg
        property string targetId: ""
        text: "停止它的 ssh 并删除这条映射; 本机端口随即不再监听"
        confirmText: "删除"
        danger: true
        onAccepted: clientForwards.remove(targetId)
    }
    ConfirmDialog {
        id: releaseDlg
        property string targetId: ""
        confirmText: "交还"
        onAccepted: clientForwards.release(targetId)
    }
}

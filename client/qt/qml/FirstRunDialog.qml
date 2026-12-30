// 首次向导 (issue #192): opens by itself once, on a first run with no subscription (OverviewPage). Step 1 pastes the
// subscription link (pre-filled when the clipboard holds one; hx-pxyd names it, activates it as the first profile
// and moves its entry group off a node that does not answer). Step 2 picks how this computer goes through it:
// system proxy or TUN, in plain words; in the service role nothing is taken over and the step says so.
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    readonly property var st: backend.status
    property int step: 0
    property bool busy: false
    property string error: ""
    property int way: 0  // 0 system proxy, 1 TUN

    function start() {
        backend.prefs.firstRunShown = true;
        openFresh();
    }
    function openFresh() {
        step = 0;
        busy = false;
        error = "";
        way = 0;
        clip.text = "";
        clip.paste();
        const t = clip.text.trim();
        urlField.text = /^https?:\/\/\S+$/.test(t) ? t : "";
        open();
    }
    // screenshot overview-firstrun: step 1 with a link pasted
    function demo() {
        openFresh();
        urlField.text = "https://sub.example.com/api/v1/client/subscribe?token=…";
    }
    function submit() {
        busy = true;
        error = "";
        backend.addRemoteProfile("", urlField.text.trim(), -1);
    }
    function finish() {
        if (!dlg.st.serviceRole) {
            if (dlg.way === 1) backend.setTun(true);
            else backend.setSystemProxy(true);
        }
        close();
    }
    Connections {
        target: backend
        function onProfileAdded(ok, error) {
            if (!dlg.opened || dlg.step !== 0 || !dlg.busy) return;
            dlg.busy = false;
            if (ok) dlg.step = 1; else dlg.error = error;
        }
    }

    title: step === 0 ? "欢迎使用 hx-pxy" : "订阅已启用"
    text: step === 0 ? "第 1 步, 共 2 步: 粘贴机场给的订阅链接" : "第 2 步, 共 2 步: 让这台电脑走代理"
    iconName: step === 0 ? "cloud" : "shield"
    dialogWidth: 540

    TextEdit { id: clip; visible: false }

    // 第 1 步: 订阅
    ColumnLayout {
        visible: dlg.step === 0
        Layout.fillWidth: true
        spacing: Theme.space2
        Text {
            Layout.fillWidth: true
            text: "在机场网站找「复制订阅链接」或「Clash 订阅」; Clash, base64 和 sing-box 格式都认; 名字和更新间隔都按订阅自带的来"
            color: Theme.mutedForeground
            font.pixelSize: Theme.fontSmall
            wrapMode: Text.Wrap
        }
        TextField {
            id: urlField
            Layout.fillWidth: true
            iconName: "link"
            font.family: Theme.fontMono
            placeholderText: "https://…"
            onAccepted: if (text.trim().length > 0 && !dlg.busy) dlg.submit()
        }
        Banner { Layout.fillWidth: true; shown: dlg.error.length > 0; tone: "error"; text: dlg.error }
        Text {
            Layout.fillWidth: true
            text: "只有本地 YAML 文件? 关掉向导, 去「配置」页导入"
            color: Theme.textFaint
            font.pixelSize: Theme.fontSmall
            wrapMode: Text.Wrap
        }
    }

    // 第 2 步: 接管方式
    ColumnLayout {
        visible: dlg.step === 1
        Layout.fillWidth: true
        spacing: Theme.space3
        Text {
            Layout.fillWidth: true
            text: "节点已经就绪, 第一个节点不通时会自动换到能通的; 现在选程序怎么走代理, 之后在概览随时可改"
            color: Theme.mutedForeground
            font.pixelSize: Theme.fontSmall
            wrapMode: Text.Wrap
        }
        Text {
            visible: dlg.st.serviceRole
            Layout.fillWidth: true
            text: "这台机器是服务角色: hx-pxy 不改系统代理也不开 TUN, 只在 127.0.0.1:" + dlg.st.mixedPort
                  + " 提供代理, 程序手动填这个地址就走代理; 要接管整台电脑, 到概览切到桌面代理"
            color: Theme.foreground
            font.pixelSize: Theme.fontBody
            wrapMode: Text.Wrap
        }
        SegmentedControl {
            visible: !dlg.st.serviceRole
            model: [{ text: "系统代理 (推荐)", icon: "monitor" }, { text: "TUN 全局接管", icon: "shield" }]
            currentIndex: dlg.way
            onActivated: i => {
                dlg.way = i;
                currentIndex = Qt.binding(() => dlg.way);
            }
        }
        Text {
            visible: !dlg.st.serviceRole
            Layout.fillWidth: true
            text: dlg.way === 0
                  ? "浏览器和大多数程序会走代理; 关掉 hx-pxy 时还原桌面原来的设置"
                  : dlg.st.tunAvailable
                    ? "接管全部流量, 连不认系统代理的程序 (终端, 游戏) 也走代理"
                    : "TUN 现在用不了: " + (dlg.st.tunReasonText || "暂不可用") + "; 先用系统代理, 之后在 设置 → TUN 授权"
            color: dlg.way === 1 && !dlg.st.tunAvailable ? Theme.warning : Theme.mutedForeground
            font.pixelSize: Theme.fontSmall
            wrapMode: Text.Wrap
        }
    }

    buttons: [
        Button {
            text: dlg.step === 0 ? "以后再说" : "暂不接管"
            kind: "ghost"
            visible: dlg.step === 0 || !dlg.st.serviceRole
            onClicked: dlg.close()
        },
        Button {
            visible: dlg.step === 0
            text: "添加"
            kind: "primary"
            loading: dlg.busy
            enabled: !dlg.busy && urlField.text.trim().length > 0
            onClicked: dlg.submit()
        },
        Button {
            visible: dlg.step === 1
            text: dlg.st.serviceRole ? "知道了" : "完成"
            kind: "primary"
            enabled: dlg.st.serviceRole || dlg.way === 0 || dlg.st.tunAvailable
            onClicked: dlg.finish()
        }
    ]
}

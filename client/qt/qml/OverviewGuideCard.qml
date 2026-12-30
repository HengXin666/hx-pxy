// 概览 · 开始使用: a three step checklist for a first run (导入订阅 → 打开系统代理或 TUN → 确认出口 IP). Each
// step ticks itself from live state; the card goes away once all three are done, or for good with 不再显示
// (UiPrefs guideDismissed). It waits a moment after connecting so a slow first load does not flash it.
import QtQuick
import QtQuick.Layouts
import HxUi

Card {
    id: card
    property bool exitKnown: false  // the 出口 IP card has an answer through the proxy
    property bool demo: false       // screenshot overview-guide: a first run with only step 1 done
    signal openProfiles()
    signal checkExit()

    readonly property var st: backend.status
    readonly property bool live: backend.connected && st.valid
    readonly property bool hasProfile: backend.profiles.count > 0 && backend.profiles.activeName.length > 0
    readonly property bool takenOver: st.systemProxyEnabled || st.tunEnabled
    readonly property var done: demo ? [true, false, false] : [hasProfile, takenOver, takenOver && exitKnown]
    readonly property bool allDone: done[0] && done[1] && done[2]
    property bool settled: false

    onLiveChanged: if (live) settleTimer.restart(); else settled = false
    Component.onCompleted: if (live) settleTimer.restart()
    Timer { id: settleTimer; interval: 1500; onTriggered: card.settled = true }

    visible: demo || (live && settled && !allDone && !backend.prefs.guideDismissed)
    variant: "outline"
    title: "开始使用"
    subtitle: "三步让这台电脑走代理; 做完这张卡片会自己消失"
    actions: [
        IconButton {
            iconName: "x"
            tip: "不再显示"
            onClicked: backend.prefs.guideDismissed = true
        }
    ]

    // one checklist row: number or tick, what to do, why, and the button that does it
    component Step: RowLayout {
        id: step
        property int n
        property bool ok
        property bool current
        property string title
        property string text
        default property alias buttons: btns.data
        Layout.fillWidth: true
        spacing: Theme.space3
        opacity: ok || current ? 1 : 0.6
        Rectangle {
            Layout.alignment: Qt.AlignTop
            implicitWidth: 28
            implicitHeight: 28
            radius: height / 2
            color: step.ok ? Theme.successSoft : step.current ? Theme.brandSoft : Theme.muted
            Icon {
                visible: step.ok
                anchors.centerIn: parent
                name: "check"
                size: 14
                color: Theme.success
            }
            Text {
                visible: !step.ok
                anchors.centerIn: parent
                text: step.n
                color: step.current ? Theme.brand : Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
                font.weight: Font.DemiBold
            }
        }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: 2
            Text {
                Layout.fillWidth: true
                text: step.title
                color: step.ok ? Theme.mutedForeground : Theme.foreground
                font.pixelSize: Theme.fontBody
                font.weight: Font.Medium
                font.strikeout: step.ok
                elide: Text.ElideRight
            }
            Text {
                Layout.fillWidth: true
                text: step.text
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
                wrapMode: Text.Wrap
            }
        }
        Row { id: btns; visible: !step.ok; spacing: Theme.space2; Layout.alignment: Qt.AlignVCenter }
    }

    Step {
        n: 1
        ok: card.done[0]
        current: !card.done[0]
        title: "导入订阅"
        text: "粘贴机场给的 Clash 订阅链接, 或导入本地 YAML; 节点和规则都从这里来"
        Button { size: "sm"; kind: "primary"; iconName: "plus"; text: "去导入"; onClicked: card.openProfiles() }
    }
    Step {
        n: 2
        ok: card.done[1]
        current: card.done[0] && !card.done[1]
        title: "打开系统代理或 TUN"
        text: "系统代理: 浏览器等大多数程序走代理; TUN: 接管所有程序 (含终端, 游戏), 第一次要授权"
        Button {
            size: "sm"
            kind: card.done[0] ? "primary" : "secondary"
            text: "开系统代理"
            enabled: card.done[0]
            onClicked: backend.setSystemProxy(true)
        }
        Button {
            size: "sm"
            kind: "secondary"
            text: "开 TUN"
            enabled: card.done[0] && card.st.tunAvailable
            tip: card.st.tunAvailable ? "" : (card.st.tunReasonText || "TUN 暂不可用") + "; 可在 设置 → TUN 授权 处理"
            onClicked: backend.setTun(true)
        }
    }
    Step {
        n: 3
        ok: card.done[2]
        current: card.done[1] && !card.done[2]
        title: "看出口 IP"
        text: "下面「出口 IP」卡片显示的是网站看到的地址; 显示成代理节点所在地就说明通了"
        Button { size: "sm"; kind: card.done[1] ? "primary" : "secondary"; iconName: "refresh-cw"; text: "查一次"; enabled: card.done[1]; onClicked: card.checkExit() }
    }
}

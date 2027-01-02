// 设置 > 网速抽样 (docs/CLIENT_API.md §3.14): hx-pxyd's background speed sampler (off by default), 按流量计费, the
// budget and the traffic the sampler spent in it, and where it stands. Hidden against a hx-pxyd without the sampler.
//   SpeedSamplerSettings {}
import QtQuick
import QtQuick.Layouts
import HxUi
import HxPxy.Backend

ColumnLayout {
    id: root
    readonly property QtObject daemon: backend
    readonly property var v: sampler.view
    readonly property var budgets: (v.budgetChoices || []).map(c => c.mb)
    Layout.fillWidth: true
    spacing: Theme.space2

    SpeedSampler {
        id: sampler
        backend: root.daemon
        active: root.visible && root.daemon.connected
    }

    SectionTitle { text: "网速抽样"; iconName: "gauge"; visible: sampler.loaded }
    Card {
        visible: sampler.loaded
        spacing: Theme.space4
        SettingRow {
            iconName: "activity"
            title: "自动抽样测网速"
            text: "后台隔一阵给延迟最低的节点测一次网速, 看板的网速列和智能选配用它"
            InfoTip {
                text: "约每 20 分钟最多测一个节点, 每次只测一个目的地, 最多 2 MB, 不测视频; 你测延迟或网速时先让路\n"
                      + "默认关闭: 测速走的是你的订阅流量; 关掉后看板的网速只来自你点的 测一下"
            }
            ToggleSwitch {
                enabled: root.daemon.connected && !sampler.busy
                checked: !!root.v.on
                onToggled: {
                    sampler.setOn(checked);
                    checked = Qt.binding(() => !!root.v.on);
                }
            }
        }
        SettingRow {
            iconName: "wifi"
            divider: true
            title: "按流量计费"
            text: "手机热点或按流量计费的网络打开它, 自动抽样就停下"
            InfoTip { text: "hx-pxyd 不读系统的计量连接状态, 由你在这里标; 手动点的 测一下 不受影响" }
            ToggleSwitch {
                enabled: root.daemon.connected && !sampler.busy
                checked: !!root.v.metered
                onToggled: {
                    sampler.setMetered(checked);
                    checked = Qt.binding(() => !!root.v.metered);
                }
            }
        }
        SettingRow {
            iconName: "timer"
            divider: true
            title: root.v.monthly ? "每月预算" : "每天预算"
            text: (root.v.budgetNote || "").length > 0 ? root.v.budgetNote
                  : "自动抽样" + (root.v.monthly ? "一个月" : "一天") + "最多用这么多流量, 用完就停到" + (root.v.monthly ? "下个月" : "第二天")
            InfoTip {
                visible: !!root.v.monthly
                text: "按订阅: 当前订阅每月总额的 1% (100 GB 的订阅是 1 GB), 读不到总额时 500 MB\n"
                      + "只算自动抽样; 你手动点的 测一下 不占这份预算, 但都记在下面的测速流量里"
            }
            SegmentedControl {
                size: "sm"
                enabled: root.daemon.connected && !sampler.busy
                model: (root.v.budgetChoices || []).map(c => c.label)
                currentIndex: root.budgets.indexOf(root.v.budgetMB)
                onActivated: i => {
                    sampler.setBudgetMB(root.budgets[i]);
                    currentIndex = Qt.binding(() => root.budgets.indexOf(root.v.budgetMB));
                }
            }
        }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: Theme.space1
            RowLayout {
                Layout.fillWidth: true
                Text {
                    Layout.fillWidth: true
                    text: root.v.usedText || ""
                    color: Theme.foreground
                    font.pixelSize: Theme.fontSmall
                }
                Text {
                    text: Math.round((root.v.usedRatio || 0) * 100) + "%"
                    color: Theme.mutedForeground
                    font.family: Theme.fontMono
                    font.pixelSize: Theme.fontSmall
                }
            }
            ProgressBar {
                Layout.fillWidth: true
                value: root.v.usedRatio || 0
                tone: (root.v.usedRatio || 0) >= 1 ? "danger" : (root.v.usedRatio || 0) >= 0.8 ? "warning" : "brand"
            }
            Text {
                Layout.fillWidth: true
                Layout.topMargin: Theme.space1
                visible: text.length > 0
                text: root.v.trafficText || ""
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
                wrapMode: Text.Wrap
            }
        }
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space3
            Text {
                Layout.fillWidth: true
                text: sampler.error.length > 0 ? sampler.error : root.v.stateText || ""
                color: sampler.error.length > 0 ? Theme.destructive : Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
                wrapMode: Text.Wrap
            }
            Button {
                size: "sm"
                kind: "secondary"
                iconName: "play"
                text: "现在抽一次"
                enabled: root.daemon.connected && !!root.v.on && !root.v.running
                onClicked: sampler.runNow()
            }
        }
    }
}

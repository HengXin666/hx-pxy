// 设置 > IP 质量: the daemon's automatic IP audit (switch, cadence, where it stands) and how many nodes each class
// group holds; the groups themselves are on 代理 like any other group
//   IpAuditSettings {}
import QtQuick
import QtQuick.Layouts
import HxUi

ColumnLayout {
    id: root
    readonly property var ia: backend.ipAudit
    readonly property var hours: [6, 12, 24, 48]
    Layout.fillWidth: true
    spacing: Theme.space2

    Timer {
        interval: 5000
        repeat: true
        running: root.visible && backend.connected
        triggeredOnStart: true
        onTriggered: root.ia.loadAuto()
    }

    RowLayout {
        Layout.fillWidth: true
        Layout.topMargin: Theme.space3
        spacing: Theme.space2
        Icon { name: "shield-check"; size: 16; color: Theme.brand }
        Text { text: "IP 质量"; color: Theme.foreground; font.pixelSize: Theme.fontBody + 1; font.weight: Font.DemiBold }
        Item { Layout.fillWidth: true }
    }
    Card {
        spacing: Theme.space4
        SettingRow {
            iconName: "activity"
            title: "自动验货"
            text: "后台给每个节点看一次出口, 同一出口只验一次, 测速时暂停"
            InfoTip {
                text: "每个节点经自己发 1 个请求拿出口 IP; 每个独立出口约 30 个请求查类型, 信誉, AI 与流媒体, 结果按出口缓存\n"
                      + "按结果自动建 5 个组: 住宅干净, 机房干净, AI 可用, 流媒体可用, 已污染; 规则可以直接指向它们"
            }
            ToggleSwitch {
                enabled: backend.connected
                checked: root.ia.autoOn
                onToggled: {
                    root.ia.setAuto(checked);
                    checked = Qt.binding(() => root.ia.autoOn);
                }
            }
        }
        SettingRow {
            iconName: "timer"
            divider: true
            title: "重验周期"
            text: "节点多久再看一次出口; 出口报告超过这个时间才重验"
            SegmentedControl {
                size: "sm"
                enabled: backend.connected && root.ia.autoOn
                model: root.hours.map(h => h + " 小时")
                currentIndex: Math.max(0, root.hours.indexOf(root.ia.autoHours))
                onActivated: i => {
                    root.ia.setAutoHours(root.hours[i]);
                    currentIndex = Qt.binding(() => Math.max(0, root.hours.indexOf(root.ia.autoHours)));
                }
            }
        }
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space3
            Text {
                Layout.fillWidth: true
                text: root.ia.error.length > 0 ? root.ia.error : root.ia.autoText
                color: root.ia.error.length > 0 ? Theme.destructive : Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
                wrapMode: Text.Wrap
            }
            Button {
                size: "sm"
                kind: "secondary"
                iconName: "refresh-cw"
                text: "现在检查"
                enabled: backend.connected && root.ia.autoOn
                onClicked: root.ia.runAutoNow()
            }
        }
        Flow {
            Layout.fillWidth: true
            spacing: Theme.space2
            visible: root.ia.classes.length > 0
            Repeater {
                model: root.ia.classes
                Badge {
                    required property var modelData
                    text: modelData.group + " " + modelData.count
                    tone: modelData.id === "polluted" ? (modelData.count > 0 ? "danger" : "neutral")
                                                      : (modelData.count > 0 ? "success" : "neutral")
                }
            }
        }
    }
}

// 出口 (docs/CLIENT_UNIFY.md §7): hx-pxy's own proxy groups (members, type, current pick, 串联 / 并联, how they
// test), the interface Mihomo dials out of, and the site aliases with their scope. All state is in serverGroups /
// serverEgress (C++); this page shows it and forwards clicks.
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page
    function closeOverlays() { groupDlg.close(); confirm.close(); }
    function refresh() { serverGroups.refresh(); serverEgress.refresh(); }
    // screenshot mode: "exit" expands the first group with members, "exit-dialog" opens the create dialog
    property string demoName: ""
    Connections {
        target: serverGroups.groups
        function onCountChanged() { if (page.demoName.length > 0) page.demo(page.demoName); }
    }
    function demo(name) {
        demoName = name;
        for (let i = 0; i < serverGroups.groups.count; ++i) serverGroups.setExpanded(serverGroups.groups.idAt(i), name === "exit" && i === 1);
        if (name === "exit-dialog") groupDlg.openNew(backend.groups.count > 0 ? "CLAUDE" : "");
    }

    title: "出口"
    subtitle: serverGroups.groups.count + " 个代理组 · " + (serverEgress.bound.length > 0 ? "出站网卡 " + serverEgress.bound : "未绑定出站网卡")
    actions: [
        Button { size: "sm"; kind: "ghost"; iconName: "refresh-cw"; text: "刷新"; loading: serverGroups.loading || serverEgress.loading; onClicked: page.refresh() },
        Button { size: "sm"; kind: "primary"; iconName: "plus"; text: "新建代理组"; onClicked: groupDlg.openNew() }
    ]

    onVisibleChanged: if (visible) refresh()
    Component.onCompleted: refresh()

    Banner { Layout.fillWidth: true; shown: serverGroups.error.length > 0; tone: "error"; text: serverGroups.error }
    Banner { Layout.fillWidth: true; shown: serverEgress.error.length > 0; tone: "error"; text: serverEgress.error }

    Card {
        Layout.fillWidth: true
        title: "代理组"
        subtitle: "中转监听器与站点别名用这些组出网; 名字不能和当前配置里的组或节点相同"

        Repeater {
            model: serverGroups.groups
            delegate: Collapsible {
                id: grp
                required property string rowId
                required property string name
                required property string typeText
                required property string strategyText
                required property bool enabled
                required property bool selectable
                required property string sourceText
                required property string parallelText
                required property string chainText
                required property string checkText
                required property int index
                required property var model
                Layout.fillWidth: true
                title: name
                subtitle: strategyText + " · " + sourceText
                iconName: "layers"
                autoToggle: false
                expanded: model.expanded === true
                onToggled: want => serverGroups.setExpanded(rowId, want)
                opacity: enabled ? 1 : 0.6
                trailing: [
                    Badge { text: grp.typeText; tone: grp.typeText === "住宅" ? "brand" : "neutral" },
                    Badge { visible: grp.chainText.length > 0; text: grp.chainText; tone: "info"; iconName: "link" },
                    Badge { visible: grp.parallelText.length > 0; text: grp.parallelText; tone: "info"; iconName: "git-branch" },
                    ToggleSwitch {
                        checked: grp.enabled
                        onToggled: serverGroups.setEnabled(grp.rowId, checked)
                        Tooltip { shown: parent.hovered; text: grp.enabled ? "停用这个组" : "启用这个组" }
                    },
                    IconButton {
                        iconName: "trash-2"; size: 26; iconSize: 14; tip: "删除"
                        onClicked: { confirm.groupId = grp.rowId; confirm.text = "删除代理组「" + grp.name + "」? 仍被监听器使用的组会被拒绝"; confirm.open(); }
                    }
                ]

                RowLayout {
                    Layout.fillWidth: true
                    spacing: Theme.space3
                    Icon { name: "timer"; size: 13; color: Theme.mutedForeground }
                    Text { text: grp.checkText; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
                    Text {
                        Layout.fillWidth: true
                        horizontalAlignment: Text.AlignRight
                        elide: Text.ElideRight
                        text: grp.model.memberCount === undefined ? "正在读取成员…"
                            : grp.model.memberCount + " 个成员" + ((grp.model.nowLabel ?? "").length > 0 ? " · 当前 " + grp.model.nowLabel : "")
                        color: Theme.mutedForeground
                        font.pixelSize: Theme.fontSmall
                    }
                }
                Flow {
                    Layout.fillWidth: true
                    spacing: Theme.space2
                    Repeater {
                        model: grp.model.members ?? []
                        delegate: Tag {
                            required property var modelData
                            text: modelData.label
                            selected: modelData.name === grp.model.now
                            enabled: grp.selectable
                            onClicked: serverGroups.select(grp.rowId, modelData.name)
                        }
                    }
                }
                Text {
                    visible: !grp.selectable && (grp.model.memberCount ?? 0) > 0
                    text: "这个组自己挑成员, 不能手动选择"
                    color: Theme.textFaint
                    font.pixelSize: Theme.fontCaption
                }
            }
        }
        EmptyState {
            Layout.fillWidth: true
            visible: serverGroups.groups.count === 0 && !serverGroups.loading
            iconName: "layers"
            title: "还没有代理组"
            text: "从节点池的订阅或其他组建一个组, 再给中转监听器用"
            actionText: "新建代理组"
            actionIcon: "plus"
            onAction: groupDlg.openNew()
        }
    }

    Card {
        Layout.fillWidth: true
        title: "出站网卡"
        subtitle: "宿主机开着 TUN 时, Mihomo 绑定默认路由的物理网卡出网, 绕开 TUN; 守护进程每 10 秒跟随一次"
        KeyValueRow {
            Layout.fillWidth: true
            key: "当前绑定"
            mono: serverEgress.bound.length > 0
            value: !serverEgress.dataplaneRunning ? "数据面未运行"
                 : serverEgress.bound.length > 0 ? serverEgress.bound : "未绑定 (宿主机没有 TUN, 按系统路由出网)"
        }
        Repeater {
            model: serverEgress.interfaces
            delegate: RowLayout {
                id: nic
                required property string name
                required property string kindText
                required property bool up
                required property string addresses
                required property bool bound
                Layout.fillWidth: true
                spacing: Theme.space3
                Rectangle { width: 8; height: 8; radius: 4; color: nic.up ? Theme.success : Theme.textFaint }
                Text { Layout.preferredWidth: 140; text: nic.name; color: Theme.foreground; font.family: Theme.fontMono; font.pixelSize: Theme.fontSmall; elide: Text.ElideRight }
                Item { Layout.preferredWidth: 64; implicitHeight: kind.implicitHeight; Badge { id: kind; text: nic.kindText; tone: "neutral" } }
                Text { Layout.fillWidth: true; text: nic.addresses.length > 0 ? nic.addresses : "无地址"; color: Theme.mutedForeground; font.family: Theme.fontMono; font.pixelSize: Theme.fontSmall; elide: Text.ElideRight }
                Badge { visible: nic.bound; text: "出站"; tone: "success"; dot: true }
            }
        }
    }

    Card {
        Layout.fillWidth: true
        title: "站点别名"
        subtitle: "可复用的网站集合; 每个代理组在 Web 控制台里选择命中后直连, 阻断或转到别的组"
        Banner {
            Layout.fillWidth: true
            tone: "info"
            text: "只作用于绑定到代理组的入站流量 (中转监听器, 共享入口); TUN 与系统代理的流量按当前配置的规则走, 不受站点别名影响"
        }
        Repeater {
            model: serverEgress.aliases
            delegate: SettingRow {
                id: alias
                required property string rowId
                required property string name
                required property bool enabled
                required property int priority
                required property int ruleCount
                required property string matchText
                required property string usedBy
                required property int index
                Layout.fillWidth: true
                divider: index > 0
                iconName: "list"
                title: name + "  ·  优先级 " + priority + "  ·  " + ruleCount + " 项"
                text: matchText + "\n" + usedBy
                ToggleSwitch { checked: alias.enabled; onToggled: serverEgress.setAliasEnabled(alias.rowId, checked) }
            }
        }
        Text {
            visible: serverEgress.aliases.count === 0 && !serverEgress.loading
            text: "还没有站点别名"
            color: Theme.mutedForeground
            font.pixelSize: Theme.fontSmall
        }
    }

    GroupDialog { id: groupDlg }
    ConfirmDialog {
        id: confirm
        property string groupId: ""
        title: "删除代理组"
        confirmText: "删除"
        danger: true
        onAccepted: serverGroups.remove(groupId)
    }
}

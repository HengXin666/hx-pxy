// 节点: the daemon's own node pool (docs/CLIENT_UNIFY.md §7, U3), separate from the Verge-style profiles.
// Sources as chips (refresh / remove), the pool as a table with state and latency, 全部检测, and 添加节点
// (share links / YAML, or an SSH server). The 住宅 tab lists residential channels and providers (ResidentialView).
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Page {
    id: page
    property int tab: 0  // 0 节点池, 1 住宅
    readonly property bool pool: tab === 0
    function closeOverlays() { addDlg.close(); confirm.close(); residentialView.closeOverlays(); }
    function demo(name) { showTab(name === "nodes" ? 0 : 1); residentialView.demo(name); }
    function showTab(t) {
        tab = t;
        if (t === 1) serverResidential.refresh();
    }

    scrollable: false
    title: "节点"
    subtitle: pool ? serverNodes.nodes.count + " 个节点 · " + serverNodes.nodes.healthy + " 个可用 · " + serverNodes.sources.length + " 个来源"
                   : serverResidential.channels.count + " 个住宅渠道 · " + serverResidential.providers.count + " 个供应商"
    actions: [
        Button {
            size: "sm"; kind: "ghost"; iconName: "refresh-cw"; text: "刷新"
            loading: page.pool ? serverNodes.loading : serverResidential.loading
            onClicked: page.pool ? serverNodes.refresh() : serverResidential.refresh()
        },
        Button {
            visible: page.pool
            size: "sm"; kind: "secondary"; iconName: "gauge"; text: "全部检测"
            loading: serverNodes.checking
            enabled: serverNodes.nodes.count > 0 && !serverNodes.checking
            tip: "经数据面对每个节点做一次真实 HTTP 检测"
            onClicked: serverNodes.checkAll()
        },
        Button { visible: page.pool; size: "sm"; kind: "secondary"; iconName: "terminal"; text: "SSH"; tip: "把能 SSH 登录的服务器加成节点"; onClicked: addDlg.openAs("ssh") },
        Button { visible: page.pool; size: "sm"; kind: "primary"; iconName: "plus"; text: "添加"; tip: "粘贴分享链接或 Clash YAML"; onClicked: addDlg.openAs("links") }
    ]

    onVisibleChanged: if (visible) { serverNodes.refresh(); if (!pool) serverResidential.refresh(); }
    Component.onCompleted: { serverNodes.refresh(); serverResidential.refresh(); }

    TabBar {
        Layout.fillWidth: true
        model: [{ text: "节点池", icon: "server", count: serverNodes.nodes.count },
                { text: "住宅", icon: "house", count: serverResidential.channels.count }]
        currentIndex: page.tab
        onActivated: i => page.showTab(i)
    }

    Banner { Layout.fillWidth: true; shown: page.pool && serverNodes.error.length > 0; tone: "error"; text: serverNodes.error }

    ResidentialView {
        id: residentialView
        Layout.fillWidth: true
        Layout.fillHeight: true
        visible: !page.pool
    }

    Flow {
        Layout.fillWidth: true
        spacing: Theme.space2
        visible: page.pool && serverNodes.sources.length > 0
        Repeater {
            model: serverNodes.sources
            delegate: Rectangle {
                id: chip
                required property var modelData
                implicitWidth: chipRow.implicitWidth + Theme.space3 * 2
                implicitHeight: 30
                radius: Theme.radiusMd
                color: Theme.muted
                border.color: modelData.failures > 0 ? Theme.destructive : Theme.border
                RowLayout {
                    id: chipRow
                    anchors.centerIn: parent
                    spacing: Theme.space2
                    Icon { name: chip.modelData.type === "inline" ? "file-text" : "cloud"; size: 13; color: Theme.mutedForeground }
                    Text { text: chip.modelData.name; color: Theme.foreground; font.pixelSize: Theme.fontSmall }
                    IconButton { iconName: "refresh-cw"; size: 22; iconSize: 12; tip: "重新拉取"; onClicked: serverNodes.refreshSource(chip.modelData.id) }
                    IconButton {
                        iconName: "trash-2"; size: 22; iconSize: 12; tip: "删除这个来源"
                        onClicked: { confirm.sourceId = chip.modelData.id; confirm.text = "删除来源「" + chip.modelData.name + "」及只属于它的节点?"; confirm.open(); }
                    }
                }
            }
        }
    }

    Card {
        Layout.fillWidth: true
        Layout.fillHeight: true
        visible: page.pool
        fillContent: true
        padding: 0

        ListView {
            id: list
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            visible: count > 0
            boundsBehavior: Flickable.StopAtBounds
            model: serverNodes.nodes
            B.ScrollBar.vertical: ScrollBar {}
            header: RowLayout {
                width: list.width
                height: 34
                spacing: Theme.space3
                Item { Layout.preferredWidth: Theme.space2 }
                Text { Layout.fillWidth: true; text: "名称"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
                Text { Layout.preferredWidth: 90; text: "协议"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
                Text { Layout.preferredWidth: 160; text: "来源"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
                Text { Layout.preferredWidth: 70; text: "状态"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
                Text { Layout.preferredWidth: 80; text: "延迟"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
                Item { Layout.preferredWidth: Theme.space2 }
            }
            delegate: Rectangle {
                id: row
                required property string name
                required property string protocol
                required property string sources
                required property string state
                required property string stateText
                required property int latency
                required property string error
                required property int index
                width: list.width
                height: 40
                color: hover.hovered ? Theme.muted : "transparent"
                HoverHandler { id: hover }
                Rectangle { anchors.top: parent.top; width: parent.width; height: 1; color: Theme.border; visible: row.index > 0 }
                RowLayout {
                    anchors.fill: parent
                    spacing: Theme.space3
                    Item { Layout.preferredWidth: Theme.space2 }
                    Text { Layout.fillWidth: true; text: row.name; color: Theme.foreground; font.pixelSize: Theme.fontBody; elide: Text.ElideRight }
                    Text { Layout.preferredWidth: 90; text: row.protocol; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall; font.family: Theme.fontMono }
                    Text { Layout.preferredWidth: 160; text: row.sources; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall; elide: Text.ElideRight }
                    Badge {
                        Layout.preferredWidth: 70
                        text: row.stateText
                        tone: row.state === "healthy" ? "success" : row.state === "degraded" ? "warning"
                            : row.state === "quarantined" ? "danger" : "neutral"
                    }
                    LatencyPill {
                        Layout.preferredWidth: 80
                        size: "sm"
                        delay: row.latency > 0 ? row.latency : row.state === "quarantined" ? -1 : 0
                        tip: row.error.length > 0 ? row.error : "全部检测会刷新延迟"
                    }
                    Item { Layout.preferredWidth: Theme.space2 }
                }
            }
        }
        Item {
            Layout.fillWidth: true
            Layout.fillHeight: true
            visible: list.count === 0 && !serverNodes.loading
            EmptyState {
                anchors.centerIn: parent
                iconName: "server"
                title: "节点池是空的"
                text: "粘贴分享链接, 或把能 SSH 登录的服务器加成节点"
                actionText: "添加节点"
                actionIcon: "plus"
                onAction: addDlg.openAs("links")
            }
        }
    }

    AddNodeDialog { id: addDlg }
    ConfirmDialog {
        id: confirm
        property string sourceId: ""
        title: "删除来源"
        confirmText: "删除"
        danger: true
        onAccepted: serverNodes.removeSource(sourceId)
    }
}

// 节点: the daemon's own node pool (docs/CLIENT_UNIFY.md §7, U3), separate from the Verge-style profiles.
// One folded row per source (subscription, scraped pool, manual) with its counts; opening a row (or searching)
// lists its nodes a page at a time as the list scrolls, so a pool of thousands never loads at once. 检测已展开,
// 添加节点 (share links / YAML, or an SSH server). The 住宅 tab lists residential channels and providers.
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Page {
    id: page
    property int tab: 0  // 0 节点池, 1 住宅, 2 清理
    readonly property bool pool: tab === 0
    readonly property bool cleanup: tab === 2
    function closeOverlays() { addDlg.close(); confirm.close(); residentialView.closeOverlays(); cleanupView.closeOverlays(); }
    function demo(name) {
        if (name.startsWith("nodes-cleanup")) { showTab(2); cleanupView.demo(name); return; }
        showTab(name === "nodes" ? 0 : 1);
        residentialView.demo(name);
        if (serverNodes.openSource.length > 0) serverNodes.toggleSource(serverNodes.openSource);  // folded, as on open
    }
    // nodes-open: the biggest source opened, its first page listed
    function demoOpen() {
        let best = null;
        for (const s of serverNodes.sources) if (!best || s.total > best.total) best = s;
        if (best) serverNodes.toggleSource(best.id);
    }
    // screenshot: the 添加 dialog (share links / Clash YAML)
    function demoAdd() { addDlg.openAs("links"); }
    function showTab(t) {
        tab = t;
        if (t === 1) serverResidential.refresh();
        if (t === 2) nodeCleanup.loadTombstones();
    }

    scrollable: false
    title: "节点池"
    subtitle: cleanup ? "清理连续探测失败或已退役的节点" + (nodeCleanup.tombstones.length > 0 ? " · 已删除 " + nodeCleanup.tombstones.length + " 个" : "")
            : pool ? serverNodes.sources.length + " 个来源" + (serverNodes.inventory >= 0 ? " · 库存 " + serverNodes.inventory + " 个 (含已退役)" : "")
                   : serverResidential.channels.count + " 个住宅渠道 · " + serverResidential.providers.count + " 个供应商"
    actions: [
        Button {
            size: "sm"; kind: "ghost"; iconName: "refresh-cw"; text: "刷新"
            visible: !page.cleanup
            loading: page.pool ? serverNodes.loading : serverResidential.loading
            onClicked: page.pool ? serverNodes.refresh() : serverResidential.refresh()
        },
        Button {
            visible: page.pool
            size: "sm"; kind: "secondary"; iconName: "gauge"
            loading: serverNodes.checking
            text: "检测已列出"
            enabled: serverNodes.nodes.count > 0 && !serverNodes.checking
            tip: "经数据面对已展开 (或搜到) 并加载出来的 " + serverNodes.nodes.count + " 个节点各做一次真实 HTTP 检测"
            onClicked: serverNodes.checkAll()
        },
        Button { visible: page.pool; size: "sm"; kind: "secondary"; iconName: "terminal"; text: "SSH"; tip: "把能 SSH 登录的服务器加成节点"; onClicked: addDlg.openAs("ssh") },
        Button { visible: page.pool; size: "sm"; kind: "primary"; iconName: "plus"; text: "添加"; tip: "粘贴分享链接或 Clash YAML"; onClicked: addDlg.openAs("links") }
    ]

    onVisibleChanged: if (visible) { serverNodes.refresh(); if (!pool) serverResidential.refresh(); }
    Component.onCompleted: { serverNodes.refresh(); serverResidential.refresh(); }

    TabBar {
        Layout.fillWidth: true
        model: [{ text: "节点池", icon: "server", count: serverNodes.sources.length },
                { text: "住宅", icon: "house", count: serverResidential.channels.count },
                nodeCleanup.hasPlan && !nodeCleanup.confirmed ? { text: "清理", icon: "trash-2", count: nodeCleanup.removableCount }
                                                               : { text: "清理", icon: "trash-2" }]
        currentIndex: page.tab
        onActivated: i => page.showTab(i)
    }

    Text {
        Layout.fillWidth: true
        visible: !page.cleanup
        wrapMode: Text.WordWrap
        color: Theme.mutedForeground
        font.pixelSize: Theme.fontSmall
        text: page.pool
              ? "节点 = 守护进程自己收的出口线路, 来自订阅, 节点池 (抓来的公开代理) 和手动添加, 按来源一行收起; 中转的代理服务和出口规则从这里挑节点; 本机上网走哪个节点在「代理」页选"
              : "住宅 = 住宅代理平台的渠道与供应商, 出口是真实家庭宽带 IP; 中转的统一入口用它们做 resi 出口"
    }

    Banner { Layout.fillWidth: true; shown: page.pool && serverNodes.error.length > 0; tone: "error"; text: serverNodes.error }

    ResidentialView {
        id: residentialView
        Layout.fillWidth: true
        Layout.fillHeight: true
        visible: page.tab === 1
    }

    NodeCleanupView {
        id: cleanupView
        Layout.fillWidth: true
        Layout.fillHeight: true
        visible: page.cleanup
    }

    SearchField {
        id: searchField
        Layout.fillWidth: true
        visible: page.pool
        size: "sm"
        placeholderText: "搜索全部来源的节点 (名称或指纹)"
        onTextChanged: searchTimer.restart()
        Timer { id: searchTimer; interval: 300; onTriggered: serverNodes.search = searchField.text }
    }

    Card {
        Layout.fillWidth: true
        Layout.fillHeight: true
        visible: page.pool
        fillContent: true
        padding: 0

        // searching: one flat result list across sources
        NodeList {
            Layout.fillWidth: true
            Layout.fillHeight: true
            visible: serverNodes.search.length > 0
            caption: "搜到 " + serverNodes.listTotal + " 个"
        }

        // otherwise one folded row per source; the open one lists its nodes underneath
        ListView {
            id: sourceList
            Layout.fillWidth: true
            Layout.fillHeight: true
            visible: serverNodes.search.length === 0 && count > 0
            clip: true
            boundsBehavior: Flickable.StopAtBounds
            model: serverNodes.sources
            B.ScrollBar.vertical: ScrollBar {}
            delegate: ColumnLayout {
                id: src
                required property var modelData
                required property int index
                readonly property bool open: serverNodes.openSource === modelData.id
                readonly property var kinds: ({ pool: "节点池", subscription: "订阅", residential: "住宅" })
                width: sourceList.width
                spacing: 0
                Rectangle { Layout.fillWidth: true; implicitHeight: 1; color: Theme.border; visible: src.index > 0 }
                Rectangle {
                    Layout.fillWidth: true
                    implicitHeight: 48
                    color: srcHover.hovered ? Theme.muted : "transparent"
                    HoverHandler { id: srcHover }
                    TapHandler { onTapped: serverNodes.toggleSource(src.modelData.id) }
                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: Theme.space3
                        anchors.rightMargin: Theme.space3
                        spacing: Theme.space3
                        Icon { name: src.open ? "chevron-down" : "chevron-right"; size: 15; color: Theme.mutedForeground }
                        Badge { text: src.modelData.type === "inline" ? "手动" : (src.kinds[src.modelData.kind] || "来源") }
                        Text {
                            Layout.fillWidth: true
                            text: src.modelData.name
                            color: Theme.foreground
                            font.pixelSize: Theme.fontBody
                            font.weight: Font.DemiBold
                            elide: Text.ElideRight
                        }
                        Text {
                            text: src.modelData.total < 0 ? ""
                                : "共 " + src.modelData.total + " 个 · 可用 " + src.modelData.healthy + " 个"
                                  + (src.modelData.dead > 0 ? " · 隔离 " + src.modelData.dead + " 个" : "")
                            color: Theme.mutedForeground
                            font.pixelSize: Theme.fontSmall
                        }
                        Icon { visible: src.modelData.failures > 0; name: "circle-alert"; size: 14; color: Theme.destructive }
                        IconButton { iconName: "refresh-cw"; size: 24; iconSize: 13; tip: "重新拉取这个来源"; onClicked: serverNodes.refreshSource(src.modelData.id) }
                        IconButton {
                            iconName: "trash-2"; size: 24; iconSize: 13; tip: "删除这个来源"
                            onClicked: { confirm.sourceId = src.modelData.id; confirm.text = "删除来源「" + src.modelData.name + "」及只属于它的节点?"; confirm.open(); }
                        }
                    }
                }
                Loader {
                    Layout.fillWidth: true
                    Layout.preferredHeight: active ? Math.min(Math.max(serverNodes.nodes.count, 1) * 40 + 34, 440) : 0
                    active: src.open
                    sourceComponent: NodeList { caption: "已加载 " + serverNodes.nodes.count + " / " + serverNodes.listTotal }
                }
            }
        }

        Item {
            Layout.fillWidth: true
            Layout.fillHeight: true
            visible: serverNodes.search.length === 0 && sourceList.count === 0 && !serverNodes.loading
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

    // the paged node table: rows of serverNodes.nodes, the next page fetched near the end
    component NodeList: ListView {
        id: list
        property string caption: ""
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        model: serverNodes.nodes
        B.ScrollBar.vertical: ScrollBar {}
        onContentYChanged: if (contentHeight - contentY - height < 400) serverNodes.loadMore()
        header: RowLayout {
            width: list.width
            height: 34
            spacing: Theme.space3
            Item { Layout.preferredWidth: Theme.space4 }
            Text { Layout.fillWidth: true; text: "名称  " + list.caption; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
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
            width: list.width
            height: 40
            color: hover.hovered ? Theme.muted : "transparent"
            HoverHandler { id: hover }
            RowLayout {
                anchors.fill: parent
                spacing: Theme.space3
                Item { Layout.preferredWidth: Theme.space4 }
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
                    tip: row.error.length > 0 ? row.error : "检测会刷新延迟"
                }
                Item { Layout.preferredWidth: Theme.space2 }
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

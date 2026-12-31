// 中转 / 入口 (docs/CLIENT_UNIFY.md §7): the daemon's proxy services (listener -> group, protocol, port, auth, a
// loopback / LAN switch with the risk spelled out), the shared inbound (one port, username -> group), and the
// unified entry's tenants and slots. All state is in serverRelay / serverEntry (C++); this page shows it, asks
// before anything that opens a port or invalidates a link, and forwards clicks.
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page
    function closeOverlays() { unusedDlg.close(); repinDlg.close(); lanDlg.close(); resetDlg.close(); dockerDlg.close(); secretDlg.close(); serviceDlg.close(); tenantDlg.close(); }
    function refresh() {
        serverRelay.refresh();
        serverEntry.refresh();
        if (!serverRemotes.remote) listenerRepin.refresh();
    }
    // screenshot mode: "relay-lan" asks to open the first eligible service to the LAN, "relay-secret" resets the
    // first tenant's secret (against the mock) and shows it, "relay-service" fills the new-service dialog,
    // "relay-service-edit" edits the first service, "relay-tenant" edits the first tenant
    property string demoName: ""
    Connections {
        target: serverRelay.services
        function onCountChanged() { if (page.demoName === "relay-lan" || page.demoName === "relay-service-edit") page.demo(page.demoName); }
    }
    Connections {
        target: serverEntry.tenants
        function onCountChanged() { if (page.demoName === "relay-secret" || page.demoName === "relay-tenant") page.demo(page.demoName); }
    }
    Connections {
        target: serverEntry.slotRows
        function onCountChanged() { if (page.demoName === "relay-entry") page.demo(page.demoName); }
    }
    Connections {
        target: serverRelay
        function onStateChanged() {
            if (page.demoName === "relay-unused-confirm" && serverRelay.usageAvailable && serverRelay.services.count > 0) {
                page.demoName = "";
                page.askDeleteUnused();
            }
        }
    }
    function demo(name) {
        demoName = name;
        contentY = 0;
        serverRelay.idleFilter = name === "relay-unused" ? "never" : name === "relay-unused-confirm" ? "idle30" : "";
        serverRelay.useSort = name === "relay-unused" ? "idle" : "";
        if (name === "relay-entry") Qt.callLater(() => page.contentY = Math.max(0, page.contentHeight - page.height));
        if (name === "relay-lan") {
            for (let i = 0; i < serverRelay.services.count; ++i) {
                const id = serverRelay.services.idAt(i);
                if (serverRelay.lanRisk(id).length > 0) { askLan(id, true); demoName = ""; return; }
            }
        }
        if (name === "relay-secret" && serverEntry.tenants.count > 0) {
            serverEntry.resetSecret(serverEntry.tenants.idAt(0));
            demoName = "";
        }
        if (name === "relay-repin") { repinDlg.openPreview(); repinDlg.demoUntickOne(); demoName = ""; }
        if (name === "relay-unused") demoName = "";
        if (name === "relay-unused-confirm" && serverRelay.usageAvailable && serverRelay.services.count > 0) { demoName = ""; askDeleteUnused(); }
        if (name === "relay-service") { serviceDlg.demoFill(); demoName = ""; }
        if (name === "relay-service-edit" && serverRelay.services.count > 0) { serviceDlg.openEdit(serverRelay.services.idAt(0)); demoName = ""; }
        if (name === "relay-tenant" && serverEntry.tenants.count > 0) { tenantDlg.openEdit(serverEntry.tenants.idAt(0)); demoName = ""; }
    }

    function askDeleteUnused() {
        unusedDlg.text = serverRelay.deleteFilteredText();
        unusedDlg.open();
    }
    function askLan(id, on) {
        if (!on) return serverRelay.setLan(id, false);
        const risk = serverRelay.lanRisk(id);
        if (risk.length === 0) return serverRelay.setLan(id, true);  // refused locally; the toast says why
        lanDlg.serviceId = id;
        lanDlg.text = risk;
        lanDlg.open();
    }
    function askSharedLan(on) {
        if (!on) return serverRelay.setSharedLan(false);
        lanDlg.serviceId = "";
        lanDlg.text = serverRelay.sharedLanRisk();
        lanDlg.open();
    }

    title: "中转"
    subtitle: serverRelay.totalCount + " 个代理服务 · " + (serverRelay.sharedOn ? "共享入口 " + serverRelay.sharedAddress : "共享入口未启用")
              + (serverEntry.available && serverEntry.listen.length > 0 ? " · 统一入口 " + serverEntry.listen : "")
    actions: [
        Button { size: "sm"; kind: "ghost"; iconName: "refresh-cw"; text: "刷新"; loading: serverRelay.loading || serverEntry.loading; onClicked: page.refresh() },
        Button { size: "sm"; kind: "primary"; iconName: "plus"; text: "新建代理服务"; onClicked: serviceDlg.openNew() }
    ]

    Text {
        Layout.fillWidth: true
        wrapMode: Text.WordWrap
        color: Theme.mutedForeground
        font.pixelSize: Theme.fontSmall
        text: "中转 = 让别的设备或程序经本机出网的入口, 本机自己上网用不到; 分三种: 代理服务 (一个端口对应一个代理组), "
              + "共享入口 (所有服务共用一个端口, 用户名决定走哪个组), 统一入口 (一个端口, 按租户和槽位选住宅, 订阅或直连出口)"
    }

    onVisibleChanged: if (visible) refresh()
    Component.onCompleted: refresh()

    Banner { Layout.fillWidth: true; shown: serverRelay.error.length > 0; tone: "error"; text: serverRelay.error }
    // listeners pinned to a node a subscription retired (CLIENT_API §3.10.1): this machine's daemon only, the plan is
    // not read through a remote
    Banner {
        Layout.fillWidth: true
        shown: !serverRemotes.remote && listenerRepin.rows.length > 0
        tone: "warning"
        title: listenerRepin.rows.length + " 个代理服务钉住的节点已下线, 现在不承载流量"
        text: (listenerRepin.repinnableCount > 0 ? listenerRepin.repinnableCount + " 个可改钉到同地区节点" : "")
              + (listenerRepin.repinnableCount > 0 && listenerRepin.strandedCount > 0 ? " · " : "")
              + (listenerRepin.strandedCount > 0 ? listenerRepin.strandedCount + " 个没有替代, 可以手动换节点或删掉" : "")
        actionText: "预览改钉"
        onAction: repinDlg.openPreview()
    }
    Banner {
        Layout.fillWidth: true
        shown: serverRelay.lanCount > 0
        tone: "warning"
        text: serverRelay.lanCount + " 个代理服务开放在局域网; 同一网络里的设备能连上它们, 不用时请关掉"
    }

    // 最近使用 (CLIENT_API §3.10.2): filter to what nobody used, sort by last use, delete what the filter shows
    RowLayout {
        Layout.fillWidth: true
        visible: serverRelay.usageAvailable && serverRelay.totalCount > 0
        spacing: Theme.space2
        Tag {
            iconName: "unplug"
            text: "从未使用 " + serverRelay.neverCount
            selected: serverRelay.idleFilter === "never"
            enabled: selected || serverRelay.neverCount > 0
            onClicked: serverRelay.idleFilter = selected ? "" : "never"
        }
        Tag {
            iconName: "clock"
            text: "30 天未用 " + serverRelay.idle30Count
            selected: serverRelay.idleFilter === "idle30"
            enabled: selected || serverRelay.idle30Count > 0
            onClicked: serverRelay.idleFilter = selected ? "" : "idle30"
        }
        InfoTip { text: "按每个服务自己的用户名记账: 共享入口的成员从升级到这个版本起才有自己的账, 记账不满 30 天的不会算进「30 天未用」" }
        Item { Layout.fillWidth: true }
        Button {
            visible: serverRelay.idleFilter.length > 0 && serverRelay.services.count > 0
            size: "sm"
            kind: "danger"
            iconName: "trash-2"
            text: "删除这 " + serverRelay.services.count + " 个"
            loading: serverRelay.deleting
            onClicked: page.askDeleteUnused()
        }
        SegmentedControl {
            size: "sm"
            readonly property var sorts: ["", "recent", "idle"]
            model: [{ text: "默认" }, { text: "最近使用" }, { text: "久未使用" }]
            currentIndex: Math.max(0, sorts.indexOf(serverRelay.useSort))
            onActivated: i => serverRelay.useSort = sorts[i]
        }
    }

    Card {
        Layout.fillWidth: true
        title: "代理服务"
        visible: serverRelay.idleFilter.length === 0 || serverRelay.services.count > serverRelay.sharedShown
        subtitle: "每个服务是一个入口端口, 经一个代理组出网; 默认只监听本机, 开到局域网必须带账号认证"
        Repeater {
            model: serverRelay.services
            delegate: RelayServiceRow {
                Layout.fillWidth: true
                visible: !shared
                onLanAsked: (id, on) => page.askLan(id, on)
                onResetAsked: (id, name) => resetDlg.ask("service", id, name)
                onEditAsked: id => serviceDlg.openEdit(id)
            }
        }
        EmptyState {
            Layout.fillWidth: true
            visible: serverRelay.totalCount === 0 && !serverRelay.loading
            iconName: "plug"
            title: "还没有代理服务"
            text: "选出口来源, 入口协议与登录账号, 一次建好入口与它的代理组"
            actionText: "新建代理服务"
            actionIcon: "plus"
            onAction: serviceDlg.openNew()
        }
    }

    EmptyState {
        Layout.fillWidth: true
        visible: serverRelay.idleFilter.length > 0 && serverRelay.services.count === 0
        iconName: "activity"
        title: "没有符合的服务"
        text: "每个代理服务都在筛选的时间里有过连接"
        actionText: "看全部"
        onAction: serverRelay.idleFilter = ""
    }

    Card {
        Layout.fillWidth: true
        title: "共享入口"
        visible: serverRelay.idleFilter.length === 0 || serverRelay.sharedShown > 0
        subtitle: serverRelay.sharedOn ? "HTTP / SOCKS5 / Mixed 服务共用 " + serverRelay.sharedAddress + ", 用户名决定走哪个组; 一条 URL 就够"
                                       : "未启用: 每个服务各开一个端口; 在 Web 控制台的 全局配置 里打开"
        RowLayout {
            visible: serverRelay.sharedOn
            Layout.fillWidth: true
            spacing: Theme.space3
            Icon { name: "network"; size: 16; color: Theme.mutedForeground }
            Text { text: serverRelay.sharedAddress; color: serverRelay.sharedLan ? Theme.warning : Theme.foreground; font.family: Theme.fontMono; font.pixelSize: Theme.fontBody }
            Item { Layout.fillWidth: true }
            Text { text: serverRelay.sharedLan ? "局域网" : "仅本机"; color: serverRelay.sharedLan ? Theme.warning : Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
            ToggleSwitch {
                checked: serverRelay.sharedLan
                onToggled: {
                    const want = checked;
                    checked = Qt.binding(() => serverRelay.sharedLan);
                    page.askSharedLan(want);
                }
            }
        }
        Banner {
            Layout.fillWidth: true
            shown: serverRelay.sharedOn && serverRelay.sharedLan
            tone: "warning"
            text: "共享入口监听所有网卡: 局域网里知道某个成员用户名和密码的设备都能经它出网; 只在本机用时请关掉局域网开关"
        }
        Repeater {
            model: serverRelay.services
            delegate: RelayServiceRow {
                Layout.fillWidth: true
                visible: shared
                memberView: true
                onResetAsked: (id, name) => resetDlg.ask("service", id, name)
                onEditAsked: id => serviceDlg.openEdit(id)
            }
        }
    }

    EntryCard {
        Layout.fillWidth: true
        onResetAsked: (id, name) => resetDlg.ask("tenant", id, name)
        onCreateAsked: tenantDlg.openNew()
        onEditAsked: id => tenantDlg.openEdit(id)
    }
    ServiceDialog { id: serviceDlg }
    RepinDialog { id: repinDlg; onChangedPins: serverRelay.refresh() }
    TenantDialog { id: tenantDlg }
    Connections {
        target: serverServices
        function onSaved(ok, error) { if (ok) serverRelay.refresh(); }
    }

    ConfirmDialog {
        id: unusedDlg
        title: serverRelay.idleFilter === "idle30" ? "删除 30 天未用的代理服务" : "删除从未使用的代理服务"
        confirmText: "删除"
        danger: true
        onAccepted: serverRelay.deleteFiltered()
    }
    ConfirmDialog {
        id: lanDlg
        property string serviceId: ""
        title: "开放到局域网"
        confirmText: "开放"
        danger: true
        onAccepted: serviceId.length > 0 ? serverRelay.setLan(serviceId, true) : serverRelay.setSharedLan(true)
    }
    ConfirmDialog {
        id: resetDlg
        property string kind: ""
        property string targetId: ""
        function ask(k, id, name) {
            kind = k;
            targetId = id;
            title = k === "tenant" ? "重置租户「" + name + "」的密码" : "重置「" + name + "」的分享令牌";
            text = k === "tenant" ? "旧密码与旧的 Clash 订阅链接立刻失效, 用它的程序要换成新密码; 新密码只显示一次"
                                  : "旧的订阅链接与连接 URL 立刻失效, 已导入的客户端要重新复制";
            open();
        }
        confirmText: "重置"
        danger: true
        onAccepted: kind === "tenant" ? serverEntry.resetSecret(targetId) : serverRelay.rotateShare(targetId)
    }
    ConfirmDialog {
        id: dockerDlg
        property string serviceId: ""
        title: "创建 Docker 入口"
        confirmText: "创建并复制"
        onAccepted: serverRelay.createDocker(serviceId)
    }
    Connections {
        target: serverRelay
        function onDockerPlan(id, text) { dockerDlg.serviceId = id; dockerDlg.text = text; dockerDlg.open(); }
    }
    Connections {
        target: serverEntry
        function onSecretRevealed(tenant, secret, examples) { secretDlg.show(tenant, secret, examples); }
    }

    Dialog {
        id: secretDlg
        property string secret: ""
        property var examples: []
        function show(tenant, s, ex) {
            title = "租户 " + tenant + " 的新密码";
            secret = s;
            examples = ex;
            open();
        }
        iconName: "key"
        dialogWidth: 560
        text: "只显示这一次; 点一行复制"
        Repeater {
            model: [secretDlg.secret].concat(secretDlg.examples)
            delegate: Rectangle {
                id: line
                required property string modelData
                Layout.fillWidth: true
                implicitHeight: lineText.implicitHeight + Theme.space2 * 2
                radius: Theme.radiusMd
                color: area.containsMouse ? Theme.muted : "transparent"
                border.color: Theme.border
                Text {
                    id: lineText
                    anchors.fill: parent
                    anchors.margins: Theme.space2
                    text: line.modelData
                    wrapMode: Text.WrapAnywhere
                    color: Theme.foreground
                    font.family: Theme.fontMono
                    font.pixelSize: Theme.fontSmall
                }
                MouseArea { id: area; anchors.fill: parent; hoverEnabled: true; cursorShape: Qt.PointingHandCursor; onClicked: backend.copyText(line.modelData, "") }
            }
        }
        buttons: [Button { text: "我已保存"; kind: "primary"; onClicked: secretDlg.close() }]
    }
}

// New or edited proxy service (中转 page), the Web console's 新建代理服务 / 动态编辑 forms: where it exits (the
// server's own network, a rule over subscriptions, a list of nodes, one pinned node, or a residential channel's
// group), how it picks, and its entry (protocol, bind address, public endpoint, login). The source decides which
// knobs exist (shape). Credentials are write-only: an edit sets a new pair or clears it, never shows the old one.
// Forms, checks and bodies are serverServices' (models/service_form.h).
//   ServiceDialog { id: dlg }   dlg.openNew()   dlg.openEdit(listenerId)
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    property var base: ({})
    property string sourceMode: "direct"
    property var subs: []
    property var nodeIds: []
    property string pinnedNode: ""
    property string pin: ""
    property string channelGroupId: ""
    property var regionSel: []
    property string strategy: "manual"
    property string kind: "mixed"
    property bool authEnabled: true
    property bool publicTls: false
    property bool replaceAuth: false
    property bool clearAuth: false
    property bool enabledOn: true
    property string pendingEdit: ""
    property bool demoSubs: false
    property string error: ""
    property bool busy: false
    readonly property bool editing: (base.id ?? "") !== ""
    readonly property bool pinned: base.pinned === true
    readonly property bool advanced: kind === "vless" || kind === "vmess" || kind === "trojan"
    readonly property var modes: editing ? ["direct", "rule", "manual"] : ["direct", "rule", "manual", "pinned", "residential"]
    readonly property var kinds: ["mixed", "http", "socks", "vless", "vmess", "trojan"]
    readonly property var form: Object.assign({}, base, {
        name: nameField.text, sourceMode: dlg.sourceMode, subscriptionIds: dlg.subs, nodeIds: dlg.nodeIds,
        pinnedNode: dlg.pinnedNode, pin: dlg.pin, channelGroupId: dlg.channelGroupId, regions: dlg.regionSel,
        limit: limitField.text, maxLatency: latencyField.text, strategy: dlg.strategy, kind: dlg.kind,
        bindAddress: bindField.text, authEnabled: dlg.authEnabled, username: userField.text, password: passField.text,
        publicHost: hostField.text, publicTls: dlg.publicTls, wsPath: pathField.text, replaceAuth: dlg.replaceAuth,
        clearAuth: dlg.clearAuth, enabled: dlg.enabledOn })
    readonly property var shape: serverServices.shape(form)
    readonly property int estimated: serverServices.estimate(form)
    readonly property string problem: serverServices.problem(form)
    readonly property bool nonLoopback: { const b = serverServices.boundAddress(form); return b !== "" && ["127.0.0.1", "::1", "localhost"].indexOf(b) < 0; }

    function load(f) {
        base = f;
        sourceMode = f.sourceMode; subs = f.subscriptionIds; nodeIds = f.nodeIds; pinnedNode = f.pinnedNode;
        pin = f.pin ?? ""; channelGroupId = f.channelGroupId; regionSel = f.regions; strategy = f.strategy; kind = f.kind;
        authEnabled = f.authEnabled; publicTls = f.publicTls; replaceAuth = false; clearAuth = false; enabledOn = f.enabled ?? true;
        nameField.text = f.name; limitField.text = f.limit; latencyField.text = f.maxLatency; bindField.text = f.bindAddress;
        userField.text = f.username; passField.text = f.password; hostField.text = f.publicHost; pathField.text = f.wsPath;
        filterField.text = "";
    }
    function reset() { error = ""; busy = false; flick.contentY = 0; }
    function openNew() { pendingEdit = ""; reset(); load(serverServices.newForm()); serverServices.load(); open(); }
    // the form needs the listener's group: it is built once serverServices has loaded
    function openEdit(id) {
        reset();
        load(serverServices.newForm());
        base = Object.assign({}, base, { id: id });  // an edit dialog, empty until loaded; saving waits for it
        nameField.text = "";
        pendingEdit = id;
        serverServices.load();
        open();
    }
    Connections {
        target: serverServices
        function onLoaded() {
            if (!dlg.visible) return;  // not `opened`: the load may land while the dialog is still animating in
            if (dlg.demoSubs && serverServices.subscriptions.length > 0) dlg.subs = [serverServices.subscriptions[0].id];
            dlg.demoSubs = false;
            if (dlg.pendingEdit.length > 0) {
                if (serverServices.canEdit(dlg.pendingEdit)) dlg.load(serverServices.editForm(dlg.pendingEdit));
                else dlg.error = "这个服务没有可编辑的代理组 (或已被删除)";
                dlg.pendingEdit = "";
            } else if (!dlg.editing) {
                // the shared inbound decides the default bind address; keep what was typed
                const f = serverServices.newForm();
                if (nameField.text.length === 0) bindField.text = f.bindAddress;
                dlg.base = Object.assign({}, dlg.base, { shared: f.shared, sharedBind: f.sharedBind, mixedPort: f.mixedPort,
                                                          wsPort: f.wsPort, mixedPublicPort: f.mixedPublicPort, wsPublicPort: f.wsPublicPort });
            }
        }
        function onSaved(ok, error) {
            if (!dlg.visible) return;
            dlg.busy = false;
            if (ok) { passField.text = ""; dlg.close(); } else dlg.error = error;
        }
    }
    // screenshot mode: a rule service over the first subscription
    function demoFill() {
        openNew();
        nameField.text = "日本低延迟出口";
        sourceMode = "rule";
        demoSubs = true;  // the first subscription, once loaded
        regionSel = ["hk", "jp"];
        strategy = "url-test";
    }
    function toggled(list, id) {
        const i = list.indexOf(id);
        return i < 0 ? list.concat([id]) : list.filter(x => x !== id);
    }
    function pickKind(k) {
        kind = k;
        const adv = k === "vless" || k === "vmess" || k === "trojan";
        if (dlg.editing) return;
        if (adv) { bindField.text = "127.0.0.1"; authEnabled = true; }
        else bindField.text = (base.sharedBind ?? "") !== "" ? base.sharedBind : "0.0.0.0";
    }
    function submit() {
        busy = true;
        error = "";
        serverServices.save(form);
    }

    component Label: Text { color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    component Hint: Text { Layout.fillWidth: true; wrapMode: Text.Wrap; color: Theme.textFaint; font.pixelSize: Theme.fontCaption }

    title: editing ? "编辑代理服务" : "新建代理服务"
    text: editing ? "改动会先校验, 再保存并重新应用到数据面; 旧的账号密码不回显"
                  : "入口, 登录账号与出口规则一次建好; 创建后立即编译并下发到数据面"
    iconName: "plug"
    dialogWidth: 680

    Flickable {
        id: flick
        Layout.fillWidth: true
        Layout.preferredHeight: Math.min(body.implicitHeight, dlg.host ? dlg.host.height - 300 : 520)
        contentHeight: body.implicitHeight
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        B.ScrollBar.vertical: ScrollBar {}

        ColumnLayout {
            id: body
            width: flick.width - 14
            spacing: Theme.space2

            Label { text: "服务名称" }
            TextField { id: nameField; Layout.fillWidth: true; placeholderText: "例如 日本低延迟出口"; maximumLength: 128 }

            Label { visible: !dlg.pinned; text: "出口来源" }
            SegmentedControl {
                visible: !dlg.pinned
                size: "sm"
                model: dlg.editing ? ["服务器直连", "跨订阅规则", "固定节点"] : ["服务器直连", "跨订阅规则", "节点组", "单节点出口", "住宅代理"]
                currentIndex: dlg.modes.indexOf(dlg.sourceMode)
                onActivated: i => {
                    dlg.sourceMode = dlg.modes[i];
                    if (dlg.sourceMode === "direct") dlg.strategy = "manual";
                    currentIndex = Qt.binding(() => dlg.modes.indexOf(dlg.sourceMode));
                }
            }
            RowLayout {
                Layout.fillWidth: true
                spacing: Theme.space2
                Badge { text: dlg.shape.label ?? ""; tone: dlg.shape.shape === "pool" || dlg.shape.shape === "mixed" ? "warning" : "info" }
                Text { Layout.fillWidth: true; text: dlg.shape.detail ?? ""; color: Theme.mutedForeground; font.pixelSize: Theme.fontCaption; elide: Text.ElideRight }
            }

            // rule: subscriptions, then the knobs the shape has
            Label { visible: dlg.sourceMode === "rule" && !dlg.pinned; text: "订阅 (已选 " + dlg.subs.length + ")" }
            Flow {
                visible: dlg.sourceMode === "rule" && !dlg.pinned
                Layout.fillWidth: true
                spacing: Theme.space2
                Repeater {
                    model: serverServices.subscriptions
                    delegate: Tag {
                        required property var modelData
                        text: modelData.name + (modelData.classText.length > 0 ? " · " + modelData.classText : "")
                        iconName: "cloud"
                        selected: dlg.subs.indexOf(modelData.id) >= 0
                        onClicked: dlg.subs = dlg.toggled(dlg.subs, modelData.id)
                    }
                }
                Text { visible: serverServices.subscriptions.length === 0; text: "没有启用的订阅"; color: Theme.textFaint; font.pixelSize: Theme.fontSmall }
            }
            Label { visible: dlg.sourceMode === "rule" && !dlg.pinned && dlg.shape.regions === true; text: "地区 (不选为不限)" }
            Flow {
                visible: dlg.sourceMode === "rule" && !dlg.pinned && dlg.shape.regions === true
                Layout.fillWidth: true
                spacing: Theme.space2
                Repeater {
                    model: serverServices.regions
                    delegate: Tag {
                        required property var modelData
                        text: modelData.label
                        selected: dlg.regionSel.indexOf(modelData.value) >= 0
                        onClicked: dlg.regionSel = dlg.toggled(dlg.regionSel, modelData.value)
                    }
                }
            }
            RowLayout {
                visible: dlg.sourceMode === "rule" && !dlg.pinned
                Layout.fillWidth: true
                spacing: Theme.space2
                Label { visible: dlg.shape.limit === true; text: "最多节点" }
                TextField { id: limitField; visible: dlg.shape.limit === true; implicitWidth: 80; font.family: Theme.fontMono; validator: IntValidator { bottom: 0; top: 500 } }
                Label { visible: dlg.shape.maxLatency === true; text: "最大延迟 ms" }
                TextField { id: latencyField; visible: dlg.shape.maxLatency === true; implicitWidth: 90; font.family: Theme.fontMono; validator: IntValidator { bottom: 0; top: 60000 } }
                Item { Layout.fillWidth: true }
                Text { visible: !dlg.editing; text: "预计命中 " + dlg.estimated + " 个节点"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
            }
            Hint { visible: dlg.sourceMode === "rule" && !dlg.pinned && dlg.shape.maxLatency !== true; text: "这个来源不按延迟筛选: 没测过速的成员同样入选, 可用性由数据面健康检查决定" }

            // nodes: a list (manual), one pinned node (create), or the pin of a pinned service (edit)
            readonly property bool picksNodes: dlg.pinned || (dlg.sourceMode === "manual") || dlg.sourceMode === "pinned"
            Label { visible: body.picksNodes; text: dlg.pinned || dlg.sourceMode === "pinned" ? "钉住的节点" : "固定节点 (已选 " + dlg.nodeIds.length + ")" }
            TextField { id: filterField; visible: body.picksNodes; Layout.fillWidth: true; iconName: "search"; size: "sm"; placeholderText: "按名称筛选节点" }
            Flow {
                visible: body.picksNodes
                Layout.fillWidth: true
                spacing: Theme.space2
                Repeater {
                    model: body.picksNodes ? serverServices.nodeChoices(filterField.text, dlg.pinned ? [dlg.pin] : dlg.sourceMode === "pinned" ? [dlg.pinnedNode] : dlg.nodeIds) : []
                    delegate: Tag {
                        required property var modelData
                        text: modelData.label
                        selected: dlg.pinned ? dlg.pin === modelData.id : dlg.sourceMode === "pinned" ? dlg.pinnedNode === modelData.id : dlg.nodeIds.indexOf(modelData.id) >= 0
                        onClicked: {
                            if (dlg.pinned) dlg.pin = modelData.id;
                            else if (dlg.sourceMode === "pinned") dlg.pinnedNode = modelData.id;
                            else dlg.nodeIds = dlg.toggled(dlg.nodeIds, modelData.id);
                        }
                    }
                }
            }
            Hint {
                visible: body.picksNodes
                text: dlg.pinned || dlg.sourceMode === "pinned" ? "服务固定从这个节点出网, 不建代理组; 节点消失或停用时编译失败并指名这个服务, 不会悄悄换出口"
                                                               : "节点组至少 2 个节点; 只用一个节点请用「单节点出口」, 它不建任何代理组"
            }

            // residential: reuse a channel's group
            Label { visible: dlg.sourceMode === "residential"; text: "住宅渠道" }
            Flow {
                visible: dlg.sourceMode === "residential"
                Layout.fillWidth: true
                spacing: Theme.space2
                Repeater {
                    model: serverServices.channels
                    delegate: Tag {
                        required property var modelData
                        text: modelData.name + " · " + modelData.detail + (modelData.enabled ? "" : " · 已停用")
                        iconName: "house"
                        enabled: modelData.enabled
                        selected: dlg.channelGroupId === modelData.groupId
                        onClicked: dlg.channelGroupId = modelData.groupId
                    }
                }
                Text { visible: serverServices.channels.length === 0; text: "还没有住宅渠道; 先在 节点 → 住宅 新建"; color: Theme.textFaint; font.pixelSize: Theme.fontSmall }
            }
            Hint { visible: dlg.sourceMode === "residential"; text: "复用渠道已建的代理组: 出口, 策略与成员由渠道维护, 这个服务只新增一个入口" }

            Label { visible: !dlg.pinned && dlg.sourceMode !== "residential" && dlg.sourceMode !== "pinned" && dlg.sourceMode !== "direct"; text: "出站策略" }
            SegmentedControl {
                visible: !dlg.pinned && dlg.sourceMode !== "residential" && dlg.sourceMode !== "pinned" && dlg.sourceMode !== "direct"
                size: "sm"
                model: dlg.shape.strategyLabels ?? []
                currentIndex: (dlg.shape.strategies ?? []).indexOf(dlg.strategy)
                onActivated: i => { dlg.strategy = dlg.shape.strategies[i]; currentIndex = Qt.binding(() => (dlg.shape.strategies ?? []).indexOf(dlg.strategy)); }
            }

            Rectangle { Layout.fillWidth: true; Layout.topMargin: Theme.space2; implicitHeight: 1; color: Theme.border }
            Text { text: "入口与登录"; color: Theme.foreground; font.pixelSize: Theme.fontSmall; font.weight: Font.Medium }
            SegmentedControl {
                size: "sm"
                model: ["Mixed", "HTTP", "SOCKS5", "VLESS WS", "VMess WS", "Trojan WS"]
                currentIndex: dlg.kinds.indexOf(dlg.kind)
                onActivated: i => { dlg.pickKind(dlg.kinds[i]); currentIndex = Qt.binding(() => dlg.kinds.indexOf(dlg.kind)); }
            }
            Banner { Layout.fillWidth: true; shown: (dlg.base.shared ?? false) === true; tone: "info"; text: serverServices.sharedText }
            GridLayout {
                Layout.fillWidth: true
                columns: 4
                columnSpacing: Theme.space2
                rowSpacing: Theme.space2
                Label { text: "绑定 IP" }
                TextField {
                    id: bindField
                    Layout.fillWidth: true
                    font.family: Theme.fontMono
                    enabled: !dlg.advanced && (dlg.base.shared ?? false) !== true
                    text: ""
                }
                Label { text: "端口" }
                Text { text: serverServices.port(dlg.form) + " (固定)"; color: Theme.foreground; font.family: Theme.fontMono; font.pixelSize: Theme.fontSmall }
                Label { text: dlg.advanced ? "Cloudflare 域名" : "公网主机 (可选)" }
                TextField { id: hostField; Layout.fillWidth: true; font.family: Theme.fontMono; placeholderText: dlg.advanced ? "proxy.example.com" : "VPS 公网地址" }
                Label { text: dlg.advanced ? "WS 路径" : "公网端口" }
                TextField { id: pathField; visible: dlg.advanced; implicitWidth: 180; font.family: Theme.fontMono; placeholderText: "/__hx-proxy__/hx-pxy" }
                Text { visible: !dlg.advanced; text: serverServices.publicPort(dlg.form) + " (固定)"; color: Theme.foreground; font.family: Theme.fontMono; font.pixelSize: Theme.fontSmall }
            }
            Text {
                visible: dlg.nonLoopback && !dlg.advanced
                Layout.fillWidth: true
                wrapMode: Text.Wrap
                text: "监听 " + serverServices.boundAddress(dlg.form) + ": 局域网 / Docker 容器能连上, 必须带账号认证; 公网由防火墙保护"
                color: Theme.warning
                font.pixelSize: Theme.fontCaption
            }
            RowLayout {
                visible: !dlg.advanced && hostField.text.trim().length > 0
                spacing: Theme.space2
                ToggleSwitch { checked: dlg.publicTls; onToggled: dlg.publicTls = checked }
                Label { text: "公网 HTTP 端点使用 TLS" }
            }
            // create: an account switch (forced on for the shared inbound and WebSocket kinds) and the pair
            RowLayout {
                visible: !dlg.editing && !dlg.advanced
                spacing: Theme.space2
                ToggleSwitch { checked: dlg.authEnabled || (dlg.base.shared ?? false) === true; enabled: (dlg.base.shared ?? false) !== true; onToggled: dlg.authEnabled = checked }
                Label { text: (dlg.base.shared ?? false) === true ? "启用账号认证 (共享入口靠用户名分流, 必须开)" : "启用账号认证" }
            }
            // edit: set a new pair or clear the stored one; neither is shown
            RowLayout {
                visible: dlg.editing
                spacing: Theme.space4
                RowLayout {
                    spacing: Theme.space2
                    ToggleSwitch { checked: dlg.replaceAuth; onToggled: { dlg.replaceAuth = checked; if (checked) dlg.clearAuth = false; } }
                    Label { text: "设置新凭据" }
                }
                RowLayout {
                    spacing: Theme.space2
                    ToggleSwitch { checked: dlg.clearAuth; enabled: !dlg.advanced; onToggled: { dlg.clearAuth = checked; if (checked) dlg.replaceAuth = false; } }
                    Label { text: "清除现有认证" }
                }
                RowLayout {
                    spacing: Theme.space2
                    ToggleSwitch { checked: dlg.enabledOn; onToggled: dlg.enabledOn = checked }
                    Label { text: "启用入口" }
                }
            }
            Hint { visible: dlg.editing && !dlg.replaceAuth; text: dlg.base.authConfigured ? "已设置账号认证; 不改就保持原样" : "当前没有账号认证" }
            GridLayout {
                visible: dlg.editing ? dlg.replaceAuth : (dlg.authEnabled || dlg.advanced || (dlg.base.shared ?? false) === true)
                Layout.fillWidth: true
                columns: 4
                columnSpacing: Theme.space2
                rowSpacing: Theme.space2
                Label { text: dlg.advanced ? "用户备注" : "用户名" }
                TextField { id: userField; Layout.fillWidth: true; font.family: Theme.fontMono }
                Label { text: dlg.kind === "vless" || dlg.kind === "vmess" ? "UUID" : "密码" }
                TextField { id: passField; Layout.fillWidth: true; font.family: Theme.fontMono; echoMode: TextInput.Password }
            }
        }
    }

    Text {
        visible: dlg.problem.length > 0 && dlg.error.length === 0
        Layout.fillWidth: true
        wrapMode: Text.Wrap
        text: "还差: " + dlg.problem
        color: Theme.mutedForeground
        font.pixelSize: Theme.fontCaption
    }
    Banner { Layout.fillWidth: true; shown: dlg.error.length > 0; tone: "error"; text: dlg.error }

    buttons: [
        Button { text: "取消"; kind: "ghost"; onClicked: dlg.close() },
        Button {
            text: dlg.editing ? "保存并应用" : "创建并启动"
            kind: "primary"
            iconName: dlg.editing ? "save" : "plus"
            loading: dlg.busy || serverServices.loading
            enabled: !dlg.busy && !serverServices.loading && dlg.problem.length === 0 && dlg.pendingEdit.length === 0
            onClicked: dlg.submit()
        }
    ]
}

// New or edited residential channel (节点 · 住宅 tab), the Web console's 渠道 dialog: the stable client entry
// (VLESS / VMess / Trojan over WebSocket behind a public HTTPS host) in front of a provider's rotating exits. Sticky
// channels publish a fixed number of client nodes. Provider, mode and protocol are fixed once created; checks and
// the request body are serverResidential's (models/residential_form.h).
//   ChannelDialog { id: dlg }   dlg.openNew()   dlg.openEdit(id)
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    property var base: ({})
    property string providerId: ""
    property string providerName: ""
    property var providerIds: []
    property string mode: "sticky"
    property string protocol: "vless"
    property string regionMode: "fixed"
    property bool preallocate: false
    property bool enabledOn: true
    property string error: ""
    property bool busy: false
    readonly property bool editing: (base.id ?? "") !== ""
    readonly property bool sticky: mode === "sticky"
    readonly property var protocols: ["vless", "vmess", "trojan"]
    readonly property var form: Object.assign({}, base, {
        name: nameField.text, providerId: dlg.providerId, providerName: dlg.providerName, providerIds: dlg.providerIds,
        mode: dlg.mode, protocol: dlg.protocol, regionMode: dlg.regionMode, region: regionField.text,
        randomRegions: randomField.text, publicHost: hostField.text, sessionCount: countField.text,
        idleRelease: idleField.text, preallocate: dlg.preallocate, enabled: dlg.enabledOn })
    readonly property string problem: serverResidential.channelProblem(form)

    function load(f) {
        base = { id: f.id, version: f.version, wsKind: f.wsKind };
        providerId = f.providerId; providerName = f.providerName; providerIds = f.providerIds;
        mode = f.mode; protocol = f.protocol; regionMode = f.regionMode; preallocate = f.preallocate; enabledOn = f.enabled;
        nameField.text = f.name; regionField.text = f.region; randomField.text = f.randomRegions;
        hostField.text = f.publicHost; countField.text = f.sessionCount; idleField.text = f.idleRelease;
    }
    function openNew() { load(serverResidential.channelForm("")); error = ""; busy = false; flick.contentY = 0; open(); }
    function openEdit(id) { load(serverResidential.channelForm(id)); error = ""; busy = false; flick.contentY = 0; open(); }
    // screenshot mode: a new channel as a user would fill it
    function demoFill() { openNew(); nameField.text = "outlook-渠道1"; hostField.text = "res.example.com"; }
    function pickProvider(id) {
        const f = serverResidential.withProvider(form, id);
        providerId = f.providerId; providerName = f.providerName; providerIds = f.providerIds;
        regionMode = f.regionMode; regionField.text = f.region; randomField.text = f.randomRegions;
    }
    function toggled(list, id) {
        const i = list.indexOf(id);
        return i < 0 ? list.concat([id]) : list.filter(x => x !== id);
    }
    function submit() {
        busy = true;
        error = "";
        serverResidential.saveChannel(form);
    }
    Connections {
        target: serverResidential
        function onSaved(kind, ok, error) {
            if (!dlg.opened || kind !== "channel") return;
            dlg.busy = false;
            if (ok) dlg.close(); else dlg.error = error;
        }
    }

    component Label: Text { color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    component Hint: Text { Layout.fillWidth: true; wrapMode: Text.Wrap; color: Theme.textFaint; font.pixelSize: Theme.fontCaption }

    title: editing ? "编辑渠道" : "新建渠道"
    text: editing ? "修改渠道的地区, 节点数量或空闲释放策略; 节点凭据与已分配出口保持不变"
                  : "粘滞渠道发布固定的客户端节点; 出口 IP 由守护进程按 TTL, 空闲策略和 next 请求轮换"
    iconName: "route"
    dialogWidth: 620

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

            Label { text: "名称" }
            TextField { id: nameField; Layout.fillWidth: true; placeholderText: "例如 outlook-渠道1" }
            Label { text: "供应商" }
            Text { visible: dlg.editing; text: dlg.providerName; color: Theme.foreground; font.pixelSize: Theme.fontBody }
            Flow {
                visible: !dlg.editing
                Layout.fillWidth: true
                spacing: Theme.space2
                Repeater {
                    model: serverResidential.providers
                    delegate: Tag {
                        required property string rowId
                        required property string name
                        text: name
                        selected: dlg.providerId === rowId
                        onClicked: dlg.pickProvider(rowId)
                    }
                }
                Text { visible: serverResidential.providers.count === 0; text: "还没有供应商, 先新建一个"; color: Theme.textFaint; font.pixelSize: Theme.fontSmall }
            }
            Label { visible: !dlg.editing && serverResidential.providers.count > 1; text: "聚合节点 (CF 渠道挂多个 CF-Node, 可选)" }
            Flow {
                visible: !dlg.editing && serverResidential.providers.count > 1
                Layout.fillWidth: true
                spacing: Theme.space2
                Repeater {
                    model: serverResidential.providers
                    delegate: Tag {
                        required property string rowId
                        required property string name
                        visible: rowId !== dlg.providerId
                        text: name
                        iconName: "git-branch"
                        selected: dlg.providerIds.indexOf(rowId) >= 0
                        onClicked: dlg.providerIds = dlg.toggled(dlg.providerIds, rowId)
                    }
                }
            }
            RowLayout {
                Layout.fillWidth: true
                spacing: Theme.space4
                ColumnLayout {
                    spacing: Theme.space2
                    Label { text: "模式" }
                    SegmentedControl {
                        size: "sm"
                        enabled: !dlg.editing
                        model: ["粘滞 (可轮换 IP)", "透传 (供应商轮换)"]
                        currentIndex: dlg.sticky ? 0 : 1
                        onActivated: i => { dlg.mode = i === 0 ? "sticky" : "passthrough"; currentIndex = Qt.binding(() => dlg.sticky ? 0 : 1); }
                    }
                }
                ColumnLayout {
                    spacing: Theme.space2
                    Label { text: "客户端协议 (over WebSocket · TLS)" }
                    SegmentedControl {
                        size: "sm"
                        enabled: !dlg.editing
                        model: ["VLESS", "VMess", "Trojan"]
                        currentIndex: dlg.protocols.indexOf(dlg.protocol)
                        onActivated: i => { dlg.protocol = dlg.protocols[i]; currentIndex = Qt.binding(() => dlg.protocols.indexOf(dlg.protocol)); }
                    }
                }
            }
            GridLayout {
                visible: dlg.sticky
                Layout.fillWidth: true
                columns: 4
                columnSpacing: Theme.space2
                rowSpacing: Theme.space2
                Label { text: "节点数量" }
                TextField { id: countField; Layout.fillWidth: true; font.family: Theme.fontMono; validator: IntValidator { bottom: 0 } }
                Label { text: "空闲释放 (秒)" }
                TextField { id: idleField; Layout.fillWidth: true; font.family: Theme.fontMono; validator: IntValidator { bottom: 0 } }
            }
            Hint { visible: dlg.sticky; text: "每个节点有独立且稳定的客户端凭据; 减少数量从尾部释放; 空闲释放 0 表示保持分配" }
            RowLayout {
                visible: dlg.sticky
                Layout.fillWidth: true
                spacing: Theme.space2
                ToggleSwitch { checked: dlg.preallocate; onToggled: dlg.preallocate = checked }
                Label { Layout.fillWidth: true; text: "立即预分配全部出口 IP (默认关: 客户端第一次请求时才分配)"; wrapMode: Text.Wrap }
            }
            Label { text: "地区" }
            RowLayout {
                Layout.fillWidth: true
                spacing: Theme.space2
                SegmentedControl {
                    size: "sm"
                    model: ["固定地区", "应用层随机"]
                    currentIndex: dlg.regionMode === "application-random" ? 1 : 0
                    onActivated: i => { dlg.regionMode = i === 1 ? "application-random" : "fixed"; currentIndex = Qt.binding(() => dlg.regionMode === "application-random" ? 1 : 0); }
                }
                TextField { id: regionField; visible: dlg.regionMode === "fixed"; Layout.fillWidth: true; placeholderText: "如 US (留空用供应商默认)" }
                TextField { id: randomField; visible: dlg.regionMode !== "fixed"; Layout.fillWidth: true; placeholderText: "候选地区, 如 US, JP, GB" }
            }
            Label { text: "Cloudflare / 雷池域名" }
            TextField { id: hostField; Layout.fillWidth: true; font.family: Theme.fontMono; placeholderText: "proxy.example.com" }
            Hint { text: "渠道订阅只发布这个 HTTPS 443 域名; 内部环回端口, WebSocket 路径和节点凭据由守护进程生成, 不对客户端暴露" }
            RowLayout {
                Layout.fillWidth: true
                spacing: Theme.space2
                ToggleSwitch { checked: dlg.enabledOn; onToggled: dlg.enabledOn = checked }
                Label { text: dlg.enabledOn ? "启用" : "停用" }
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
            text: dlg.editing ? "保存修改" : "创建"
            kind: "primary"
            iconName: "save"
            loading: dlg.busy
            enabled: !dlg.busy && dlg.problem.length === 0
            onClicked: dlg.submit()
        }
    ]
}

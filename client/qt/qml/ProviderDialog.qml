// New or edited residential provider (节点 · 住宅 tab), the Web console's 供应商 dialog: a vendor preset, how it
// rotates, the gateway and its login or the URL the daemon fetches exits from, an optional upstream group, session
// limits and the default region. Logins and URLs are write-only: an edit starts them empty and leaves them as they
// are unless typed again. Checks and the request body are serverResidential's (models/residential_form.h).
//   ProviderDialog { id: dlg }   dlg.openNew()   dlg.openEdit(id)
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    property var base: ({})
    property string vendor: ""
    property string mode: "session-template"
    property string protocol: "http"
    property string upstream: ""
    property string expiry: "rotate"
    property string regionMode: "fixed"
    property string error: ""
    property bool busy: false
    readonly property bool editing: (base.id ?? "") !== ""
    readonly property bool fetch: mode === "api-list" || mode === "cf-worker" || mode === "hx-cf-wspxy"
    readonly property var modes: ["session-template", "per-request", "api-list", "cf-worker", "hx-cf-wspxy"]
    readonly property var protocols: serverResidential.protocolChoices(mode)
    readonly property var form: Object.assign({}, base, {
        name: nameField.text, vendor: dlg.vendor, protocol: dlg.protocol, rotationMode: dlg.mode,
        gatewayHost: hostField.text, gatewayPort: portField.text, upstreamGroupId: dlg.upstream,
        apiProxyUrl: apiProxyField.text, apiUrl: apiField.text, workerUrl: workerField.text,
        username: userField.text, password: passField.text, usernameTemplate: templateField.text,
        sessionTtl: ttlField.text, maxSessions: maxField.text, expiryPolicy: dlg.expiry,
        regionMode: dlg.regionMode, region: regionField.text, randomRegions: randomField.text })
    readonly property string problem: serverResidential.providerProblem(form)

    function load(f) {
        base = { id: f.id, version: f.version, enabled: f.enabled, apiUrlConfigured: f.apiUrlConfigured,
                 workerUrlConfigured: f.workerUrlConfigured, apiProxyConfigured: f.apiProxyConfigured,
                 credentialsConfigured: f.credentialsConfigured };
        vendor = f.vendor; mode = f.rotationMode; protocol = f.protocol; upstream = f.upstreamGroupId;
        expiry = f.expiryPolicy; regionMode = f.regionMode;
        nameField.text = f.name; hostField.text = f.gatewayHost; portField.text = f.gatewayPort;
        apiProxyField.text = f.apiProxyUrl; apiField.text = f.apiUrl; workerField.text = f.workerUrl;
        userField.text = f.username; passField.text = f.password; templateField.text = f.usernameTemplate;
        ttlField.text = f.sessionTtl; maxField.text = f.maxSessions; regionField.text = f.region; randomField.text = f.randomRegions;
    }
    function openNew() { load(serverResidential.providerForm("")); error = ""; busy = false; flick.contentY = 0; open(); }
    function openEdit(id) { load(serverResidential.providerForm(id)); error = ""; busy = false; flick.contentY = 0; open(); }
    function pickPreset(v) { const name = nameField.text; load(serverResidential.applyPreset(form, v)); if (v === "custom") nameField.text = name; }
    function pickMode(m) {
        mode = m;
        const choices = serverResidential.protocolChoices(m);
        if (choices.indexOf(protocol) < 0) protocol = choices[0];
    }
    function submit() {
        busy = true;
        error = "";
        serverResidential.saveProvider(form);
    }
    Connections {
        target: serverResidential
        function onSaved(kind, ok, error) {
            if (!dlg.opened || kind !== "provider") return;
            dlg.busy = false;
            if (ok) { passField.text = ""; dlg.close(); } else dlg.error = error;
        }
    }

    component Label: Text { color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    component Hint: Text { Layout.fillWidth: true; wrapMode: Text.Wrap; color: Theme.textFaint; font.pixelSize: Theme.fontCaption }

    title: editing ? "编辑供应商" : "新建供应商"
    text: editing ? "新配置在下一次会话分配或到期换 IP 时生效; 账密与链接只写入不回显, 留空则保留原值"
                  : "选择预设会自动填入网关与用户名模板; 保存后用「测试」确认出口 IP"
    iconName: "house"
    dialogWidth: 640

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

            Label { visible: !dlg.editing; text: "预设" }
            Flow {
                visible: !dlg.editing
                Layout.fillWidth: true
                spacing: Theme.space2
                Repeater {
                    model: serverResidential.presets
                    delegate: Tag {
                        required property var modelData
                        text: modelData.label + (modelData.verified ? "" : " (未校验)")
                        selected: dlg.vendor === modelData.vendor
                        onClicked: dlg.pickPreset(modelData.vendor)
                    }
                }
                Tag { text: "自定义"; selected: dlg.vendor === "custom"; onClicked: dlg.pickPreset("custom") }
            }
            Label { text: "名称" }
            TextField { id: nameField; Layout.fillWidth: true; placeholderText: "例如 bestproxy-主账号" }
            Label { text: "轮换模式" }
            SegmentedControl {
                size: "sm"
                model: ["粘滞会话", "每请求轮换", "API 提取", "CF Worker", "HX-CF-WsPxy"]
                currentIndex: dlg.modes.indexOf(dlg.mode)
                onActivated: i => { dlg.pickMode(dlg.modes[i]); currentIndex = Qt.binding(() => dlg.modes.indexOf(dlg.mode)); }
            }
            Label { text: "协议" }
            SegmentedControl {
                size: "sm"
                model: dlg.protocols.map(p => p.toUpperCase())
                currentIndex: dlg.protocols.indexOf(dlg.protocol)
                onActivated: i => { dlg.protocol = dlg.protocols[i]; currentIndex = Qt.binding(() => dlg.protocols.indexOf(dlg.protocol)); }
            }
            Text {
                visible: dlg.mode !== "cf-worker" && ["bestproxy", "bestproxy-api", "rapidproxy"].indexOf(dlg.vendor) >= 0 && dlg.protocol !== "http"
                text: (dlg.vendor === "rapidproxy" ? "RapidProxy" : "BestProxy") + " 出口节点按 HTTP 代理使用, 请选回 HTTP"
                color: Theme.warning
                font.pixelSize: Theme.fontCaption
            }

            Label { visible: dlg.mode === "hx-cf-wspxy" || dlg.mode === "api-list"; text: dlg.mode === "api-list" ? "API 提取链接 (只写入, 不回显)" : "HX-CF-WsPxy 控制面 (只写入, 不回显)" }
            TextField {
                id: apiField
                visible: dlg.mode === "hx-cf-wspxy" || dlg.mode === "api-list"
                Layout.fillWidth: true
                font.family: Theme.fontMono
                placeholderText: dlg.base.apiUrlConfigured ? "已配置, 留空保持当前地址; 粘贴新的可替换"
                               : dlg.mode === "api-list" ? "https://bestproxy.com/api/v2/...?app_key=...&num=8&cc=US&life=60&format=json"
                               : "http://127.0.0.1:2470"
            }
            Hint {
                visible: apiField.visible
                text: dlg.mode === "api-list" ? "供应商面板的完整 API 链接; 守护进程加密保存, 客户端建立会话或换 IP 时才实时请求新的 IP:port"
                                              : "本机 SessionPlane origin; 控制面 POST /session 开会话, next 调用 /rotate 换 colo"
            }
            Label { visible: dlg.mode === "cf-worker"; text: "CF Worker 面板链接 (只写入, 不回显)" }
            TextField {
                id: workerField
                visible: dlg.mode === "cf-worker"
                Layout.fillWidth: true
                font.family: Theme.fontMono
                placeholderText: dlg.base.workerUrlConfigured ? "已配置, 留空保持当前链接; 粘贴新的可替换" : "https://<worker-domain>/<securePath>/sub/raw?app=xray"
            }
            GridLayout {
                visible: !dlg.fetch
                Layout.fillWidth: true
                columns: 4
                columnSpacing: Theme.space2
                rowSpacing: Theme.space2
                Label { text: "网关地址" }
                TextField { id: hostField; Layout.fillWidth: true; font.family: Theme.fontMono; placeholderText: "proxy.bestproxy.com" }
                Label { text: "端口" }
                TextField { id: portField; implicitWidth: 90; font.family: Theme.fontMono; validator: IntValidator { bottom: 1; top: 65535 } }
                Label { text: "账号" }
                TextField { id: userField; Layout.fillWidth: true; placeholderText: dlg.base.credentialsConfigured ? "已配置, 留空保留" : "子用户账号" }
                Label { text: "密码" }
                TextField { id: passField; implicitWidth: 160; echoMode: TextInput.Password; placeholderText: dlg.base.credentialsConfigured ? "留空保留" : "子用户密码" }
            }
            Label { visible: !dlg.fetch; text: "用户名模板" }
            TextField { id: templateField; visible: !dlg.fetch; Layout.fillWidth: true; font.family: Theme.fontMono }
            Hint { visible: !dlg.fetch; text: "支持 {user} {session} {region} {country} {city} {ttl}" }

            Label { text: "上游代理组 (链式代理: 监听器 → 住宅节点 → 上游组 → 网关)" }
            Flow {
                Layout.fillWidth: true
                spacing: Theme.space2
                Tag { text: "不使用上游"; selected: dlg.upstream === ""; onClicked: dlg.upstream = "" }
                Repeater {
                    model: serverResidential.groupChoices
                    delegate: Tag {
                        required property var modelData
                        text: modelData.name
                        iconName: "link"
                        selected: dlg.upstream === modelData.id
                        onClicked: dlg.upstream = modelData.id
                    }
                }
            }
            Label { text: "API 上游代理 (可选, 只写入)" }
            TextField {
                id: apiProxyField
                Layout.fillWidth: true
                font.family: Theme.fontMono
                placeholderText: dlg.base.apiProxyConfigured ? "已配置, 留空保持当前代理; 支持 http:// https:// socks5://" : "例如 http://127.0.0.1:7890 或 socks5://127.0.0.1:1080"
            }
            GridLayout {
                Layout.fillWidth: true
                columns: 4
                columnSpacing: Theme.space2
                rowSpacing: Theme.space2
                Label { text: dlg.vendor === "bestproxy" ? "life (分钟)" : dlg.vendor === "rapidproxy" ? "stime (分钟)" : "会话 TTL (秒)" }
                TextField { id: ttlField; Layout.fillWidth: true; font.family: Theme.fontMono; validator: IntValidator { bottom: 0 } }
                Label { text: "最大并发会话" }
                TextField { id: maxField; Layout.fillWidth: true; font.family: Theme.fontMono; validator: IntValidator { bottom: 0 } }
            }
            Label { text: "IP 到期处理" }
            SegmentedControl {
                size: "sm"
                model: ["保留客户端会话并换 IP", "终止客户端会话"]
                currentIndex: dlg.expiry === "expire" ? 1 : 0
                onActivated: i => { dlg.expiry = i === 1 ? "expire" : "rotate"; currentIndex = Qt.binding(() => dlg.expiry === "expire" ? 1 : 0); }
            }
            Label { text: "默认地区" }
            RowLayout {
                Layout.fillWidth: true
                spacing: Theme.space2
                SegmentedControl {
                    size: "sm"
                    model: ["固定地区", "应用层随机"]
                    currentIndex: dlg.regionMode === "application-random" ? 1 : 0
                    onActivated: i => { dlg.regionMode = i === 1 ? "application-random" : "fixed"; currentIndex = Qt.binding(() => dlg.regionMode === "application-random" ? 1 : 0); }
                }
                TextField { id: regionField; visible: dlg.regionMode === "fixed"; Layout.fillWidth: true; placeholderText: "如 US (留空用提取链接的)" }
                TextField { id: randomField; visible: dlg.regionMode !== "fixed"; Layout.fillWidth: true; placeholderText: "候选地区, 如 US, JP, GB" }
            }
            Hint { visible: dlg.regionMode !== "fixed"; text: "每次取住宅 IP 前用密码学安全随机数从候选地区里选一个, 覆盖提取链接里的 cc / country / region" }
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
            text: dlg.editing ? "保存" : "创建"
            kind: "primary"
            iconName: "save"
            loading: dlg.busy
            enabled: !dlg.busy && dlg.problem.length === 0
            onClicked: dlg.submit()
        }
    ]
}

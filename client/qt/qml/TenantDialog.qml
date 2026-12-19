// New or edited unified-entry tenant (中转 page), the Web console's 新建租户 form: a name (the first part of every
// connection username, fixed once created), pools it may draw exits from, proxy groups it may use, a residential
// traffic cap and a note. A new tenant's password comes back once and the page shows it like a reset.
//   TenantDialog { id: dlg }   dlg.openNew()   dlg.openEdit(id)
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    property var base: ({})
    property var pools: []
    property string error: ""
    property bool busy: false
    readonly property bool editing: (base.id ?? "") !== ""
    readonly property var allPools: [{ value: "resi", text: "resi · 真住宅 (按流量计费)" }, { value: "subresi", text: "subresi · 订阅中的住宅节点" },
                                     { value: "sub", text: "sub · 普通订阅节点" }, { value: "direct", text: "direct · 本机出口" }]
    readonly property var form: Object.assign({}, base, { name: nameField.text, note: noteField.text, quota: quotaField.text,
                                                          pools: dlg.pools, groups: groupsField.text })
    readonly property string problem: serverEntry.tenantProblem(form)

    function load(f) {
        base = { id: f.id, version: f.version };
        pools = f.pools;
        nameField.text = f.name; noteField.text = f.note; quotaField.text = f.quota; groupsField.text = f.groups;
        error = "";
        busy = false;
    }
    function openNew() { load(serverEntry.tenantForm("")); open(); }
    function openEdit(id) { load(serverEntry.tenantForm(id)); open(); }
    function toggled(list, id) {
        const i = list.indexOf(id);
        return i < 0 ? list.concat([id]) : list.filter(x => x !== id);
    }
    Connections {
        target: serverEntry
        function onTenantSaved(ok, error) {
            if (!dlg.opened) return;
            dlg.busy = false;
            if (ok) dlg.close(); else dlg.error = error;
        }
    }

    component Label: Text { color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }

    title: editing ? "编辑租户 " + nameField.text : "新建租户"
    text: editing ? "名称是连接用户名的开头, 建好后不能改; 改池或代理组立刻作用于新连接"
                  : "建好后密码只显示一次; 用户名写成 名称-pool-sub-cc-us-session-任务名 选出口"
    iconName: "user"
    dialogWidth: 560

    Label { text: "名称" }
    TextField { id: nameField; Layout.fillWidth: true; enabled: !dlg.editing; font.family: Theme.fontMono; placeholderText: "字母, 数字, 下划线"; maximumLength: 64 }
    Label { text: "可用的池" }
    Flow {
        Layout.fillWidth: true
        spacing: Theme.space2
        Repeater {
            model: dlg.allPools
            delegate: Tag {
                required property var modelData
                text: modelData.text
                selected: dlg.pools.indexOf(modelData.value) >= 0
                onClicked: dlg.pools = dlg.toggled(dlg.pools, modelData.value)
            }
        }
    }
    Label { text: "可用的代理组" }
    TextField { id: groupsField; Layout.fillWidth: true; placeholderText: "组名, 逗号分隔; * 为全部; 留空不给" }
    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.space2
        ColumnLayout {
            Layout.fillWidth: true
            spacing: Theme.space2
            Label { text: "住宅流量上限 (GB)" }
            TextField { id: quotaField; Layout.fillWidth: true; font.family: Theme.fontMono; placeholderText: "留空为不限"; validator: DoubleValidator { bottom: 0 } }
        }
        ColumnLayout {
            Layout.fillWidth: true
            spacing: Theme.space2
            Label { text: "备注" }
            TextField { id: noteField; Layout.fillWidth: true; placeholderText: "可选" }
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
            iconName: dlg.editing ? "save" : "plus"
            loading: dlg.busy
            enabled: !dlg.busy && dlg.problem.length === 0
            onClicked: { dlg.busy = true; dlg.error = ""; serverEntry.saveTenant(dlg.form); }
        }
    ]
}

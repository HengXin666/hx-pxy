// Enhancement layers of one scope (a profile id or "global"): merge / rules / proxies / groups / script.
// Saving compiles on the daemon; a 422 compile error is shown inline and nothing is saved.
import QtQuick
import QtQuick.Layouts

Rectangle {
    id: ed
    property string scope: "global"
    property string scopeName: "全局"
    property string kind: "merge"
    property bool dirty: false
    property bool loading: false
    property bool saving: false
    property string error: ""
    property bool demoPending: false
    readonly property var kinds: [
        { value: "merge", label: "Merge", hint: "YAML, 深合并; 支持 prepend-rules / append-proxies 等" },
        { value: "rules", label: "Rules", hint: "YAML {prepend, append, delete}: 规则前插 / 后插 / 删除" },
        { value: "proxies", label: "Proxies", hint: "YAML {prepend, append, delete}: 节点, delete 按名字" },
        { value: "groups", label: "Groups", hint: "YAML {prepend, append, delete}: 代理组, delete 按名字" },
        { value: "script", label: "Script", hint: "JS function main(config, profileName), 最后执行, 2 秒超时" }
    ]
    function hintFor(k) { for (const x of kinds) if (x.value === k) return x.hint; return ""; }
    function load() {
        loading = true;
        error = "";
        backend.loadEnhancement(scope, kind);
    }
    function open(s, name, k) {
        scope = s;
        scopeName = name;
        if (k) kind = k;
        load();
    }
    function save() {
        saving = true;
        error = "";
        backend.saveEnhancement(scope, kind, editor.text);
    }
    Component.onCompleted: load()

    radius: Theme.radiusXl
    color: Theme.card
    border.color: Theme.border

    Connections {
        target: backend
        function onEnhancementLoaded(scope, kind, text, error) {
            if (scope !== ed.scope || kind !== ed.kind) return;
            ed.loading = false;
            editor.text = text;
            ed.error = error;
            ed.dirty = false;
            if (ed.demoPending) {
                ed.demoPending = false;
                editor.text = text + "INVALID: true\n";
                ed.save();
            }
        }
        function onEnhancementSaved(scope, kind, ok, error) {
            if (scope !== ed.scope || kind !== ed.kind) return;
            ed.saving = false;
            ed.error = ok ? "" : error;
            if (ok) ed.dirty = false;
        }
        function onConnectedChanged() { if (backend.connected) ed.load(); }
    }

    ColumnLayout {
        anchors.fill: parent
        anchors.margins: 16
        spacing: 10

        RowLayout {
            Layout.fillWidth: true
            spacing: 8
            Icon { size: 16; path: Icons.code; color: Theme.mutedForeground }
            Text { text: "增强"; color: Theme.foreground; font.pixelSize: 14; font.weight: Font.DemiBold }
            Badge { text: ed.scopeName; tint: ed.scope === "global" ? Theme.info : Theme.brand }
            Item { Layout.fillWidth: true }
            PillButton {
                visible: ed.scope !== "global"
                text: "全局增强"
                size: 28
                onClicked: ed.open("global", "全局")
            }
        }
        Segmented {
            Layout.fillWidth: false
            itemWidth: 74
            value: ed.kind
            options: ed.kinds.map(k => ({ label: k.label, value: k.value }))
            onPicked: v => { ed.kind = v; ed.load(); }
        }
        Text {
            Layout.fillWidth: true
            text: ed.hintFor(ed.kind)
            color: Theme.mutedForeground
            font.pixelSize: 12
            elide: Text.ElideRight
        }
        CodeEditor {
            id: editor
            Layout.fillWidth: true
            Layout.fillHeight: true
            invalid: ed.error.length > 0
            textArea.onTextChanged: if (!ed.loading) ed.dirty = true
        }
        Rectangle {
            visible: ed.error.length > 0
            Layout.fillWidth: true
            implicitHeight: errRow.implicitHeight + 16
            radius: Theme.radiusMd
            color: Qt.rgba(Theme.destructive.r, Theme.destructive.g, Theme.destructive.b, Theme.dark ? 0.14 : 0.08)
            RowLayout {
                id: errRow
                anchors.fill: parent
                anchors.margins: 8
                anchors.leftMargin: 10
                spacing: 8
                Icon { size: 15; path: Icons.error; color: Theme.destructive; Layout.alignment: Qt.AlignTop }
                Text {
                    Layout.fillWidth: true
                    text: ed.error
                    color: Theme.destructive
                    font.pixelSize: 12
                    font.family: Theme.fontMono
                    wrapMode: Text.Wrap
                }
            }
        }
        RowLayout {
            Layout.fillWidth: true
            spacing: 8
            Text {
                text: ed.loading ? "读取中…" : ed.dirty ? "未保存的修改" : "已与守护进程同步"
                color: ed.dirty ? Theme.warning : Theme.textFaint
                font.pixelSize: 12
                Layout.fillWidth: true
            }
            PillButton { text: "还原"; size: 30; enabled: ed.dirty; onClicked: ed.load() }
            PillButton {
                text: "保存并校验"
                icon: Icons.check
                kind: "accent"
                size: 30
                busy: ed.saving
                enabled: backend.connected && !ed.loading
                onClicked: ed.save()
            }
        }
    }
}

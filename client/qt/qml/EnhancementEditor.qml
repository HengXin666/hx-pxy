// Enhancement layers of one scope (a profile id or "global"): merge / rules / proxies / groups / script,
// one tab each. Saving compiles on the daemon; a 422 compile error is shown inline (the line marked in the
// editor when the message names one) and nothing is saved.
import QtQuick
import QtQuick.Layouts
import HxUi

Card {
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
        { value: "merge", label: "Merge", hint: "YAML 深合并; 支持 prepend-rules / append-proxies 等" },
        { value: "rules", label: "Rules", hint: "YAML {prepend, append, delete}: 规则前插 / 后插 / 删除" },
        { value: "proxies", label: "Proxies", hint: "YAML {prepend, append, delete}: 节点, delete 按名字" },
        { value: "groups", label: "Groups", hint: "YAML {prepend, append, delete}: 代理组, delete 按名字" },
        { value: "script", label: "Script", hint: "JS function main(config, profileName), 最后执行, 2 秒超时" }
    ]
    readonly property int kindIndex: Math.max(0, kinds.findIndex(k => k.value === kind))
    // "yaml: line 3: ..." / "line 3, column 1" / "第 3 行" -> 3
    readonly property int errorLine: {
        const m = error.match(/line (\d+)/i) || error.match(/第\s*(\d+)\s*行/) || error.match(/:(\d+):\d+/);
        return m ? parseInt(m[1]) : -1;
    }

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
        backend.saveEnhancement(scope, kind, code.text);
    }
    Component.onCompleted: load()

    fillContent: true
    padding: Theme.space4
    spacing: Theme.space3

    Connections {
        target: backend
        function onEnhancementLoaded(scope, kind, text, error) {
            if (scope !== ed.scope || kind !== ed.kind) return;
            code.text = text;
            ed.error = error;
            ed.dirty = false;
            ed.loading = false;
            if (ed.demoPending) {
                ed.demoPending = false;
                code.text = text + "INVALID: true\n";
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

    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.space2
        Icon { name: "code"; size: 16; color: Theme.mutedForeground }
        Text { text: "增强"; color: Theme.foreground; font.pixelSize: Theme.fontBody + 1; font.weight: Font.DemiBold }
        Badge { text: ed.scopeName; tone: ed.scope === "global" ? "info" : "brand" }
        Text {
            Layout.fillWidth: true
            text: ed.kinds[ed.kindIndex].hint
            color: Theme.textFaint
            font.pixelSize: Theme.fontCaption
            elide: Text.ElideRight
        }
        Button { visible: ed.scope !== "global"; size: "sm"; kind: "ghost"; iconName: "layers"; text: "全局增强"; onClicked: ed.open("global", "全局") }
    }
    TabBar {
        Layout.fillWidth: true
        model: ed.kinds.map((k, i) => ({ text: k.label, dot: i === ed.kindIndex && ed.dirty }))
        currentIndex: ed.kindIndex
        onActivated: i => {
            ed.kind = ed.kinds[i].value;
            currentIndex = Qt.binding(() => ed.kindIndex);
            ed.load();
        }
    }
    CodeEditor {
        id: code
        Layout.fillWidth: true
        Layout.fillHeight: true
        placeholderText: ed.kind === "script" ? "function main(config, profileName) {\n  return config;\n}" : "# 空: 这一层不改任何东西"
        errorLine: ed.errorLine
        errorText: ed.error.replace(/^\s*第\s*\d+\s*行\s*[:：]\s*/, "")
        textArea.onTextChanged: if (!ed.loading) ed.dirty = true
    }
    // with a line number the editor marks the line and shows the message under it; otherwise here
    Banner {
        Layout.fillWidth: true
        shown: ed.error.length > 0 && ed.errorLine <= 0
        tone: "error"
        title: "编译失败, 没有保存"
        text: ed.error
    }
    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.space2
        Rectangle { implicitWidth: 7; implicitHeight: 7; radius: 4; color: ed.error.length > 0 ? Theme.destructive : ed.dirty ? Theme.warning : ed.loading ? Theme.textFaint : Theme.success }
        Text {
            Layout.fillWidth: true
            text: ed.loading ? "读取中…" : ed.error.length > 0 ? "编译失败, 没有保存" : ed.dirty ? "未保存的修改" : "已与守护进程同步"
            color: ed.error.length > 0 ? Theme.destructive : ed.dirty ? Theme.warning : Theme.textFaint
            font.pixelSize: Theme.fontSmall
        }
        Button { size: "sm"; kind: "ghost"; iconName: "rotate-ccw"; text: "还原"; enabled: ed.dirty; onClicked: ed.load() }
        Button {
            size: "sm"
            kind: "primary"
            iconName: "save"
            text: "保存并校验"
            loading: ed.saving
            enabled: backend.connected && !ed.loading && !ed.saving
            onClicked: ed.save()
        }
    }
}

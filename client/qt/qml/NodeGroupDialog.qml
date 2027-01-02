// 新建 / 编辑自建节点组 (docs/CLIENT_API.md §3.4.4): a name, how Mihomo picks inside it (fastest, failover, spread
// or by hand) and its members, searched server-side across every subscription (ruleTopology.nodeGroups.members),
// so it stays fast with thousands of nodes. Picked members show as removable tags above the search.
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    readonly property var ng: ruleTopology.nodeGroups
    readonly property var types: ["url-test", "fallback", "load-balance", "select"]
    property var form: ({})
    property var picked: []
    property string error: ""
    property bool busy: false

    function openFor(name) {
        form = ng.formOf(name || "");
        picked = form.proxies || [];
        error = "";
        busy = false;
        nameField.text = form.name || "";
        intervalField.text = String(form.interval || 300);
        toleranceField.text = String(form.tolerance === undefined ? 50 : form.tolerance);
        memberField.text = "";
        ng.members.group = "";
        ng.members.query = "";
        ng.members.exclude = form.editing ? [form.name] : [];
        ng.members.reload();
        open();
        if (!form.editing) nameField.forceActiveFocus();
    }
    function toggle(name) {
        const i = picked.indexOf(name);
        const next = picked.slice();
        if (i >= 0) next.splice(i, 1); else next.push(name);
        picked = next;
    }
    function current() {
        return { name: nameField.text.trim(), type: form.type, proxies: picked, interval: parseInt(intervalField.text) || 0,
                 tolerance: parseInt(toleranceField.text) || 0, strategy: form.strategy || "", url: form.url || "" };
    }
    function submit() {
        const f = current();
        error = ng.formError(f);
        if (error !== "") return;
        busy = true;
        ng.save(f);
    }

    Connections {
        target: dlg.ng
        function onSaved(ok, err) {
            if (!dlg.opened) return;
            dlg.busy = false;
            if (ok) { backend.toast("已保存节点组 " + nameField.text.trim(), false); dlg.close(); }
            else dlg.error = err;
        }
        function onRemoved(ok, err) {
            if (!dlg.opened) return;
            dlg.busy = false;
            if (ok) { backend.toast("已删除节点组 " + dlg.form.name, false); dlg.close(); }
            else dlg.error = err;
        }
    }

    title: form.editing ? "编辑节点组 " + (form.name || "") : "新建节点组"
    text: "从任意订阅挑几个节点组成一组, 规则指向它时由 Mihomo 在组内挑节点, 吸收单个节点的波动"
    iconName: "package"
    dialogWidth: 560

    TextField {
        id: nameField
        Layout.fillWidth: true
        placeholderText: "组名, 如 我的美国"
        readOnly: !!dlg.form.editing
        iconName: "tag"
    }
    SegmentedControl {
        Layout.fillWidth: true
        size: "sm"
        model: ["自动最快", "故障转移", "负载均衡", "手动选择"]
        currentIndex: Math.max(0, dlg.types.indexOf(dlg.form.type))
        onActivated: i => { const f = dlg.form; f.type = dlg.types[i]; dlg.form = f; }
    }
    Text {
        Layout.fillWidth: true
        wrapMode: Text.Wrap
        color: Theme.mutedForeground
        font.pixelSize: Theme.fontCaption
        text: ({ "url-test": "定时测速, 用最快的节点 (差距小于容差时不换, 避免来回跳)",
                 "fallback": "按顺序用第一个可用的节点, 它挂了才换下一个",
                 "load-balance": "连接分散到各节点 (同一目标尽量走同一节点)",
                 "select": "像普通代理组一样, 在规则拓扑或代理页手动选" })[dlg.form.type] || ""
    }
    RowLayout {
        visible: dlg.form.type !== "select"
        Layout.fillWidth: true
        spacing: Theme.space3
        Text { text: "测速间隔 (秒)"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        TextField { id: intervalField; size: "sm"; Layout.preferredWidth: 90; inputMethodHints: Qt.ImhDigitsOnly }
        Text { visible: dlg.form.type === "url-test"; text: "容差 (ms)"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        TextField { id: toleranceField; visible: dlg.form.type === "url-test"; size: "sm"; Layout.preferredWidth: 80; inputMethodHints: Qt.ImhDigitsOnly }
        Item { Layout.fillWidth: true }
    }
    RowLayout {
        Layout.fillWidth: true
        Text {
            Layout.fillWidth: true
            text: "成员 · 已选 " + dlg.picked.length + " 个"
            color: Theme.foreground
            font.pixelSize: Theme.fontSmall
            font.weight: Font.DemiBold
        }
        Button { visible: dlg.picked.length > 0; size: "sm"; kind: "ghost"; text: "清空"; onClicked: dlg.picked = [] }
    }
    Flickable {
        visible: dlg.picked.length > 0
        Layout.fillWidth: true
        Layout.preferredHeight: Math.min(64, tags.implicitHeight)
        contentHeight: tags.implicitHeight
        clip: true
        boundsBehavior: Flickable.StopAtBounds
        Flow {
            id: tags
            width: parent.width
            spacing: Theme.space1
            Repeater {
                model: dlg.picked
                Tag { required property string modelData; text: modelData; removable: true; onRemoved: dlg.toggle(modelData) }
            }
        }
    }
    SearchField {
        id: memberField
        Layout.fillWidth: true
        size: "sm"
        placeholderText: "搜索节点或组 (名字, 协议)"
        onTextChanged: dlg.ng.members.query = text
    }
    Rectangle {
        Layout.fillWidth: true
        Layout.preferredHeight: 220
        radius: Theme.radiusMd
        color: "transparent"
        border.color: Theme.border
        ListView {
            id: memberList
            anchors.fill: parent
            anchors.margins: 1
            clip: true
            model: dlg.ng.members.results
            boundsBehavior: Flickable.StopAtBounds
            ScrollBar.vertical: ScrollBar {}
            section.property: "section"
            section.delegate: Text {
                required property string section
                leftPadding: Theme.space3
                topPadding: Theme.space1
                text: section
                color: Theme.textFaint
                font.pixelSize: Theme.fontCaption
                font.weight: Font.DemiBold
            }
            onAtYEndChanged: if (atYEnd && dlg.ng.members.hasMore) dlg.ng.members.loadMore()
            delegate: Item {
                id: mrow
                required property string name
                required property string type
                required property string kind
                required property int delay
                required property bool alive
                width: ListView.view.width
                height: 30
                CheckBox {
                    anchors.left: parent.left
                    anchors.leftMargin: Theme.space3
                    anchors.right: meta.left
                    anchors.verticalCenter: parent.verticalCenter
                    text: mrow.name
                    checked: dlg.picked.indexOf(mrow.name) >= 0
                    onToggled: dlg.toggle(mrow.name)
                }
                Row {
                    id: meta
                    anchors.right: parent.right
                    anchors.rightMargin: Theme.space3
                    anchors.verticalCenter: parent.verticalCenter
                    spacing: Theme.space2
                    Text { anchors.verticalCenter: parent.verticalCenter; text: mrow.type; color: Theme.textFaint; font.pixelSize: Theme.fontCaption }
                    LatencyPill { visible: mrow.kind === "node"; size: "sm"; quiet: true; enabled: false; delay: mrow.alive ? mrow.delay : -1 }
                }
            }
            footer: Item {
                width: ListView.view ? ListView.view.width : 0
                height: dlg.ng.members.loading ? 28 : 0
                Spinner { anchors.centerIn: parent; size: 14; running: dlg.ng.members.loading; visible: dlg.ng.members.loading }
            }
            EmptyState {
                anchors.centerIn: parent
                width: parent.width
                visible: memberList.count === 0 && !dlg.ng.members.loading
                iconName: "search"
                title: dlg.ng.members.error !== "" ? "读不到节点" : "没有匹配的节点"
                text: dlg.ng.members.error
            }
        }
    }
    Text {
        visible: dlg.error !== ""
        Layout.fillWidth: true
        text: dlg.error
        color: Theme.destructive
        font.pixelSize: Theme.fontSmall
        wrapMode: Text.Wrap
    }

    buttons: [
        Button { visible: !!dlg.form.editing; kind: "danger"; iconName: "trash-2"; text: "删除"; enabled: !dlg.busy; onClicked: { dlg.busy = true; dlg.ng.remove(dlg.form.name); } },
        Button { text: "取消"; onClicked: dlg.close() },
        Button { kind: "primary"; text: "保存"; loading: dlg.busy; enabled: !dlg.busy; onClicked: dlg.submit() }
    ]
}

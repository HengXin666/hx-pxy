// New proxy group (出口 page): a name, how it picks (strategy), what it draws from (sources of the node pool and
// other groups: 并联) and, optionally, a group it dials through (串联). A name the active profile already uses is
// flagged while typing; the daemon's name_conflict lands in the same place.
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    property string error: ""
    property bool busy: false
    property int strategyIndex: 1
    property var subs: []
    property var groups: []
    property string dialer: ""
    readonly property var strategyValues: ["manual", "url-test", "fallback", "round-robin", "consistent-hashing", "sticky-sessions"]
    readonly property bool clash: serverGroups.profileClash(nameField.text)

    function openNew(name) {
        nameField.text = name ?? "";
        error = "";
        busy = false;
        strategyIndex = 1;
        subs = [];
        groups = [];
        dialer = "";
        open();
    }
    function toggled(list, id) {
        const i = list.indexOf(id);
        return i < 0 ? list.concat([id]) : list.filter(x => x !== id);
    }
    function submit() {
        busy = true;
        error = "";
        serverGroups.create({ name: nameField.text, strategy: strategyValues[strategyIndex], subscriptionIds: subs,
                              groupIds: groups, dialerId: dialer });
    }
    Connections {
        target: serverGroups
        function onSaved(ok, error, code) {
            if (!dlg.opened) return;
            dlg.busy = false;
            if (ok) dlg.close(); else dlg.error = error;
        }
    }

    title: "新建代理组"
    text: "hx-pxy 自有的组, 由数据面编译; 中转监听器和站点别名按组出网"
    iconName: "layers"
    dialogWidth: 600

    Text { text: "名称"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    TextField {
        id: nameField
        Layout.fillWidth: true
        placeholderText: "如 美国落地"
        error: dlg.clash
        onTextChanged: dlg.error = ""
    }
    Text {
        visible: dlg.clash
        Layout.fillWidth: true
        wrapMode: Text.Wrap
        text: "当前配置里已有同名的组或节点, 保存会被拒绝 (name_conflict)"
        color: Theme.destructive
        font.pixelSize: Theme.fontCaption
    }

    Text { text: "选择方式"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    SegmentedControl {
        size: "sm"
        model: ["手动", "自动测速", "故障切换", "轮询", "按站点", "会话粘滞"]
        currentIndex: dlg.strategyIndex
        onActivated: i => dlg.strategyIndex = i
    }

    Text { text: "节点来源"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
    Flow {
        Layout.fillWidth: true
        spacing: Theme.space2
        Repeater {
            model: serverGroups.subscriptions
            delegate: Tag {
                required property var modelData
                text: modelData.name
                iconName: "cloud"
                selected: dlg.subs.indexOf(modelData.id) >= 0
                onClicked: dlg.subs = dlg.toggled(dlg.subs, modelData.id)
            }
        }
        Text {
            visible: serverGroups.subscriptions.length === 0
            text: "节点池还没有来源, 先在 节点 页添加"
            color: Theme.textFaint
            font.pixelSize: Theme.fontSmall
        }
    }

    Text { text: "并联: 把这些组也作为成员"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall; visible: serverGroups.groupChoices.length > 0 }
    Flow {
        Layout.fillWidth: true
        spacing: Theme.space2
        visible: serverGroups.groupChoices.length > 0
        Repeater {
            model: serverGroups.groupChoices
            delegate: Tag {
                required property var modelData
                text: modelData.name
                iconName: "git-branch"
                selected: dlg.groups.indexOf(modelData.id) >= 0
                onClicked: dlg.groups = dlg.toggled(dlg.groups, modelData.id)
            }
        }
    }

    Text { text: "串联: 经过这个组出网 (可选)"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall; visible: serverGroups.groupChoices.length > 0 }
    Flow {
        Layout.fillWidth: true
        spacing: Theme.space2
        visible: serverGroups.groupChoices.length > 0
        Tag { text: "直接出网"; selected: dlg.dialer === ""; onClicked: dlg.dialer = "" }
        Repeater {
            model: serverGroups.groupChoices
            delegate: Tag {
                required property var modelData
                text: modelData.name
                iconName: "link"
                selected: dlg.dialer === modelData.id
                onClicked: dlg.dialer = modelData.id
            }
        }
    }

    Banner { Layout.fillWidth: true; shown: dlg.error.length > 0; tone: "error"; text: dlg.error }

    buttons: [
        Button { text: "取消"; kind: "ghost"; onClicked: dlg.close() },
        Button {
            text: "创建"
            kind: "primary"
            loading: dlg.busy
            enabled: !dlg.busy && !dlg.clash && nameField.text.trim().length > 0 && (dlg.subs.length > 0 || dlg.groups.length > 0)
            onClicked: dlg.submit()
        }
    ]
}

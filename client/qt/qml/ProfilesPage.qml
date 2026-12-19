// 配置: profiles on the left (usage, expiry, refresh, set active, delete), the enhancement editor beside them
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Page {
    id: page
    property string editScope: "global"

    function closeOverlays() { addDlg.close(); importDlg.close(); confirm.close(); }
    function demoEditor() {
        editor.demoPending = true;
        editor.open("global", "全局", "merge");
    }
    function demoImport() {
        importDlg.reset();
        importDlg.open();
        importDlg.start();
    }

    scrollable: false
    title: "配置"
    subtitle: backend.profiles.count + " 个配置 · 当前 「" + backend.profiles.activeName + "」"
              + (width >= 1100 ? " · 增强层按 全局 → 配置 的顺序叠加" : "")
    actions: [
        Button { size: "sm"; kind: "ghost"; iconName: "download"; text: "从 Clash Verge 导入"; onClicked: { importDlg.reset(); importDlg.open(); } },
        Button { size: "sm"; kind: "secondary"; iconName: "file-text"; text: "本地配置"; onClicked: addDlg.openAs("local") },
        Button { size: "sm"; kind: "primary"; iconName: "plus"; text: "添加订阅"; onClicked: addDlg.openAs("remote") }
    ]

    RowLayout {
        Layout.fillWidth: true
        Layout.fillHeight: true
        spacing: Theme.space4

        ListView {
            id: list
            Layout.preferredWidth: Math.min(380, page.width * 0.4)
            Layout.fillHeight: true
            spacing: Theme.space3
            clip: true
            boundsBehavior: Flickable.StopAtBounds
            model: backend.profiles
            B.ScrollBar.vertical: ScrollBar {}
            delegate: ProfileRow {
                width: list.width - 2
                editing: page.editScope === profileId
                onEditRequested: { page.editScope = profileId; editor.open(profileId, name); }
                onDeleteRequested: {
                    confirm.profileId = profileId;
                    confirm.text = "删除配置「" + name + "」及其增强层? 订阅快照也会一并删除。";
                    confirm.open();
                }
            }
            EmptyState {
                anchors.centerIn: parent
                width: parent.width
                visible: list.count === 0
                iconName: "file-text"
                title: "还没有配置"
                text: "添加一个订阅, 或从 Clash Verge 一键导入"
                actionText: "添加订阅"
                actionIcon: "plus"
                onAction: addDlg.openAs("remote")
            }
        }
        EnhancementEditor {
            id: editor
            Layout.fillWidth: true
            Layout.fillHeight: true
            onScopeChanged: page.editScope = scope
        }
    }

    AddProfileDialog { id: addDlg }
    ImportDialog { id: importDlg }
    ConfirmDialog {
        id: confirm
        property string profileId
        title: "删除配置"
        confirmText: "删除"
        danger: true
        onAccepted: backend.deleteProfile(profileId)
    }
}

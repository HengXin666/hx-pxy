// 配置: profiles list (usage, expiry, refresh, set active, delete) and the enhancement editor beside it
import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Layouts

ColumnLayout {
    id: page
    spacing: 14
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

    PageHeader {
        Layout.leftMargin: 24
        Layout.rightMargin: 24
        Layout.topMargin: 22
        title: "配置"
        subtitle: backend.profiles.count + " 个配置 · 当前 「" + backend.profiles.activeName + "」"
        PillButton { text: "从 Clash Verge 导入"; icon: Icons.importIn; onClicked: { importDlg.reset(); importDlg.open(); } }
        PillButton { text: "本地配置"; icon: Icons.doc; onClicked: addDlg.openAs("local") }
        PillButton { text: "添加订阅"; icon: Icons.add; kind: "accent"; onClicked: addDlg.openAs("remote") }
    }

    RowLayout {
        Layout.fillWidth: true
        Layout.fillHeight: true
        Layout.leftMargin: 24
        Layout.rightMargin: 24
        Layout.bottomMargin: 24
        spacing: 14

        ListView {
            id: list
            Layout.preferredWidth: Math.min(400, page.width * 0.42)
            Layout.fillHeight: true
            spacing: 10
            clip: true
            boundsBehavior: Flickable.StopAtBounds
            model: backend.profiles
            ScrollBar.vertical: ScrollBar {}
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
                visible: list.count === 0
                icon: Icons.doc
                title: "还没有配置"
                hint: "添加一个订阅, 或从 Clash Verge 一键导入"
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
        onConfirmed: backend.deleteProfile(profileId)
    }
}

// 订阅 (配置): subscription cards on the left, the enhancement editor beside them. Dropping a YAML file adds it as a
// local profile; dropping a link opens 添加订阅 with it filled in.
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
    // a dropped file, link or text: files become local profiles, the first http(s) link a subscription
    function importDropped(urls, text) {
        let link = "";
        for (const u of urls) {
            const s = u.toString();
            if (s.startsWith("file:")) backend.addProfileFromFile(u);
            else if (/^https?:/.test(s) && !link) link = s;
        }
        if (!link && /^\s*https?:\/\/\S+\s*$/.test(text || "")) link = text.trim();
        if (link) addDlg.openWithUrl(link);
    }

    scrollable: false
    title: "订阅"
    subtitle: "节点和分流规则都从订阅来: 导入机场给的 Clash 订阅链接或本地 YAML, 点一下卡片切换使用哪份\n"
              + backend.profiles.count + " 份" + (backend.profiles.activeName.length > 0 ? " · 正在使用 " + backend.profiles.activeName : " · 还没有启用")
    actions: [
        InfoTip { anchors.verticalCenter: parent.verticalCenter; label: "了解更多"; text: "订阅 (配置, profile) = 一份 Clash / Mihomo 配置: 节点 + 代理组 + 规则。\n"
                + "「订阅」: 粘贴机场给的链接, 按间隔自动更新; 「本地」: 粘贴或拖入 YAML 文件; 「导入」: 从 Clash Verge Rev 搬过来。\n"
                + "「增强」(增强层, merge / script) 是叠加在订阅上的自定义改动: 加规则, 加节点, 改组; 订阅更新后仍然保留。"
                + " 每份订阅可以有自己的增强, 「全局增强」作用于所有订阅。" },
        Button { size: "sm"; kind: "ghost"; iconName: "download"; text: "导入"; tip: "从 Clash Verge Rev 导入订阅与增强"; onClicked: { importDlg.reset(); importDlg.open(); } },
        Button { size: "sm"; kind: "secondary"; iconName: "file-text"; text: "本地"; tip: "粘贴一份 Clash / Mihomo YAML (也可以直接把文件拖进来)"; onClicked: addDlg.openAs("local") },
        Button { size: "sm"; kind: "primary"; iconName: "plus"; text: "订阅"; tip: "添加远程订阅 (也可以把链接拖进来)"; onClicked: addDlg.openAs("remote") }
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
            add: Transition { NumberAnimation { properties: "opacity"; from: 0; to: 1; duration: Theme.durBase } }
            displaced: Transition { NumberAnimation { properties: "y"; duration: Theme.durBase; easing.type: Easing.OutCubic } }
            delegate: ProfileRow {
                width: list.width - 2
                x: 1
                editing: page.editScope === profileId
                onEditRequested: { page.editScope = profileId; editor.open(profileId, name); }
                onDeleteRequested: {
                    confirm.profileId = profileId;
                    confirm.text = "删除「" + name + "」和它的增强 (自定义改动)?";
                    confirm.open();
                }
            }
            EmptyState {
                anchors.centerIn: parent
                width: parent.width
                visible: list.count === 0
                iconName: "file-text"
                title: "还没有订阅"
                text: "点「+ 订阅」粘贴机场给的 Clash 订阅链接, 或把配置文件拖到这里; 从 Clash Verge Rev 迁移点「导入」"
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

    // drag a YAML file or a subscription link anywhere onto the page
    DropArea {
        id: drop
        parent: page
        anchors.fill: parent
        onDropped: ev => {
            page.importDropped(ev.hasUrls ? ev.urls : [], ev.hasText ? ev.text : "");
            ev.acceptProposedAction();
        }
        Rectangle {
            anchors.fill: parent
            anchors.margins: Theme.space3
            radius: Theme.radiusXl
            color: Qt.rgba(Theme.brand.r, Theme.brand.g, Theme.brand.b, 0.08)
            border.color: Theme.brand
            border.width: 2
            opacity: drop.containsDrag ? 1 : 0
            visible: opacity > 0
            Behavior on opacity { NumberAnimation { duration: Theme.durFast } }
            Column {
                anchors.centerIn: parent
                spacing: Theme.space2
                Icon { anchors.horizontalCenter: parent.horizontalCenter; name: "upload"; size: 32; color: Theme.brand }
                Text { text: "松开导入配置文件或订阅链接"; color: Theme.foreground; font.pixelSize: Theme.fontBody + 1; font.weight: Font.Medium }
            }
        }
    }

    AddProfileDialog { id: addDlg }
    ImportDialog { id: importDlg }
    ConfirmDialog {
        id: confirm
        property string profileId
        title: "删除订阅"
        confirmText: "删除"
        danger: true
        onAccepted: backend.deleteProfile(profileId)
    }
}

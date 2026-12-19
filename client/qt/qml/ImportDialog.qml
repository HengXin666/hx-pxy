// Import from Clash Verge Rev (POST /import/verge): choose the data dir (empty = default) and show the summary
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    property bool busy: false
    property var summary: null
    property string error: ""
    function start() {
        busy = true;
        error = "";
        summary = null;
        backend.importVerge(dirField.text.trim());
    }
    function reset() {
        busy = false;
        error = "";
        summary = null;
    }
    Connections {
        target: backend
        function onImportFinished(summary, error) {
            dlg.busy = false;
            dlg.summary = error.length > 0 ? null : summary;
            dlg.error = error;
            if (!dlg.opened) dlg.open();
        }
    }

    title: "从 Clash Verge 导入"
    text: "订阅, 增强层, 每组所选节点与端口设置; 可重复导入, 不会重复"
    iconName: "download"
    dialogWidth: 560

    RowLayout {
        spacing: Theme.space1
        Text { text: "Verge 数据目录"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        InfoTip {
            text: "读取 profiles.yaml (订阅与增强链), 全局 Merge.yaml / Script.js 与 verge.yaml (端口, 系统代理)。\n"
                  + "默认 ~/.local/share/io.github.clash-verge-rev.clash-verge-rev; 重复导入按 Verge uid 覆盖。"
        }
    }
    TextField {
        id: dirField
        Layout.fillWidth: true
        iconName: "folder"
        font.family: Theme.fontMono
        placeholderText: "留空 = 默认位置"
    }
    Card {
        visible: dlg.summary !== null
        variant: "filled"
        padding: Theme.space4
        spacing: Theme.space1
        StatusLine { text: "导入完成"; iconName: "circle-check"; tone: "success" }
        KeyValueRow { key: "订阅"; value: dlg.summary ? dlg.summary.profiles + " 个" : "" }
        KeyValueRow { key: "增强层"; value: dlg.summary ? dlg.summary.enhancements + " 个" : "" }
        KeyValueRow { key: "当前配置"; value: dlg.summary ? backend.profiles.activeName : "" }
        Repeater {
            model: dlg.summary ? dlg.summary.skipped : []
            delegate: Text {
                required property string modelData
                Layout.fillWidth: true
                text: "跳过 · " + modelData
                color: Theme.warning
                font.pixelSize: Theme.fontSmall
                wrapMode: Text.Wrap
            }
        }
    }
    Banner { Layout.fillWidth: true; shown: dlg.error.length > 0; tone: "error"; title: "导入失败"; text: dlg.error }

    buttons: [
        Button { text: dlg.summary ? "完成" : "取消"; kind: dlg.summary ? "primary" : "ghost"; onClicked: dlg.close() },
        Button {
            visible: dlg.summary === null
            text: "开始导入"
            iconName: "download"
            kind: "primary"
            loading: dlg.busy
            enabled: backend.connected && !dlg.busy
            onClicked: dlg.start()
        }
    ]
}

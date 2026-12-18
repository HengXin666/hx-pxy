// Import from Clash Verge Rev (POST /import/verge): choose the data dir (empty = default) and show the summary
import QtQuick
import QtQuick.Layouts

HxDialog {
    id: dlg
    title: "从 Clash Verge 导入"
    width: 520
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

    Text {
        Layout.fillWidth: true
        text: "导入 profiles.yaml 里的远程 / 本地订阅及其增强链, 全局 Merge.yaml / Script.js, 每组已选节点, 以及 verge.yaml 的端口与系统代理开关。重复导入按 Verge uid 覆盖, 不会产生重复。"
        color: Theme.mutedForeground
        font.pixelSize: 12
        wrapMode: Text.Wrap
    }
    Text { text: "Verge 数据目录"; color: Theme.mutedForeground; font.pixelSize: 12 }
    FieldBox {
        id: dirField
        Layout.fillWidth: true
        mono: true
        placeholder: "~/.local/share/io.github.clash-verge-rev.clash-verge-rev (留空用默认)"
    }

    Rectangle {
        visible: dlg.summary !== null
        Layout.fillWidth: true
        implicitHeight: sumCol.implicitHeight + 24
        radius: Theme.radiusLg
        color: Qt.rgba(Theme.success.r, Theme.success.g, Theme.success.b, Theme.dark ? 0.1 : 0.07)
        border.color: Qt.rgba(Theme.success.r, Theme.success.g, Theme.success.b, 0.35)
        ColumnLayout {
            id: sumCol
            x: 12; y: 12
            width: parent.width - 24
            spacing: 6
            RowLayout {
                spacing: 8
                Icon { size: 16; path: Icons.checkCircle; color: Theme.success }
                Text { text: "导入完成"; color: Theme.foreground; font.pixelSize: 14; font.weight: Font.DemiBold }
            }
            StatLine { label: "订阅"; value: dlg.summary ? dlg.summary.profiles + " 个" : "" }
            StatLine { label: "增强层"; value: dlg.summary ? dlg.summary.enhancements + " 个" : "" }
            StatLine { label: "当前配置"; value: dlg.summary ? backend.profiles.activeName : ""; mono: false }
            Text {
                visible: dlg.summary !== null && dlg.summary.skipped.length > 0
                text: "跳过:"
                color: Theme.warning
                font.pixelSize: 12
            }
            Repeater {
                model: dlg.summary ? dlg.summary.skipped : []
                delegate: Text {
                    required property string modelData
                    Layout.fillWidth: true
                    text: "· " + modelData
                    color: Theme.mutedForeground
                    font.pixelSize: 12
                    wrapMode: Text.Wrap
                }
            }
        }
    }
    Text {
        visible: dlg.error.length > 0
        Layout.fillWidth: true
        text: dlg.error
        color: Theme.destructive
        font.pixelSize: 12
        wrapMode: Text.Wrap
    }
    footer: [
        Item { Layout.fillWidth: true },
        PillButton { text: dlg.summary ? "完成" : "取消"; onClicked: dlg.close() },
        PillButton {
            visible: dlg.summary === null
            text: "开始导入"
            icon: Icons.importIn
            kind: "accent"
            busy: dlg.busy
            enabled: backend.connected
            onClicked: dlg.start()
        }
    ]
}

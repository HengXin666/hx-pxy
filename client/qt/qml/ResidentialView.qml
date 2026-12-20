// 节点 · 住宅 tab: residential channels (the stable client entry, the vendor exit rotated behind it) and providers.
// Rotate a channel, test a provider, create or edit either (ProviderDialog / ChannelDialog), delete either.
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Flickable {
    id: view
    function closeOverlays() { confirm.close(); providerDlg.close(); channelDlg.close(); }
    // screenshot mode: "nodes-provider" edits the first provider, "nodes-channel" opens a new channel
    property string demoName: ""
    Connections {
        target: serverResidential.providers
        function onCountChanged() { if (view.demoName.length > 0) view.demo(view.demoName); }
    }
    function demo(name) {
        demoName = name;
        if (serverResidential.providers.count === 0) return;  // again once the providers are in
        demoName = "";
        if (name === "nodes-provider") providerDlg.openEdit(serverResidential.providers.idAt(0));
        if (name === "nodes-channel") channelDlg.demoFill();
    }

    clip: true
    contentHeight: col.implicitHeight
    boundsBehavior: Flickable.StopAtBounds
    B.ScrollBar.vertical: ScrollBar {}

    component Cell: Text {
        color: Theme.mutedForeground
        font.pixelSize: Theme.fontSmall
        elide: Text.ElideRight
    }

    ColumnLayout {
        id: col
        width: view.width
        spacing: Theme.space4

        Banner { Layout.fillWidth: true; shown: serverResidential.error.length > 0; tone: "error"; text: serverResidential.error }

        Card {
            Layout.fillWidth: true
            title: "渠道"
            subtitle: "客户端连固定的入口, 住宅出口由守护进程在背后轮换"
            actions: [Button { size: "sm"; kind: "secondary"; iconName: "plus"; text: "新建渠道"; enabled: serverResidential.providers.count > 0; onClicked: channelDlg.openNew() }]
            Repeater {
                model: serverResidential.channels
                delegate: RowLayout {
                    id: ch
                    required property string rowId
                    required property string name
                    required property string providerText
                    required property bool sticky
                    required property string modeText
                    required property string regionText
                    required property string kindText
                    required property string endpointText
                    required property bool endpointWarn
                    required property string sessionText
                    required property string exitIp
                    required property int rotateCount
                    required property var model
                    Layout.fillWidth: true
                    spacing: Theme.space3
                    ColumnLayout {
                        Layout.fillWidth: true
                        Layout.preferredWidth: 100
                        spacing: 2
                        RowLayout {
                            spacing: Theme.space2
                            Text { text: ch.name; color: Theme.foreground; font.pixelSize: Theme.fontBody; font.weight: Font.Medium }
                            Badge { text: ch.modeText; tone: ch.sticky ? "brand" : "neutral" }
                            Badge { text: ch.kindText; tone: "neutral" }
                        }
                        Cell { Layout.fillWidth: true; text: ch.providerText + " · " + ch.regionText }
                    }
                    ColumnLayout {
                        Layout.preferredWidth: 240
                        Layout.maximumWidth: 240
                        spacing: 2
                        Cell { Layout.fillWidth: true; text: ch.endpointText; font.family: Theme.fontMono; color: ch.endpointWarn ? Theme.warning : Theme.foreground }
                        Cell { Layout.fillWidth: true; text: ch.sessionText + (ch.rotateCount > 0 ? " · 轮换 " + ch.rotateCount + " 次" : "") }
                    }
                    Cell { Layout.preferredWidth: 130; Layout.maximumWidth: 130; text: ch.exitIp.length > 0 ? ch.exitIp : "出口未记录"; font.family: Theme.fontMono }
                    Button {
                        size: "sm"; kind: "secondary"; iconName: "rotate-ccw"; text: "轮换"
                        loading: ch.model.rotating === true
                        enabled: ch.model.rotating !== true
                        tip: "换一个住宅出口"
                        onClicked: serverResidential.rotateChannel(ch.rowId)
                    }
                    IconButton { iconName: "pencil"; size: 26; iconSize: 14; tip: "编辑渠道"; onClicked: channelDlg.openEdit(ch.rowId) }
                    IconButton {
                        iconName: "trash-2"; size: 26; iconSize: 14; tip: "删除渠道"
                        onClicked: { confirm.kind = "channel"; confirm.targetId = ch.rowId; confirm.text = "删除渠道「" + ch.name + "」及它的入口?"; confirm.open(); }
                    }
                }
            }
            Cell {
                visible: serverResidential.channels.count === 0 && !serverResidential.loading
                text: serverResidential.providers.count === 0 ? "还没有住宅渠道; 先在下面新建供应商, 再新建渠道" : "还没有住宅渠道"
            }
        }

        Card {
            Layout.fillWidth: true
            title: "供应商"
            subtitle: "住宅代理厂商的网关或提取 API; 凭据由守护进程加密保存, 这里不回显"
            actions: [Button { size: "sm"; kind: "secondary"; iconName: "plus"; text: "新建供应商"; onClicked: providerDlg.openNew() }]
            Repeater {
                model: serverResidential.providers
                delegate: RowLayout {
                    id: pv
                    required property string rowId
                    required property string name
                    required property string vendor
                    required property string protocol
                    required property string rotationText
                    required property string regionText
                    required property string gatewayText
                    required property string upstreamText
                    required property string sessionText
                    required property bool enabled
                    required property var model
                    Layout.fillWidth: true
                    spacing: Theme.space3
                    opacity: enabled ? 1 : 0.6
                    ColumnLayout {
                        Layout.fillWidth: true
                        Layout.preferredWidth: 100
                        spacing: 2
                        RowLayout {
                            spacing: Theme.space2
                            Text { text: pv.name; color: Theme.foreground; font.pixelSize: Theme.fontBody; font.weight: Font.Medium }
                            Badge { text: pv.protocol; tone: "neutral" }
                            Badge { text: pv.rotationText; tone: "info" }
                        }
                        Cell { Layout.fillWidth: true; text: pv.vendor + " · " + pv.regionText + " · " + pv.sessionText }
                    }
                    ColumnLayout {
                        Layout.preferredWidth: 240
                        Layout.maximumWidth: 240
                        spacing: 2
                        Cell { Layout.fillWidth: true; text: pv.gatewayText; font.family: Theme.fontMono; color: Theme.foreground }
                        Cell { Layout.fillWidth: true; text: pv.upstreamText }
                    }
                    Cell {
                        Layout.preferredWidth: 130
                        Layout.maximumWidth: 130
                        text: (pv.model.testText ?? "").length > 0 ? pv.model.testText : "未测试"
                        color: (pv.model.testText ?? "").startsWith("可用") ? Theme.success
                             : (pv.model.testText ?? "").length > 0 ? Theme.destructive : Theme.mutedForeground
                    }
                    Button {
                        size: "sm"; kind: "secondary"; iconName: "gauge"; text: "测试"
                        loading: pv.model.testing === true
                        enabled: pv.model.testing !== true
                        tip: "经网关取一次出口 IP"
                        onClicked: serverResidential.testProvider(pv.rowId)
                    }
                    IconButton { iconName: "pencil"; size: 26; iconSize: 14; tip: "编辑供应商"; onClicked: providerDlg.openEdit(pv.rowId) }
                    IconButton {
                        iconName: "trash-2"; size: 26; iconSize: 14; tip: "删除供应商"
                        onClicked: { confirm.kind = "provider"; confirm.targetId = pv.rowId; confirm.text = "删除供应商「" + pv.name + "」? 仍被渠道使用时会被拒绝"; confirm.open(); }
                    }
                }
            }
            Cell {
                visible: serverResidential.providers.count === 0 && !serverResidential.loading
                text: "还没有住宅供应商"
            }
        }
    }

    ProviderDialog { id: providerDlg }
    ChannelDialog { id: channelDlg }
    ConfirmDialog {
        id: confirm
        property string kind: ""
        property string targetId: ""
        title: "删除"
        confirmText: "删除"
        danger: true
        onAccepted: kind === "channel" ? serverResidential.removeChannel(targetId) : serverResidential.removeProvider(targetId)
    }
}

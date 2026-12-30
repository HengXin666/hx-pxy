// Detail panel for one connection, sliding in from the right of the 连接 table (Mihomo Party style): host with
// its product mark, the full chain as chips (rule → group → … → node), rule and payload, process, network,
// source, destination, upload / download totals and rates, start time and age, and 关闭连接. It re-reads its one row
// (ConnectionModel.get) after each snapshot only while open; a connection that ends stays shown as 已结束.
import QtQuick
import QtQuick.Layouts
import HxUi

Rectangle {
    id: drawer
    property string connId: ""
    property var d: ({})
    property bool gone: false
    property real nowMs: Date.now()
    readonly property bool open: connId !== ""
    signal closed()

    function show(id) {
        connId = id;
        gone = false;
        refresh();
    }
    function hide() { connId = ""; closed(); }
    function refresh() {
        if (!open) return;
        const next = backend.connectionModel.get(connId);
        nowMs = Date.now();
        if (next && next.connId) d = next; else gone = true;
    }
    function age(ms) {
        if (!ms) return "—";
        const s = Math.max(0, Math.floor((nowMs - ms) / 1000));
        if (s < 60) return s + " 秒";
        if (s < 3600) return Math.floor(s / 60) + " 分 " + (s % 60) + " 秒";
        return Math.floor(s / 3600) + " 时 " + Math.floor(s % 3600 / 60) + " 分";
    }
    readonly property color clsTone: d.cls === "direct" ? Theme.success : d.cls === "reject" ? Theme.destructive : Theme.brand

    Connections {
        target: drawer.open ? backend.connectionModel : null
        function onApplied() { drawer.refresh(); }
    }

    width: 360
    x: open ? parent.width - width : parent.width + 12
    visible: x < parent.width
    Behavior on x { NumberAnimation { duration: Theme.durBase; easing.type: Easing.BezierSpline; easing.bezierCurve: Theme.easeOut } }
    radius: Theme.radiusLg
    color: Theme.popover
    border.color: Theme.border
    // a soft edge where it overlaps the table
    Rectangle {
        anchors.right: parent.left
        width: 10
        height: parent.height
        gradient: Gradient {
            orientation: Gradient.Horizontal
            GradientStop { position: 0; color: "transparent" }
            GradientStop { position: 1; color: Theme.shadow }
        }
        opacity: 0.5
    }
    // swallow clicks so the table under it does not react
    MouseArea { anchors.fill: parent; acceptedButtons: Qt.AllButtons; onWheel: w => w.accepted = true }

    ColumnLayout {
        anchors.fill: parent
        anchors.margins: Theme.space4
        spacing: Theme.space3

        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space3
            Rectangle {
                Layout.preferredWidth: 40
                Layout.preferredHeight: 40
                radius: Theme.radiusMd
                color: Theme.muted
                BrandIcon { anchors.centerIn: parent; visible: (drawer.d.brand || "") !== ""; brand: drawer.d.brand || ""; colored: true; size: 24 }
                Icon { anchors.centerIn: parent; visible: (drawer.d.brand || "") === ""; name: "globe"; size: 20; color: Theme.mutedForeground }
            }
            ColumnLayout {
                Layout.fillWidth: true
                spacing: 2
                Text {
                    Layout.fillWidth: true
                    text: drawer.d.host || ""
                    color: Theme.foreground
                    font.pixelSize: Theme.fontLarge
                    font.weight: Font.DemiBold
                    elide: Text.ElideMiddle
                }
                RowLayout {
                    spacing: Theme.space2
                    Badge {
                        text: drawer.gone ? "已结束" : drawer.d.cls === "direct" ? "直连" : drawer.d.cls === "reject" ? "拒绝" : "代理"
                        tone: drawer.gone ? "neutral" : drawer.d.cls === "direct" ? "success" : drawer.d.cls === "reject" ? "danger" : "brand"
                    }
                    Text {
                        text: (drawer.d.network || "").toUpperCase()
                        color: Theme.textFaint
                        font.pixelSize: Theme.fontCaption
                        font.family: Theme.fontMono
                    }
                }
            }
            IconButton { iconName: "x"; size: 28; iconSize: 15; tip: "关闭面板 (Esc)"; onClicked: drawer.hide() }
        }

        // chain: rule → group → … → node
        Text { text: "链路"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        Flow {
            Layout.fillWidth: true
            spacing: 6
            Repeater {
                model: ["rule:" + (drawer.d.rule || "")].concat(drawer.d.hops || [])
                delegate: Row {
                    id: hop
                    required property string modelData
                    required property int index
                    readonly property bool isRule: index === 0
                    spacing: 6
                    Icon {
                        visible: hop.index > 0
                        anchors.verticalCenter: parent.verticalCenter
                        name: "chevron-right"
                        size: 12
                        color: Theme.textFaint
                    }
                    Rectangle {
                        visible: hop.isRule
                        height: 22
                        width: ruleText.implicitWidth + 14
                        radius: height / 2
                        color: Theme.muted
                        border.color: Theme.border
                        Text {
                            id: ruleText
                            anchors.centerIn: parent
                            text: hop.modelData.slice(5) || "—"
                            color: Theme.mutedForeground
                            font.pixelSize: Theme.fontCaption
                            font.family: Theme.fontMono
                        }
                    }
                    PolicyChip {
                        visible: !hop.isRule
                        small: false
                        text: hop.isRule ? "" : hop.modelData
                        maxWidth: 220
                    }
                }
            }
        }

        Rectangle { Layout.fillWidth: true; height: 1; color: Theme.border }

        KeyValueRow { Layout.fillWidth: true; key: "规则"; value: (drawer.d.rule || "—") + (drawer.d.rulePayload ? "  " + drawer.d.rulePayload : ""); mono: true }
        KeyValueRow { Layout.fillWidth: true; key: "进程"; value: drawer.d.process || "—" }
        KeyValueRow { Layout.fillWidth: true; key: "来源"; value: drawer.d.source || "—"; mono: true; copyable: true }
        KeyValueRow { Layout.fillWidth: true; key: "目标"; value: drawer.d.destination || "—"; mono: true; copyable: true }
        KeyValueRow { Layout.fillWidth: true; key: "开始"; value: (drawer.d.startText || "—") + " · " + drawer.age(drawer.d.start) + "前"; mono: true }

        Rectangle { Layout.fillWidth: true; height: 1; color: Theme.border }

        GridLayout {
            Layout.fillWidth: true
            columns: 2
            columnSpacing: Theme.space3
            rowSpacing: Theme.space3
            Repeater {
                model: [
                    { k: "↓ 下载", v: backend.formatBytes(drawer.d.download || 0), s: drawer.d.downSpeed || 0, c: Theme.chart2 },
                    { k: "↑ 上传", v: backend.formatBytes(drawer.d.upload || 0), s: drawer.d.upSpeed || 0, c: Theme.chart1 }
                ]
                delegate: Rectangle {
                    required property var modelData
                    Layout.fillWidth: true
                    implicitHeight: 64
                    radius: Theme.radiusMd
                    color: Theme.muted
                    ColumnLayout {
                        anchors.fill: parent
                        anchors.margins: Theme.space3
                        spacing: 2
                        Text { text: modelData.k; color: Theme.mutedForeground; font.pixelSize: Theme.fontCaption }
                        Text {
                            text: modelData.v
                            color: Theme.foreground
                            font.pixelSize: Theme.fontLarge
                            font.weight: Font.DemiBold
                            font.features: { "tnum": 1 }
                        }
                        Text {
                            text: modelData.s > 0 ? backend.formatBytes(modelData.s) + "/s" : "空闲"
                            color: modelData.s > 0 ? modelData.c : Theme.textFaint
                            font.pixelSize: Theme.fontCaption
                            font.features: { "tnum": 1 }
                        }
                    }
                }
            }
        }

        Item { Layout.fillHeight: true }

        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space2
            Button {
                Layout.fillWidth: true
                kind: "secondary"
                iconName: "copy"
                text: "复制主机"
                onClicked: backend.copyText(drawer.d.host || "", "主机")
            }
            Button {
                Layout.fillWidth: true
                kind: "danger"
                iconName: "x"
                text: drawer.gone ? "已结束" : "关闭连接"
                enabled: !drawer.gone && backend.connected
                onClicked: backend.closeConnection(drawer.connId)
            }
        }
    }
}

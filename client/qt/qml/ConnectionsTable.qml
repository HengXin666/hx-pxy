// The 连接 table: a header that sorts (in C++, ConnectionFilter) over a ListView of the live connection rows.
// Client-local instead of HX-UI DataTable because the host cell carries a product mark (DataTable cells are
// text or badges only). Rows read plain roles; the brand role is matched once per host in C++ (brand::forHost),
// so a 1 Hz tick over 2000 rows only rebinds the cells whose values changed; only visible rows exist.
// Click a row: rowClicked(id); right click: rowMenu(data); the × cell: closeRequested(id).
import QtQuick
import QtQuick.Controls.Basic as B
import QtQuick.Layouts
import HxUi

Rectangle {
    id: tbl
    property var model: null
    property string selectedId: ""
    property string sortKey: ""
    property bool descending: true
    readonly property int count: list.count
    signal sortRequested(string key)
    signal rowClicked(string id)
    signal rowMenu(var data)
    signal closeRequested(string id)

    // below ~860 px the ↑ rate and ↓ total columns step aside
    readonly property bool narrow: width < 860
    readonly property var cols: [
        { key: "host", title: "主机", flex: 2 },
        { key: "cls", title: "出口", width: 60, nosort: true },
        { key: "process", title: "进程", width: 104 },
        { key: "rule", title: "规则", flex: 1.1 },
        { key: "chain", title: "链路", flex: 1.5 },
        { key: "downSpeed", title: "↓ 速率", width: 88, right: true },
        { key: "upSpeed", title: "↑ 速率", width: 84, right: true, wide: true },
        { key: "download", title: "↓ 总量", width: 80, right: true, wide: true },
        { key: "start", title: "开始", width: 76, right: true },
        { key: "close", title: "", width: 40, nosort: true }
    ].filter(c => !narrow || !c.wide)
    readonly property var w: {
        let fixed = 0, flex = 0;
        for (const c of cols) { if (c.width) fixed += c.width; else flex += c.flex; }
        const rest = Math.max(0, list.width - fixed);
        const out = {};
        for (const c of cols) out[c.key] = c.width ? c.width : Math.max(70, rest * c.flex / flex);
        return out;
    }

    radius: Theme.radiusLg
    color: Theme.card
    border.color: Theme.border
    clip: true

    Rectangle {
        id: header
        x: 1; y: 1
        width: parent.width - 2
        height: 34
        color: Theme.muted
        radius: tbl.radius - 1
        Rectangle { anchors.bottom: parent.bottom; width: parent.width; height: parent.radius; color: parent.color }
        Rectangle { anchors.bottom: parent.bottom; width: parent.width; height: 1; color: Theme.border }
        Row {
            height: parent.height
            Repeater {
                model: tbl.cols
                delegate: Item {
                    id: head
                    required property var modelData
                    readonly property bool sorted: tbl.sortKey === modelData.key
                    width: tbl.w[modelData.key] || 0
                    height: header.height
                    RowLayout {
                        anchors.fill: parent
                        anchors.leftMargin: 12
                        anchors.rightMargin: 12
                        spacing: 4
                        layoutDirection: head.modelData.right ? Qt.RightToLeft : Qt.LeftToRight
                        Text {
                            text: head.modelData.title
                            color: head.sorted || headArea.containsMouse ? Theme.foreground : Theme.mutedForeground
                            font.pixelSize: Theme.fontSmall
                            font.weight: Font.Medium
                        }
                        Icon {
                            visible: !head.modelData.nosort && (head.sorted || headArea.containsMouse)
                            name: head.sorted ? (tbl.descending ? "arrow-down" : "arrow-up") : "arrow-up-down"
                            size: 12
                            color: head.sorted ? Theme.brand : Theme.textFaint
                        }
                        Item { Layout.fillWidth: true }
                    }
                    MouseArea {
                        id: headArea
                        anchors.fill: parent
                        enabled: !head.modelData.nosort
                        hoverEnabled: true
                        cursorShape: Qt.PointingHandCursor
                        onClicked: tbl.sortRequested(head.modelData.key)
                    }
                }
            }
        }
    }

    ListView {
        id: list
        anchors.fill: parent
        anchors.topMargin: header.height + 1
        anchors.margins: 1
        clip: true
        model: tbl.model
        reuseItems: true
        boundsBehavior: Flickable.StopAtBounds
        B.ScrollBar.vertical: ScrollBar {}
        delegate: Rectangle {
            id: row
            required property var model
            required property string connId
            required property string host
            required property string brand
            required property string cls
            required property string process
            required property string rulePayload
            required property string ruleType
            required property string chain
            required property var downSpeed
            required property var upSpeed
            required property var download
            required property string startText
            readonly property bool selected: row.connId === tbl.selectedId
            readonly property color clsTone: cls === "direct" ? Theme.success : cls === "reject" ? Theme.destructive : Theme.brand
            width: ListView.view.width
            height: 36
            color: selected ? Theme.brandSoft : rowHover.hovered ? Theme.hover : "transparent"
            Rectangle { anchors.bottom: parent.bottom; width: parent.width; height: 1; color: Theme.border; opacity: 0.7 }
            Rectangle { visible: row.selected; width: 3; height: parent.height; color: Theme.brand }
            HoverHandler { id: rowHover; cursorShape: Qt.PointingHandCursor }
            TapHandler { onTapped: tbl.rowClicked(row.connId) }
            TapHandler {
                acceptedButtons: Qt.RightButton
                onTapped: tbl.rowMenu({ connId: row.connId, host: row.host, process: row.process })
            }
            Row {
                height: parent.height
                // host with its product mark (or a neutral globe)
                Item {
                    width: tbl.w.host; height: parent.height
                    BrandIcon {
                        x: 12; anchors.verticalCenter: parent.verticalCenter
                        visible: row.brand !== ""; brand: row.brand; colored: true; size: 16
                    }
                    Icon {
                        x: 12; anchors.verticalCenter: parent.verticalCenter
                        visible: row.brand === ""; name: "globe"; size: 15; color: Theme.textFaint
                    }
                    Text {
                        x: 36; width: parent.width - 44; anchors.verticalCenter: parent.verticalCenter
                        text: row.host; color: Theme.foreground; font.pixelSize: Theme.fontBody; elide: Text.ElideRight
                    }
                }
                Item {
                    width: tbl.w.cls; height: parent.height
                    Rectangle {
                        anchors.centerIn: parent
                        width: clsText.implicitWidth + 12; height: 18; radius: height / 2
                        color: Qt.rgba(row.clsTone.r, row.clsTone.g, row.clsTone.b, 0.14)
                        Text {
                            id: clsText
                            anchors.centerIn: parent
                            text: row.cls === "direct" ? "直连" : row.cls === "reject" ? "拒绝" : "代理"
                            color: row.clsTone; font.pixelSize: Theme.fontCaption; font.weight: Font.Medium
                        }
                    }
                }
                Text {
                    width: tbl.w.process; height: parent.height; leftPadding: 12; rightPadding: 8
                    verticalAlignment: Text.AlignVCenter; elide: Text.ElideRight
                    text: row.process || "—"; color: Theme.mutedForeground; font.pixelSize: Theme.fontBody
                }
                Text {
                    width: tbl.w.rule; height: parent.height; leftPadding: 12; rightPadding: 8
                    verticalAlignment: Text.AlignVCenter; elide: Text.ElideRight
                    text: row.rulePayload || row.ruleType; color: Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall; font.family: Theme.fontMono
                }
                // the node first (cells elide at the end), then the group it was picked in
                Text {
                    width: tbl.w.chain; height: parent.height; leftPadding: 12; rightPadding: 8
                    verticalAlignment: Text.AlignVCenter; elide: Text.ElideRight
                    text: { const p = row.chain.split(" › "); return p.length > 1 ? p[p.length - 1] + "  ·  " + p[0] : row.chain; }
                    color: row.clsTone; font.pixelSize: Theme.fontBody
                }
                Text {
                    width: tbl.w.downSpeed; height: parent.height; rightPadding: 12
                    horizontalAlignment: Text.AlignRight; verticalAlignment: Text.AlignVCenter
                    text: row.downSpeed > 0 ? backend.formatBytes(row.downSpeed) + "/s" : "—"
                    color: row.downSpeed > 0 ? Theme.chart2 : Theme.textFaint
                    font.pixelSize: Theme.fontBody; font.features: { "tnum": 1 }
                }
                Text {
                    visible: !tbl.narrow
                    width: visible ? tbl.w.upSpeed : 0; height: parent.height; rightPadding: 12
                    horizontalAlignment: Text.AlignRight; verticalAlignment: Text.AlignVCenter
                    text: row.upSpeed > 0 ? backend.formatBytes(row.upSpeed) + "/s" : "—"
                    color: row.upSpeed > 0 ? Theme.mutedForeground : Theme.textFaint
                    font.pixelSize: Theme.fontBody; font.features: { "tnum": 1 }
                }
                Text {
                    visible: !tbl.narrow
                    width: visible ? tbl.w.download : 0; height: parent.height; rightPadding: 12
                    horizontalAlignment: Text.AlignRight; verticalAlignment: Text.AlignVCenter
                    text: backend.formatBytes(row.download); color: Theme.mutedForeground
                    font.pixelSize: Theme.fontBody; font.features: { "tnum": 1 }
                }
                Text {
                    width: tbl.w.start; height: parent.height; rightPadding: 12
                    horizontalAlignment: Text.AlignRight; verticalAlignment: Text.AlignVCenter
                    text: row.startText; color: Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall; font.family: Theme.fontMono
                }
                Item {
                    width: tbl.w.close; height: parent.height
                    IconButton {
                        anchors.centerIn: parent
                        size: 26; iconSize: 14; iconName: "x"; kind: "danger"; tip: "关闭连接"
                        opacity: rowHover.hovered || hovered ? 1 : 0.4
                        onClicked: tbl.closeRequested(row.connId)
                    }
                }
            }
        }
    }
}

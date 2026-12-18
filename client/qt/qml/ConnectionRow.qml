// One live connection; column widths come from the page so header and rows line up
import QtQuick
import QtQuick.Layouts

Rectangle {
    id: row
    required property int index
    required property string connId
    required property string host
    required property string destination
    required property string network
    required property string process
    required property string ruleType
    required property string rulePayload
    required property string chain
    required property string upSpeedText
    required property string downSpeedText
    required property string uploadText
    required property string downloadText
    required property string startText
    required property var cols
    signal closeRequested(string id)

    height: 34
    color: area.containsMouse ? Theme.surface2 : index % 2 ? Theme.surface1 : "transparent"

    MouseArea { id: area; anchors.fill: parent; hoverEnabled: true; acceptedButtons: Qt.NoButton }
    Row {
        anchors.fill: parent
        Cell { width: row.cols.host; text: row.host; strong: true; sub: row.network.toUpperCase() }
        Cell { width: row.cols.process; text: row.process || "-" }
        Cell { width: row.cols.rule; text: row.rulePayload || row.ruleType; sub: row.rulePayload ? row.ruleType : "" }
        Cell { width: row.cols.chain; text: row.chain }
        Cell { width: row.cols.num; text: row.upSpeedText; mono: true; alignEnd: true; tint: Theme.chartUp }
        Cell { width: row.cols.num; text: row.downSpeedText; mono: true; alignEnd: true; tint: Theme.chartDown }
        Cell { width: row.cols.num; text: row.uploadText; mono: true; alignEnd: true }
        Cell { width: row.cols.num; text: row.downloadText; mono: true; alignEnd: true }
        Cell { width: row.cols.start; text: row.startText; mono: true; alignEnd: true; dim: true }
        Item {
            width: row.cols.action
            height: row.height
            IconButton {
                anchors.centerIn: parent
                opacity: area.containsMouse ? 1 : 0.4
                size: 24
                iconSize: 14
                path: Icons.close
                tint: Theme.destructive
                tip: "关闭连接"
                onClicked: row.closeRequested(row.connId)
            }
        }
    }

    component Cell: Item {
        id: cell
        property string text
        property string sub: ""
        property bool mono: false
        property bool alignEnd: false
        property bool strong: false
        property bool dim: false
        property color tint: Theme.foreground
        height: row.height
        RowLayout {
            anchors.fill: parent
            anchors.leftMargin: 8
            anchors.rightMargin: 8
            spacing: 6
            Text {
                Layout.fillWidth: true
                text: cell.text
                color: cell.dim ? Theme.textFaint : (cell.text === "-" ? Theme.textFaint : cell.tint)
                font.pixelSize: 12
                font.family: cell.mono ? Theme.fontMono : Qt.application.font.family
                font.weight: cell.strong ? Font.Medium : Font.Normal
                horizontalAlignment: cell.alignEnd ? Text.AlignRight : Text.AlignLeft
                elide: Text.ElideRight
            }
            Text {
                visible: cell.sub.length > 0
                text: cell.sub
                color: Theme.textFaint
                font.pixelSize: 10
            }
        }
    }
}

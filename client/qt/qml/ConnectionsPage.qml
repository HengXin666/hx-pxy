// 连接: live table fed by the connections topic (diffed in C++, sorted and filtered in C++)
import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Layouts

ColumnLayout {
    id: page
    spacing: 12
    // column widths: fixed numeric columns, the rest shared by host / rule / chain
    readonly property real tableWidth: Math.max(860, width - 48)
    readonly property var cols: {
        const num = 84, process = 112, start = 72, action = 34;
        const flex = tableWidth - num * 4 - process - start - action;
        return { host: flex * 0.38, process: process, rule: flex * 0.30, chain: flex * 0.32,
                 num: num, start: start, action: action };
    }

    PageHeader {
        Layout.leftMargin: 24
        Layout.rightMargin: 24
        Layout.topMargin: 22
        title: "连接"
        subtitle: backend.connections.count + (backend.connections.filterText.length > 0 ? " / " + backend.connectionModel.count : "") + " 条 · 上传 "
                  + backend.formatBytes(backend.connectionModel.uploadTotal) + " · 下载 " + backend.formatBytes(backend.connectionModel.downloadTotal)
        FieldBox {
            icon: Icons.search
            placeholder: "筛选 主机 / 进程 / 规则 / 节点"
            implicitWidth: 260
            onTextChanged: backend.connections.filterText = text
        }
        PillButton {
            text: "关闭全部"
            icon: Icons.close
            kind: "dangerSoft"
            enabled: backend.connectionModel.count > 0
            onClicked: confirm.open()
        }
    }

    Rectangle {
        Layout.fillWidth: true
        Layout.fillHeight: true
        Layout.leftMargin: 24
        Layout.rightMargin: 24
        Layout.bottomMargin: 24
        radius: Theme.radiusXl
        color: Theme.card
        border.color: Theme.border
        clip: true

        Flickable {
            id: hscroll
            anchors.fill: parent
            anchors.margins: 1
            contentWidth: page.tableWidth - 2
            contentHeight: height
            flickableDirection: Flickable.HorizontalFlick
            boundsBehavior: Flickable.StopAtBounds
            interactive: contentWidth > width
            ScrollBar.horizontal: ScrollBar {}

            Column {
                width: hscroll.contentWidth
                height: hscroll.height
                Row {
                    id: header
                    height: 34
                    SortHeader { width: page.cols.host; height: 34; text: "主机"; key: "host" }
                    SortHeader { width: page.cols.process; height: 34; text: "进程"; key: "process" }
                    SortHeader { width: page.cols.rule; height: 34; text: "规则"; key: "rule" }
                    SortHeader { width: page.cols.chain; height: 34; text: "链路"; key: "chain" }
                    SortHeader { width: page.cols.num; height: 34; text: "↑ 速率"; key: "upSpeed"; alignRight: true }
                    SortHeader { width: page.cols.num; height: 34; text: "↓ 速率"; key: "downSpeed"; alignRight: true }
                    SortHeader { width: page.cols.num; height: 34; text: "↑ 总量"; key: "upload"; alignRight: true }
                    SortHeader { width: page.cols.num; height: 34; text: "↓ 总量"; key: "download"; alignRight: true }
                    SortHeader { width: page.cols.start; height: 34; text: "开始"; key: "start"; alignRight: true }
                }
                Rectangle { width: parent.width; height: 1; color: Theme.border }
                ListView {
                    id: list
                    width: parent.width
                    height: parent.height - header.height - 1
                    clip: true
                    reuseItems: true
                    cacheBuffer: 340
                    boundsBehavior: Flickable.StopAtBounds
                    model: backend.connections
                    ScrollBar.vertical: ScrollBar {}
                    delegate: ConnectionRow {
                        width: list.width
                        cols: page.cols
                        onCloseRequested: id => backend.closeConnection(id)
                    }
                }
            }
        }

        EmptyState {
            anchors.centerIn: parent
            visible: list.count === 0
            icon: Icons.swap
            title: !backend.connected ? "未连接" : backend.connections.filterText.length > 0 ? "没有匹配的连接" : "暂无连接"
            hint: backend.connected ? "" : "连上 hx-pxyd 后实时显示连接"
        }
    }

    ConfirmDialog {
        id: confirm
        title: "关闭全部连接"
        text: "立即断开当前 " + backend.connectionModel.count + " 条连接, 程序会自动重连。"
        confirmText: "全部关闭"
        danger: true
        onConfirmed: backend.closeAllConnections()
    }
}

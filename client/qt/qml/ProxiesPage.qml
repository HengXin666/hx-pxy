// 代理: proxy groups as cards with node grids, like Clash Verge; filter, test whole group, click to select
import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Layouts

ColumnLayout {
    id: page
    spacing: 14

    PageHeader {
        Layout.leftMargin: 24
        Layout.rightMargin: 24
        Layout.topMargin: 22
        title: "代理"
        subtitle: backend.groups.count + " 个代理组" + (backend.status.mode === "global" ? " · 全局模式使用 GLOBAL 组" : "")
                  + (backend.status.mode === "direct" ? " · 直连模式下选择不影响流量" : "")
        FieldBox {
            icon: Icons.search
            placeholder: "筛选节点"
            implicitWidth: 220
            onTextChanged: backend.groups.filter = text
        }
        PillButton { text: "全部展开"; size: 32; onClicked: backend.groups.expandAll(true) }
        PillButton { text: "全部收起"; size: 32; onClicked: backend.groups.expandAll(false) }
    }

    ListView {
        id: list
        Layout.fillWidth: true
        Layout.fillHeight: true
        leftMargin: 24
        rightMargin: 24
        bottomMargin: 24
        spacing: 12
        clip: true
        reuseItems: true
        boundsBehavior: Flickable.StopAtBounds
        model: backend.groups
        ScrollBar.vertical: ScrollBar {}
        delegate: GroupCard { width: list.width - 48 }

        EmptyState {
            anchors.centerIn: parent
            visible: list.count === 0
            icon: Icons.globe
            title: backend.connected ? "没有代理组" : "未连接"
            hint: backend.connected ? "当前配置里没有代理组, 去 配置 页添加订阅" : "连上 hx-pxyd 后显示代理组"
        }
    }
}

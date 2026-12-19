// 统一入口 on the 中转 page: one port speaking HTTP and SOCKS5 whose username picks the exit
// (租户-pool-sub-cc-us-session-任务-ttl-30). Tenants (pools, usage, on / off, Clash subscription, secret reset, create
// and edit through `createAsked` / `editAsked`) and
// the session slots, where 换出口 releases a slot's binding so the next connection dials a new exit.
import QtQuick
import QtQuick.Layouts
import HxUi

Card {
    id: card
    signal resetAsked(string id, string name)
    signal createAsked()
    signal editAsked(string id)

    component Cell: Text {
        color: Theme.mutedForeground
        font.pixelSize: Theme.fontSmall
        elide: Text.ElideRight
    }

    title: "统一入口"
    subtitle: serverEntry.statusText
    actions: [Button { visible: serverEntry.available; size: "sm"; kind: "secondary"; iconName: "plus"; text: "新建租户"; onClicked: card.createAsked() }]

    Banner { Layout.fillWidth: true; shown: serverEntry.problem.length > 0; tone: "error"; text: serverEntry.problem }
    Banner { Layout.fillWidth: true; shown: serverEntry.error.length > 0; tone: "error"; text: serverEntry.error }

    Text {
        visible: serverEntry.available
        Layout.fillWidth: true
        text: "用户名选出口: 租户-pool-sub-cc-us-session-任务名-ttl-30; 去掉 session 每个连接换一次出口。"
        wrapMode: Text.Wrap
        color: Theme.textFaint
        font.pixelSize: Theme.fontCaption
    }

    Text { visible: serverEntry.available; text: "租户"; color: Theme.foreground; font.pixelSize: Theme.fontSmall; font.weight: Font.Medium }
    Repeater {
        model: serverEntry.tenants
        delegate: RowLayout {
            id: tenant
            required property string rowId
            required property string name
            required property string note
            required property string poolsText
            required property string usageText
            required property string totalText
            required property bool enabled
            Layout.fillWidth: true
            spacing: Theme.space3
            opacity: enabled ? 1 : 0.6
            Icon { name: "user"; size: 15; color: Theme.mutedForeground }
            ColumnLayout {
                Layout.fillWidth: true
                spacing: 2
                RowLayout {
                    spacing: Theme.space2
                    Text { text: tenant.name; color: Theme.foreground; font.pixelSize: Theme.fontBody; font.weight: Font.Medium; font.family: Theme.fontMono }
                    Cell { visible: tenant.note.length > 0; text: tenant.note; Layout.maximumWidth: 200 }
                }
                Cell { Layout.fillWidth: true; text: tenant.poolsText }
            }
            Cell { Layout.preferredWidth: 240; text: tenant.usageText + " · " + tenant.totalText }
            ToggleSwitch {
                checked: tenant.enabled
                onToggled: serverEntry.setEnabled(tenant.rowId, checked)
                Tooltip { shown: parent.hovered; text: tenant.enabled ? "停用: 用它的连接立刻失败" : "启用" }
            }
            IconButton { iconName: "pencil"; size: 28; iconSize: 14; tip: "编辑池, 代理组, 流量上限与备注"; onClicked: card.editAsked(tenant.rowId) }
            IconButton { iconName: "cloud"; size: 28; iconSize: 14; tip: "复制 Clash 订阅链接"; onClicked: serverEntry.copyClash(tenant.rowId) }
            IconButton { iconName: "key"; size: 28; iconSize: 14; tip: "重置密码与订阅令牌"; onClicked: card.resetAsked(tenant.rowId, tenant.name) }
        }
    }
    Cell {
        visible: serverEntry.available && serverEntry.tenants.count === 0 && !serverEntry.loading
        text: "还没有租户; 点「新建租户」, 拿到密码就能接入"
    }

    Text {
        visible: serverEntry.available
        Layout.topMargin: Theme.space2
        text: "槽位 (session 绑定)"
        color: Theme.foreground
        font.pixelSize: Theme.fontSmall
        font.weight: Font.Medium
    }
    Repeater {
        model: serverEntry.slotRows
        delegate: RowLayout {
            id: sl
            required property string rowId
            required property string tenantName
            required property string slot
            required property string node
            required property int rebinds
            required property string expires
            Layout.fillWidth: true
            spacing: Theme.space3
            Icon { name: "pin"; size: 14; color: Theme.mutedForeground }
            Cell { Layout.preferredWidth: 110; text: sl.tenantName; color: Theme.foreground }
            Cell { Layout.preferredWidth: 120; text: sl.slot; font.family: Theme.fontMono }
            Cell { Layout.fillWidth: true; text: sl.node; font.family: Theme.fontMono }
            Cell { Layout.preferredWidth: 80; text: "换绑 " + sl.rebinds }
            Cell { Layout.preferredWidth: 110; text: sl.expires.length > 0 ? "到期 " + sl.expires : "" }
            Button {
                size: "sm"; kind: "secondary"; iconName: "refresh-cw"; text: "换出口"
                tip: "释放这个槽位, 下一次连接绑定新的出口"
                onClicked: serverEntry.switchSlot(sl.rowId)
            }
        }
    }
    Cell {
        visible: serverEntry.available && serverEntry.slotRows.count === 0 && !serverEntry.loading
        text: "没有活跃槽位; 用户名带 session 的连接会出现在这里"
    }
}

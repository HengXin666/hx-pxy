// 规则: the compiled rule table with search; each row shows where the rule came from
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page
    function sourceTint(s) {
        if (s === "client") return Theme.warning;
        if (s.indexOf("enhancement:") === 0) return Theme.brand;
        if (s.indexOf("global:") === 0) return Theme.info;
        return Theme.mutedForeground;
    }

    scrollable: false
    title: "规则"
    subtitle: backend.rules.count + " 条" + (backend.rules.text.length > 0 ? "匹配" : "") + " · 从上到下匹配, 第一条命中即生效 · 来源: 订阅 / 增强层 / 客户端"
    actions: [
        SearchField {
            width: 280
            size: "sm"
            placeholderText: "搜索 类型 / 内容 / 策略 / 来源"
            onTextChanged: backend.rules.text = text
        }
    ]

    DataTable {
        id: table
        Layout.fillWidth: true
        Layout.fillHeight: true
        sourceModel: backend.rules
        sortLocally: false
        rowHeight: 34
        columns: [
            { key: "ruleIndex", title: "#", width: 64, align: "right", mono: true, sortable: false, color: () => Theme.textFaint },
            { key: "type", title: "类型", width: 150, mono: true, sortable: false },
            { key: "payload", title: "内容", flex: 2, mono: true, sortable: false, format: v => v || "—", color: () => Theme.foreground },
            { key: "proxy", title: "策略", flex: 1, sortable: false,
              color: v => v === "DIRECT" ? Theme.success : v === "REJECT" ? Theme.destructive : Theme.brand },
            { key: "sourceLabel", title: "来源", width: 150, sortable: false, color: (v, r) => page.sourceTint(r.source) }
        ]
        EmptyState {
            anchors.centerIn: parent
            visible: table.count === 0
            iconName: backend.connected ? "list" : "unplug"
            title: !backend.connected ? "未连接" : backend.rules.text.length > 0 ? "没有匹配的规则" : "规则表为空"
        }
    }
}

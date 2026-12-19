// 概览 · 实时速率: the rates (tweened), totals and connection count, then one AreaChart with axes, hover values
// and legend values: 上下行 (up / down), or 分流 (直连 / 代理 / 拒绝 stacked, the top edge is the total;
// CLIENT_API §3.4.1) when the daemon reports the split.
import QtQuick
import QtQuick.Layouts
import HxUi

Card {
    id: card
    signal openConnections()
    // 0 上下行, 1 分流
    property int view: backend.traffic.hasSplit ? 1 : 0
    readonly property bool split: backend.traffic.hasSplit && view === 1
    // pin the chart's hover (screenshots)
    property alias hoverIndex: chart.hoverIndex

    // rates glide to each new sample instead of jumping; nothing runs while the page is hidden
    property real upShown: backend.traffic.up
    property real downShown: backend.traffic.down
    Behavior on upShown { enabled: card.visible; NumberAnimation { duration: Theme.durSlow; easing.type: Easing.OutCubic } }
    Behavior on downShown { enabled: card.visible; NumberAnimation { duration: Theme.durSlow; easing.type: Easing.OutCubic } }

    function rate(v) { return backend.formatBytes(Math.round(v)); }

    title: "实时速率"
    actions: [
        SegmentedControl {
            visible: backend.traffic.hasSplit
            size: "sm"
            model: ["上下行", "分流"]
            currentIndex: card.view
            onActivated: i => card.view = i
        },
        IconButton { iconName: "arrow-up-right"; tip: "查看连接"; onClicked: card.openConnections() }
    ]

    RowLayout {
        Layout.fillWidth: true
        spacing: card.width < 640 ? Theme.space4 : Theme.space8
        StatTile { value: card.rate(card.upShown); unit: "/s"; caption: "上传"; tint: Theme.chart1; Layout.preferredWidth: 124 }
        StatTile { value: card.rate(card.downShown); unit: "/s"; caption: "下载"; tint: Theme.chart2; Layout.preferredWidth: 124 }
        StatTile { value: backend.formatBytes(backend.connectionModel.uploadTotal); caption: "上传总量" }
        StatTile { value: backend.formatBytes(backend.connectionModel.downloadTotal); caption: "下载总量" }
        StatTile { value: String(backend.connectionModel.count); caption: "连接" }
        Item { Layout.fillWidth: true }
    }

    AreaChart {
        id: chart
        Layout.fillWidth: true
        chartHeight: 120
        capacity: 60
        yTickBase: 1024
        stacked: card.split
        series: card.split ? [
            { name: "直连", values: backend.traffic.directSeries, color: Theme.success },
            { name: "代理", values: backend.traffic.proxySeries, color: Theme.brand },
            { name: "拒绝", values: backend.traffic.rejectSeries, color: Theme.destructive }
        ] : [
            { name: "下载", values: backend.traffic.downSeries, color: Theme.chart2 },
            { name: "上传", values: backend.traffic.upSeries, color: Theme.chart1 }
        ]
        label: v => backend.formatBytes(v) + "/s"
    }

    // the split's running totals and the busiest outbound, one quiet line
    Text {
        visible: card.split
        Layout.fillWidth: true
        text: {
            const t = backend.traffic.top[0];
            const busy = t ? "  ·  最忙 " + (t.cls === "direct" ? "直连" : t.node) + " " + backend.formatBytes(t.up + t.down) + "/s" : "";
            return "本次  直连 " + backend.formatBytes(backend.traffic.directTotal) + "  代理 " + backend.formatBytes(backend.traffic.proxyTotal)
                 + "  拒绝 " + backend.formatBytes(backend.traffic.rejectTotal) + busy;
        }
        color: Theme.textFaint
        font.pixelSize: Theme.fontCaption
        font.features: { "tnum": 1 }
        elide: Text.ElideRight
    }
}

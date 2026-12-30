// 拓扑: where traffic goes right now, 入口 → 规则 → 代理组 → 出口 (TopologyModel aggregates the live connections in
// C++, at most once a second and only while this page is shown; HX-UI-Qt TopologyGraph draws it). Ribbons are
// the current rate, the connection count or the bytes so far. Clicking a node opens 连接 filtered to it.
// Needs the connections topic: Main.qml's wantConnections binding must include this page.
import QtQuick
import QtQuick.Layouts
import HxUi
import HxPxy.Backend

Page {
    id: page
    signal navigate(int page)
    readonly property var metrics: ["rate", "count", "total"]
    // the 连接 page's index in Main.qml (where a node click goes)
    property int connectionsPage: 3

    function valueText(v) {
        return topo.metric === "count" ? Math.round(v) + " 条" : topo.metric === "total" ? backend.formatBytes(v) : backend.formatBytes(v) + "/s";
    }
    function open(id) {
        const f = topo.filterFor(id);
        backend.connections.classFilter = "";
        backend.connections.filterText = f;
        page.navigate(page.connectionsPage);
    }

    TopologyModel {
        id: topo
        source: backend.connectionModel
        groups: backend.groups
        status: backend.status
        active: page.visible && !pause.checked
    }

    scrollable: false
    title: "流量拓扑"
    subtitle: "把当前连接画成 入口 → 规则 → 代理组 → 出口 的流向图, 一眼看出流量都去了哪\n"
              + (!backend.connected ? "未连接" : topo.connections + " 条连接 · " + page.valueText(topo.total))
    actions: [
        SegmentedControl {
            size: "sm"
            model: ["速率", "连接数", "总量"]
            currentIndex: Math.max(0, page.metrics.indexOf(topo.metric))
            onActivated: i => topo.metric = page.metrics[i]
        },
        IconButton {
            id: pause
            checkable: true
            iconName: checked ? "play" : "pause"
            active: checked
            tip: checked ? "继续" : "暂停"
        }
    ]

    Card {
        Layout.fillWidth: true
        Layout.fillHeight: true
        fillContent: true
        padding: Theme.space4
        TopologyGraph {
            id: graph
            Layout.fillWidth: true
            Layout.fillHeight: true
            columns: ["入口", "规则", "代理组", "出口"]
            nodes: topo.nodes  // a rule named after a product (openai, youtube.com) gets its brand mark from the label
            links: topo.links
            label: v => page.valueText(v)
            maxPerColumn: 10
            nodeWidth: Math.max(168, Math.min(200, width / 4.8))
            // flow dots only at the rate metric, where motion means traffic
            animated: topo.metric === "rate" && !pause.checked
            onNodeClicked: id => page.open(id)
            emptyState: Component {
                EmptyState {
                    iconName: backend.connected ? "network" : "unplug"
                    title: !backend.connected ? "未连接" : topo.metric === "rate" ? "暂无流量" : "暂无连接"
                    text: backend.connected ? "有连接经过时这里显示路径" : ""
                }
            }
        }
    }
}

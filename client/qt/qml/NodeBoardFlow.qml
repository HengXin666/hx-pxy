// NodeBoardFlow: the 关系 tab of the 节点看板 (GET /usage, live): who goes through which group to which node, as a
// Sankey (HX-UI-Qt TopologyGraph, 使用者 → 代理组 → 节点), ribbons the live rate. A user opens the 节点 tab filtered to
// the nodes it used, a group the 节点 tab filtered to that group, a node the 节点 tab searched for it. board: the
// page's NodeBoard (flow: NodeBoard::flowGraph).
import QtQuick
import QtQuick.Layouts
import HxUi

ColumnLayout {
    id: root
    property var board
    readonly property var flow: board ? board.flow : ({})
    readonly property var nodes: flow.nodes || []
    readonly property var live: board ? board.consumers.filter(c => c.live) : []
    function count(column) { return root.nodes.filter(n => n.column === column).length; }
    function rate() {
        let sum = 0;
        for (const l of (root.flow.links || [])) if (l.source.startsWith("c:")) sum += l.value;
        return sum;
    }
    function open(id) {
        if (id.startsWith("c:")) return root.board.showConsumer(id.slice(2));
        root.board.tab = "nodes";
        if (id.startsWith("g:")) root.board.setFilter("group", id.slice(2));
        else if (id.startsWith("n:")) root.board.setFilter("q", id.slice(2));
    }
    spacing: Theme.space3

    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.space6
        StatTile { value: String(root.live.length); unit: " 个"; caption: "此刻在用的使用者"; tint: Theme.brand }
        StatTile { value: String(root.count(1)); unit: " 个"; caption: "经过的代理组" }
        StatTile { value: String(root.count(2)); unit: " 个"; caption: "用到的节点"; tint: Theme.success }
        StatTile { value: backend.formatBytes(root.rate()); unit: "/s"; caption: "合计速率" }
        Item { Layout.fillWidth: true }
        Text {
            Layout.alignment: Qt.AlignBottom
            text: "点使用者看它用的节点, 点组或节点筛选"
            color: Theme.textFaint
            font.pixelSize: Theme.fontSmall
        }
    }
    Card {
        Layout.fillWidth: true
        Layout.fillHeight: true
        fillContent: true
        padding: Theme.space4
        TopologyGraph {
            Layout.fillWidth: true
            Layout.fillHeight: true
            columns: ["使用者", "代理组", "节点"]
            nodes: root.nodes
            links: root.flow.links || []
            label: v => backend.formatBytes(v) + "/s"
            maxPerColumn: 10
            nodeWidth: Math.max(176, Math.min(232, width / 3.6))
            animated: root.visible
            onNodeClicked: id => root.open(id)
            emptyState: Component {
                EmptyState {
                    iconName: "network"
                    title: "此刻没有经过代理的流量"
                    text: "有程序经 hx-pxy 走代理时, 这里画出它 → 哪个组 → 哪个节点"
                }
            }
        }
    }
}

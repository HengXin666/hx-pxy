// NodeBoardFilters: search, sort (网速: median of the newest speed result, 视频: its video band) and the facet chips of the 节点看板 (counts are over every node, so they do not
// jump while filtering); 地区 reads node names, 出口, 纯净 and 等级 read the IP audit. A chip toggles its filter;
// one value per dimension. board: the page's NodeBoard.
import QtQuick
import QtQuick.Layouts
import HxUi

ColumnLayout {
    id: root
    property var board
    readonly property var f: board ? board.filter : ({})
    readonly property var facets: board ? board.facets : ({})
    readonly property var sorts: ["", "delay", "speed", "video", "traffic", "tested", "name"]
    spacing: Theme.space2

    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.space2
        SearchField {
            id: search
            Layout.preferredWidth: 280
            size: "sm"
            placeholderText: "搜索 名字 / 协议 / 标签"
            onTextChanged: debounce.restart()
            Timer { id: debounce; interval: 300; onTriggered: root.board.setFilter("q", search.text.trim()) }
        }
        Tag {
            iconName: "activity"
            text: "在用 " + (root.facets.inUse || 0)
            selected: !!root.f.inUse
            onClicked: root.board.setFilter("inUse", !root.f.inUse)
        }
        Tag {
            iconName: "users"
            visible: !!root.f.consumer
            text: "使用者: " + (root.f.consumer || "").replace(/^[a-z]+:/, "").split("|")[0]
            selected: true
            removable: true
            onRemoved: root.board.setFilter("consumer", "")
            onClicked: root.board.setFilter("consumer", "")
        }
        Tag {
            iconName: "layers"
            visible: !!root.f.group
            text: "组: " + (root.f.group || "")
            selected: true
            removable: true
            onRemoved: root.board.setFilter("group", "")
            onClicked: root.board.setFilter("group", "")
        }
        Item { Layout.fillWidth: true }
        SegmentedControl {
            size: "sm"
            model: [{ text: "在用优先" }, { text: "延迟" }, { text: "网速" }, { text: "视频" }, { text: "流量" }, { text: "最近测速" }, { text: "名字" }]
            currentIndex: Math.max(0, root.sorts.indexOf(root.f.sort || ""))
            onActivated: i => root.board.setFilter("sort", root.sorts[i])
        }
    }

    // one row per dimension; the first chips by count, the rest reachable through search
    Repeater {
        model: [{ key: "state", label: "状态", items: root.facets.states || [], max: 4 },
                { key: "region", label: "地区", items: root.facets.regions || [], max: 12 },
                { key: "exitCountry", label: "出口", items: root.facets.exitCountries || [], max: 12 },
                { key: "band", label: "纯净", items: root.facets.bands || [], max: 5 },
                { key: "grade", label: "等级", items: root.facets.grades || [], max: 6 },
                { key: "type", label: "协议", items: root.facets.types || [], max: 8 },
                { key: "tag", label: "标签", items: root.facets.tags || [], max: 10 }]
        delegate: RowLayout {
            id: dim
            required property var modelData
            Layout.fillWidth: true
            visible: modelData.items.length > 0
            spacing: Theme.space1
            Text {
                Layout.preferredWidth: 36
                text: dim.modelData.label
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
            }
            Flow {
                Layout.fillWidth: true
                spacing: Theme.space1
                Repeater {
                    model: dim.modelData.items.slice(0, dim.modelData.max)
                    delegate: Tag {
                        required property var modelData
                        readonly property string value: modelData.key
                        iconName: dim.modelData.key === "region" || dim.modelData.key === "exitCountry" ? "globe"
                                  : dim.modelData.key === "band" ? "shield" : dim.modelData.key === "tag" ? "tag" : ""
                        text: modelData.label + " " + modelData.count
                        selected: (root.f[dim.modelData.key] || "") === value
                        onClicked: root.board.setFilter(dim.modelData.key, selected ? "" : value)
                    }
                }
            }
        }
    }
}

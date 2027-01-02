// 规则拓扑 floating picker: opens at a rule's target chip. 改去向 lists every target (DIRECT, REJECT, the user's node
// groups, subscription groups, nodes) from ruleTopology.picker, searched and paged by hx-pxyd; a pick retargets
// the rule. When the rule goes to a select group, 组内切换 lists that group's members and a pick switches the
// group's current node (PUT /groups/{name}) for every rule that uses it. Up / Down move, Enter picks, Esc closes.
import QtQuick
import QtQuick.Layouts
import QtQuick.Controls.Basic as B
import HxUi

B.Popup {
    id: pop
    readonly property var search: ruleTopology.picker
    property int ruleIndex: -1
    property string ruleText: ""
    property string target: ""
    property string targetKind: ""
    property bool edited: false
    property string groupType: ""
    property string groupNow: ""
    // "target": change where the rule goes; "member": switch the target group's current node
    property string mode: "target"
    readonly property bool canSwitch: targetKind === "group" && groupType === "select"

    // Opens next to `anchor` (the chip) for one rule row.
    function openFor(anchor, row, startMode) {
        ruleIndex = row.ruleIndex;
        ruleText = row.ruleText;
        target = row.target;
        targetKind = row.targetKind;
        edited = row.edited;
        groupType = row.groupType || "";
        groupNow = row.groupNow || "";
        // below the chip when it fits, else above; when neither side fits, the roomier side with a shorter list,
        // so the chip being changed stays in view
        const p = anchor.mapToItem(parent, 0, anchor.height + 4);
        const top = anchor.mapToItem(parent, 0, -4).y;
        const want = Math.min(460, parent.height - 16);
        const below = parent.height - p.y - 8, above = top - 8;
        const downward = below >= want || (above < want && below >= above);
        height = Math.max(Math.min(240, want), Math.min(want, downward ? below : above));
        x = Math.max(8, Math.min(p.x + anchor.width - width, parent.width - width - 8));
        y = Math.max(8, Math.min(downward ? p.y : top - height, parent.height - height - 8));
        setMode(startMode === "member" && canSwitch ? "member" : "target");
        open();
    }
    function setMode(m) {
        mode = m;
        field.text = "";
        search.query = "";
        search.group = m === "member" ? target : "";
        search.exclude = [];
        search.current = m === "member" ? groupNow : target;
        search.reload();
        list.currentIndex = -1;
    }
    function pick(name, kind) {
        if (mode === "member") {
            backend.selectNode(target, name);
            backend.toast(target + " 现在用 " + name, false);
        } else {
            ruleTopology.retarget(ruleIndex, name, kind === "user" ? "group" : kind);
        }
        close();
    }

    parent: B.Overlay.overlay
    width: 380
    height: 460  // set by openFor to the room beside the chip
    padding: Theme.space3
    modal: false
    focus: true
    closePolicy: B.Popup.CloseOnEscape | B.Popup.CloseOnPressOutside
    background: PopupSurface { radius: Theme.radiusLg }
    enter: Transition {
        NumberAnimation { property: "opacity"; from: 0; to: 1; duration: Theme.durFast }
        NumberAnimation { property: "scale"; from: 0.97; to: 1; duration: Theme.durFast; easing.type: Easing.BezierSpline; easing.bezierCurve: Theme.easeOut }
    }
    exit: Transition { NumberAnimation { property: "opacity"; from: 1; to: 0; duration: Theme.durFast } }
    onOpened: field.forceActiveFocus()

    contentItem: ColumnLayout {
        spacing: Theme.space2
        Text {
            Layout.fillWidth: true
            text: pop.ruleText
            color: Theme.mutedForeground
            font.pixelSize: Theme.fontCaption
            font.family: Theme.fontMono
            elide: Text.ElideMiddle
        }
        SegmentedControl {
            visible: pop.canSwitch
            Layout.fillWidth: true
            size: "sm"
            model: [{ text: "改规则去向", icon: "git-branch" }, { text: "组内切换节点", icon: "repeat" }]
            currentIndex: pop.mode === "member" ? 1 : 0
            onActivated: i => pop.setMode(i === 1 ? "member" : "target")
        }
        Text {
            visible: pop.mode === "member"
            Layout.fillWidth: true
            text: pop.target + " 当前: " + (pop.groupNow || "—") + " · 切换后所有走这个组的规则都换节点"
            color: Theme.textFaint
            font.pixelSize: Theme.fontCaption
            wrapMode: Text.Wrap
        }
        SearchField {
            id: field
            Layout.fillWidth: true
            size: "sm"
            placeholderText: pop.mode === "member" ? "搜索组内节点" : "搜索组 / 节点 / DIRECT / REJECT"
            onTextChanged: pop.search.query = text
            Keys.onDownPressed: { list.forceActiveFocus(); list.currentIndex = 0; }
            Keys.onReturnPressed: if (list.count > 0) { const r = pop.search.results; pop.pick(r.idAt(0), list.itemAtIndex(0)?.kind || "node"); }
        }
        ListView {
            id: list
            Layout.fillWidth: true
            Layout.fillHeight: true
            clip: true
            model: pop.search.results
            boundsBehavior: Flickable.StopAtBounds
            keyNavigationEnabled: true
            highlightMoveDuration: 0
            ScrollBar.vertical: ScrollBar {}
            section.property: "section"
            section.delegate: Text {
                required property string section
                width: ListView.view.width
                topPadding: Theme.space2
                bottomPadding: 2
                leftPadding: Theme.space2
                text: section
                color: Theme.textFaint
                font.pixelSize: Theme.fontCaption
                font.weight: Font.DemiBold
            }
            onAtYEndChanged: if (atYEnd && pop.search.hasMore) pop.search.loadMore()
            Keys.onReturnPressed: if (currentItem) pop.pick(currentItem.name, currentItem.kind)
            delegate: Rectangle {
                id: row
                required property int index
                required property string name
                required property string kind
                required property string type
                required property int delay
                required property bool alive
                required property bool current
                width: ListView.view.width
                implicitHeight: 32
                radius: Theme.radiusSm
                color: ListView.isCurrentItem || hover.hovered ? Theme.popoverHover : "transparent"
                Behavior on color { ColorAnimation { duration: Theme.durFast } }
                HoverHandler { id: hover; cursorShape: Qt.PointingHandCursor }
                TapHandler { onTapped: pop.pick(row.name, row.kind) }
                RowLayout {
                    anchors.fill: parent
                    anchors.leftMargin: Theme.space2
                    anchors.rightMargin: Theme.space2
                    spacing: Theme.space2
                    Item {
                        Layout.preferredWidth: 16
                        Layout.preferredHeight: 16
                        BrandIcon { anchors.centerIn: parent; visible: row.kind === "group" && brandMark.matched; id: brandMark; name: row.name; size: 14; colored: true }
                        Icon {
                            anchors.centerIn: parent
                            visible: !(row.kind === "group" && brandMark.matched)
                            size: 14
                            name: row.kind === "direct" ? "arrow-right" : row.kind === "reject" ? "circle-x" : row.kind === "user" ? "package"
                                : row.kind === "group" ? "layers" : "server"
                            color: row.kind === "direct" ? Theme.success : row.kind === "reject" ? Theme.destructive
                                : row.kind === "node" ? Theme.mutedForeground : Theme.brand
                        }
                    }
                    Text {
                        Layout.fillWidth: true
                        text: row.name
                        color: Theme.popoverForeground
                        font.pixelSize: Theme.fontSmall
                        font.weight: row.current ? Font.DemiBold : Font.Normal
                        elide: Text.ElideRight
                    }
                    Text {
                        visible: row.kind === "node" || pop.mode === "member"
                        text: row.type
                        color: Theme.textFaint
                        font.pixelSize: Theme.fontCaption
                    }
                    LatencyPill { visible: row.kind === "node"; size: "sm"; quiet: true; delay: row.alive ? row.delay : -1; enabled: false }
                    Icon { visible: row.current; name: "check"; size: 14; color: Theme.brand }
                }
            }
            footer: Item {
                width: ListView.view ? ListView.view.width : 0
                height: pop.search.loading || pop.search.hasMore ? 32 : 0
                Spinner { anchors.centerIn: parent; size: 14; running: pop.search.loading; visible: pop.search.loading }
            }
            EmptyState {
                anchors.centerIn: parent
                width: parent.width
                visible: list.count === 0 && !pop.search.loading
                iconName: pop.search.error !== "" ? "circle-alert" : "search"
                title: pop.search.error !== "" ? "读不到候选" : "没有匹配的" + (pop.mode === "member" ? "节点" : "去向")
                text: pop.search.error
            }
        }
        RowLayout {
            Layout.fillWidth: true
            Text {
                Layout.fillWidth: true
                text: pop.search.total > 0 ? "共 " + pop.search.total + " 个" + (pop.search.hasMore ? ", 滚动加载更多" : "") : ""
                color: Theme.textFaint
                font.pixelSize: Theme.fontCaption
            }
            Button {
                visible: pop.mode === "target" && pop.edited
                size: "sm"
                kind: "ghost"
                iconName: "rotate-ccw"
                text: "还原订阅原去向"
                onClicked: { ruleTopology.retarget(pop.ruleIndex, "", ""); pop.close(); }
            }
        }
    }
}

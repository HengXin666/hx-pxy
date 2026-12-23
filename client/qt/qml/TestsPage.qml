// 测试: brand tiles that check whether common sites answer, and how fast, through the client's proxy port
// (代理) or without it (直连), like Clash Verge Rev's 网站测试 and Mihomo Party's 测试 page. All state is in
// `tester` (C++ SiteTester, context property `siteTester`); nothing runs until a tile or 全部测试 is pressed.
// Wiring in Main.qml: page 8 in a lazy PageHost; prepareShot("tests*") selects it and calls demo(name).
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page
    property var tester: siteTester
    // the entry animation plays the first time the page is on screen, not while it waits hidden in the stack
    property bool shown: false
    onVisibleChanged: if (visible) shown = true
    Component.onCompleted: if (visible) shown = true

    readonly property string route: tester.viaProxy
        ? (tester.proxyPort > 0 ? "经代理 :" + tester.proxyPort : "代理端口未知")
        : "直连"

    component TimeoutItem: MenuItem {
        property int seconds
        text: seconds + " 秒"
        checkable: true
        checked: page.tester.timeoutMs === seconds * 1000
        onTriggered: page.tester.timeoutMs = seconds * 1000
    }

    title: "网站测试"
    subtitle: "一键检查常用网站经代理或直连能不能打开, 要多久; 怀疑「是不是代理坏了」时先点这里\n"
              + (tester.running ? "测试中 · 剩 " + tester.pending
               : tester.testedCount > 0 ? tester.okCount + " / " + tester.count + " 可达" : tester.count + " 项")
              + " · " + route

    actions: [
        SegmentedControl {
            size: "sm"
            model: [{ text: "代理", icon: "shield-check" }, { text: "直连", icon: "globe" }]
            currentIndex: page.tester.viaProxy ? 0 : 1
            onActivated: i => page.tester.viaProxy = i === 0
        },
        Button {
            id: timeoutButton
            size: "sm"
            kind: "ghost"
            iconName: "timer"
            text: page.tester.timeoutMs / 1000 + " s"
            tip: "超时"
            onClicked: {
                const p = timeoutButton.mapToItem(page, 0, timeoutButton.height + 4);
                timeoutMenu.popup(page, p.x, p.y);
            }
        },
        IconButton {
            size: 28
            iconName: "plus"
            tip: "添加"
            onClicked: siteDialog.openNew()
        },
        IconButton {
            id: moreButton
            size: 28
            iconName: "ellipsis-vertical"
            tip: "更多"
            onClicked: {
                const p = moreButton.mapToItem(page, 0, moreButton.height + 4);
                moreMenu.popup(page, p.x - 140, p.y);
            }
        },
        Button {
            size: "sm"
            kind: page.tester.running ? "secondary" : "primary"
            iconName: page.tester.running ? "square" : "zap"
            text: page.tester.running ? "停止" : "全部测试"
            enabled: page.tester.count > 0
            onClicked: page.tester.running ? page.tester.cancel() : page.tester.testAll()
        }
    ]

    GridLayout {
        id: grid
        Layout.fillWidth: true
        readonly property int minTile: 210
        columns: Math.max(1, Math.floor((width + columnSpacing) / (minTile + columnSpacing)))
        columnSpacing: Theme.space3
        rowSpacing: Theme.space3
        visible: page.tester.count > 0

        Repeater {
            id: tiles
            model: page.tester
            delegate: SiteTile {
                Layout.fillWidth: true
                Layout.preferredWidth: grid.minTile
                armed: page.shown
                entryDelay: Math.min(index, 20) * 28
                onRetest: page.tester.test(index)
                onMenuRequested: (x, y) => itemMenu.openFor(this, index, x, y)
            }
        }
    }

    EmptyState {
        visible: page.tester.count === 0
        Layout.fillWidth: true
        Layout.topMargin: Theme.space8
        iconName: "radar"
        title: "没有测试项"
        text: "添加一个网站, 或恢复默认列表"
        actionText: "恢复默认"
        actionIcon: "rotate-ccw"
        onAction: page.tester.restoreDefaults()
    }

    Menu {
        id: itemMenu
        property int row: -1
        property var tile: null
        function openFor(t, r, x, y) {
            tile = t;
            row = r;
            const p = t.mapToItem(page, x, y);
            popup(page, p.x, p.y);
        }
        MenuItem { text: "测试"; iconName: "zap"; onTriggered: page.tester.test(itemMenu.row) }
        MenuItem {
            text: "编辑"
            iconName: "pencil"
            onTriggered: siteDialog.openEdit(itemMenu.row, itemMenu.tile.name, itemMenu.tile.url, itemMenu.tile.brand)
        }
        MenuItem { text: "复制 URL"; iconName: "copy"; onTriggered: backend.copyText(itemMenu.tile.url, "URL") }
        MenuSeparator {}
        MenuItem { text: "前移"; iconName: "arrow-left"; enabled: itemMenu.row > 0; onTriggered: page.tester.move(itemMenu.row, itemMenu.row - 1) }
        MenuItem {
            text: "后移"
            iconName: "arrow-right"
            enabled: itemMenu.row >= 0 && itemMenu.row < page.tester.count - 1
            onTriggered: page.tester.move(itemMenu.row, itemMenu.row + 1)
        }
        MenuSeparator {}
        MenuItem { text: "删除"; iconName: "trash-2"; danger: true; onTriggered: page.tester.remove(itemMenu.row) }
    }

    Menu {
        id: timeoutMenu
        TimeoutItem { seconds: 3 }
        TimeoutItem { seconds: 5 }
        TimeoutItem { seconds: 10 }
        TimeoutItem { seconds: 15 }
    }

    Menu {
        id: moreMenu
        MenuItem {
            text: "恢复默认列表"
            iconName: "rotate-ccw"
            enabled: page.tester.customized
            onTriggered: confirmRestore.open()
        }
    }

    ConfirmDialog {
        id: confirmRestore
        title: "恢复默认列表?"
        text: "自定义的测试项会被删除。"
        confirmText: "恢复"
        danger: true
        onAccepted: page.tester.restoreDefaults()
    }

    SiteDialog { id: siteDialog; tester: page.tester }

    function closeOverlays() {
        itemMenu.close();
        timeoutMenu.close();
        moreMenu.close();
        siteDialog.close();
        confirmRestore.close();
    }
    // screenshot: "tests" the grid, "tests-dialog" adding an item (the mark matched live), "tests-menu" a tile menu
    function demo(name) {
        shown = true;
        closeOverlays();
        if (name === "tests-dialog") siteDialog.openDemo("Hugging Face", "https://huggingface.co");
        if (name === "tests-menu" && tiles.count > 2) itemMenu.openFor(tiles.itemAt(2), 2, 180, 40);
    }
}

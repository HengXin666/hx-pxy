// 网速测试: download through one node (or a group's current node) via GET /speedtest and draw the rate live.
// Limits come from 设置 (UiPrefs speedTestUrl / Seconds / MaxMB). Closing the dialog cancels a running test.
import QtQuick
import QtQuick.Layouts
import HxUi

Dialog {
    id: dlg
    readonly property var st: backend.speedTest

    function openFor(target) {
        if (!st.running) st.reset();
        field.text = target.length > 0 ? target : backend.defaultSpeedTarget();
        open();
    }
    function rate(v) { return backend.formatBytes(Math.round(v)) + "/s"; }
    function mbps(v) { return (v * 8 / 1e6).toFixed(1) + " Mbps"; }

    title: "网速测试"
    text: "最多 " + backend.prefs.speedTestMaxMB + " MB / " + backend.prefs.speedTestSeconds + " 秒"
    iconName: "gauge"
    dialogWidth: 560
    onClosed: if (st.running) st.cancel()

    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.space2
        TextField {
            id: field
            Layout.fillWidth: true
            placeholderText: "节点或代理组名"
            enabled: !dlg.st.running
            onAccepted: if (text.length > 0) dlg.st.start(text)
        }
        Button {
            kind: dlg.st.running ? "secondary" : "primary"
            iconName: dlg.st.running ? "x" : "play"
            text: dlg.st.running ? "停止" : "开始"
            enabled: backend.connected && field.text.length > 0
            onClicked: dlg.st.running ? dlg.st.cancel() : dlg.st.start(field.text)
        }
    }

    Text {
        Layout.fillWidth: true
        visible: dlg.st.node.length > 0 && dlg.st.node !== dlg.st.target
        text: "实际节点: " + dlg.st.node
        color: Theme.mutedForeground
        font.pixelSize: Theme.fontSmall
        elide: Text.ElideRight
    }

    GridLayout {
        Layout.fillWidth: true
        columns: 4
        columnSpacing: Theme.space2
        StatTile { Layout.fillWidth: true; valueSize: Theme.fontLarge; value: dlg.rate(dlg.st.rate); caption: "当前" }
        StatTile { Layout.fillWidth: true; valueSize: Theme.fontLarge; value: dlg.rate(dlg.st.average); caption: "平均 · " + dlg.mbps(dlg.st.average) }
        StatTile { Layout.fillWidth: true; valueSize: Theme.fontLarge; value: dlg.rate(dlg.st.peak); caption: "峰值" }
        StatTile {
            Layout.fillWidth: true
            valueSize: Theme.fontLarge
            value: dlg.st.ttfbMs > 0 ? dlg.st.ttfbMs + " ms" : "—"
            caption: "首字节 · " + backend.formatBytes(Math.round(dlg.st.bytes))
        }
    }

    AreaChart {
        Layout.fillWidth: true
        chartHeight: 140
        legend: false
        series: [{ name: "下载", values: dlg.st.series, color: Theme.chart2 }]
        label: v => dlg.rate(v)
        yTickBase: 1024
        // a progress sample about every 250 ms: name the slot by seconds since the start
        xLabel: (index, count) => (index * 0.25).toFixed(1) + "s"
    }

    ProgressBar {
        Layout.fillWidth: true
        value: dlg.st.progress
        tone: dlg.st.state === "error" ? "danger" : dlg.st.state === "done" ? "success" : "brand"
    }

    Text {
        Layout.fillWidth: true
        visible: dlg.st.message.length > 0
        text: dlg.st.message
        wrapMode: Text.Wrap
        color: dlg.st.state === "error" ? Theme.destructive : Theme.mutedForeground
        font.pixelSize: Theme.fontSmall
    }

    buttons: [
        Button { text: "关闭"; onClicked: dlg.close() }
    ]
}

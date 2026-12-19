// HX-Pxy 网速: a KDE Plasma 6 panel widget showing ↑/↓ as text. Polls GET /api/v1/client/traffic
// (docs/CLIENT_API.md §3.4) once a second with the client token. Without settings it tries the merged hx-pxyd on
// 127.0.0.1:19090 with ~/.local/share/hx-pxy/client-token, then the client's bundled one on 127.0.0.1:19390 with
// ~/.local/share/hx-pxy-client/client-token. The token files are read through the executable data engine (QML
// cannot read local files), once at start and again whenever a request is refused.
import QtQuick
import QtQuick.Layouts
import org.kde.plasma.plasmoid
import org.kde.plasma.core as PlasmaCore
import org.kde.plasma.components as PlasmaComponents
import org.kde.plasma.plasma5support as P5Support
import org.kde.kirigami as Kirigami

PlasmoidItem {
    id: root

    property real up: 0
    property real down: 0
    // up+down by final hop (CLIENT_API §3.4.1); -1 = an older daemon without the split
    property real directRate: -1
    property real proxyRate: -1
    property real rejectRate: -1
    property bool online: false
    property string error: ""
    // candidates: [{ url, token }], tried in order until one answers
    property var candidates: []
    property int current: 0

    readonly property string cfgUrl: Plasmoid.configuration.baseUrl
    readonly property string cfgToken: Plasmoid.configuration.tokenFile
    readonly property bool twoLines: Plasmoid.configuration.vertical

    function rate(v) {
        const u = ["B/s", "KB/s", "MB/s", "GB/s"];
        let i = 0;
        while (v >= 1024 && i < u.length - 1) { v /= 1024; ++i; }
        return (i === 0 ? Math.round(v) : v.toFixed(v >= 100 ? 0 : 1)) + " " + u[i];
    }

    function readTokens() {
        const q = s => "'" + String(s).replace(/'/g, "'\\''") + "'";
        const d = "${XDG_DATA_HOME:-$HOME/.local/share}";
        const cmd = "sh -c 'printf \"merged:\"; cat \"" + d + "/hx-pxy/client-token\" 2>/dev/null; echo;"
                  + " printf \"bundled:\"; cat \"" + d + "/hx-pxy-client/client-token\" 2>/dev/null; echo;"
                  + " if [ -n \"$1\" ]; then printf \"custom:\"; cat \"$1\" 2>/dev/null; echo; fi' _ " + q(cfgToken);
        exec.connectSource(cmd);
    }

    function applyTokens(out) {
        const tok = {};
        for (const line of out.split("\n")) {
            const i = line.indexOf(":");
            if (i > 0) tok[line.slice(0, i)] = line.slice(i + 1).trim();
        }
        const list = [];
        if (cfgUrl.length > 0) {
            const url = cfgUrl.replace(/\/+$/, "");
            for (const t of [tok.custom, tok.merged, tok.bundled])
                if (t) list.push({ url: url, token: t });
        } else {
            if (tok.custom) list.push({ url: "http://127.0.0.1:19090", token: tok.custom }, { url: "http://127.0.0.1:19390", token: tok.custom });
            if (tok.merged) list.push({ url: "http://127.0.0.1:19090", token: tok.merged });
            if (tok.bundled) list.push({ url: "http://127.0.0.1:19390", token: tok.bundled });
        }
        candidates = list;
        current = 0;
        if (list.length === 0) { online = false; error = "没有找到 client-token"; }
    }

    function poll() {
        if (candidates.length === 0) return;
        const c = candidates[current % candidates.length];
        const xhr = new XMLHttpRequest();
        xhr.open("GET", c.url + "/api/v1/client/traffic");
        xhr.setRequestHeader("Authorization", "Bearer " + c.token);
        xhr.timeout = 1500;
        xhr.onreadystatechange = function () {
            if (xhr.readyState !== XMLHttpRequest.DONE) return;
            if (xhr.status === 200) {
                try {
                    const j = JSON.parse(xhr.responseText);
                    up = j.up || 0;
                    down = j.down || 0;
                    const sum = r => r ? (r.up || 0) + (r.down || 0) : -1;
                    directRate = sum(j.direct);
                    proxyRate = sum(j.proxy);
                    rejectRate = sum(j.reject);
                    online = true;
                    error = "";
                    return;
                } catch (e) { error = "响应无法解析"; }
            } else {
                error = xhr.status === 0 ? "连不上 " + c.url : "HTTP " + xhr.status + " (" + c.url + ")";
            }
            online = false;
            up = down = 0;
            // next candidate; after a full round re-read the token files (the daemon may have rotated one)
            current = (current + 1) % Math.max(1, candidates.length);
            if (current === 0 || xhr.status === 401) readTokens();
        };
        xhr.send();
    }

    onCfgUrlChanged: readTokens()
    onCfgTokenChanged: readTokens()
    Component.onCompleted: readTokens()

    P5Support.DataSource {
        id: exec
        engine: "executable"
        connectedSources: []
        onNewData: (source, data) => {
            root.applyTokens(data["stdout"] || "");
            disconnectSource(source);
        }
    }

    Timer {
        interval: Math.max(500, Plasmoid.configuration.intervalMs)
        running: true
        repeat: true
        triggeredOnStart: true
        onTriggered: root.poll()
    }

    Plasmoid.icon: "network-transmit-receive"
    // upload amber, download teal; idle (<1 KB/s) dimmed, >=1 MB/s bold
    readonly property color upColor: "#f5a524"
    readonly property color downColor: "#2dd4bf"
    toolTipMainText: "HX-Pxy"
    toolTipSubText: !online ? (error || "未连接")
        : "↑ " + rate(up) + "   ↓ " + rate(down)
          + (directRate < 0 ? "" : "\n直连 " + rate(directRate) + " · 代理 " + rate(proxyRate)
                                   + (rejectRate > 0 ? " · 拒绝 " + rate(rejectRate) : ""))

    compactRepresentation: MouseArea {
        Layout.minimumWidth: grid.implicitWidth + Kirigami.Units.smallSpacing * 2
        Layout.preferredWidth: Layout.minimumWidth
        onClicked: root.expanded = !root.expanded
        GridLayout {
            id: grid
            anchors.centerIn: parent
            columns: root.twoLines ? 1 : 2
            rowSpacing: 0
            columnSpacing: Kirigami.Units.smallSpacing * 2
            PlasmaComponents.Label {
                text: "↑ " + root.rate(root.up)
                color: root.online ? root.upColor : Kirigami.Theme.disabledTextColor
                font.pixelSize: root.twoLines ? Kirigami.Theme.smallFont.pixelSize : Kirigami.Theme.defaultFont.pixelSize
                font.features: ({ "tnum": 1 })
                font.weight: root.up >= 1048576 ? Font.DemiBold : Font.Normal
                opacity: !root.online ? 0.5 : (root.up < 1024 ? 0.6 : 1)
            }
            PlasmaComponents.Label {
                text: "↓ " + root.rate(root.down)
                color: root.online ? root.downColor : Kirigami.Theme.disabledTextColor
                font.pixelSize: root.twoLines ? Kirigami.Theme.smallFont.pixelSize : Kirigami.Theme.defaultFont.pixelSize
                font.features: ({ "tnum": 1 })
                font.weight: root.down >= 1048576 ? Font.DemiBold : Font.Normal
                opacity: !root.online ? 0.5 : (root.down < 1024 ? 0.6 : 1)
            }
        }
    }

    fullRepresentation: ColumnLayout {
        Layout.preferredWidth: Kirigami.Units.gridUnit * 12
        PlasmaComponents.Label { text: "上传  " + root.rate(root.up) }
        PlasmaComponents.Label { text: "下载  " + root.rate(root.down) }
        PlasmaComponents.Label {
            Layout.fillWidth: true
            text: root.online ? root.candidates[root.current % Math.max(1, root.candidates.length)].url : (root.error || "未连接")
            opacity: 0.7
            wrapMode: Text.Wrap
        }
    }
}

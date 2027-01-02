// 设置: local UI preferences in five sections (常规, 网络, 外观, 接入 Agent, 关于); proxy state lives in hx-pxyd. Each row is a
// label and at most one short hint; env vars, file paths and lookup orders sit in the (i) tooltips.
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page
    readonly property var cfg: backend.settings
    readonly property var themes: ["system", "dark", "light"]
    readonly property string hostText: cfg.effectiveBaseUrl.replace(/^https?:\/\//, "")

    title: "设置"
    subtitle: "客户端自己的偏好: 连接哪个守护进程, 测速参数, TUN 授权, 外观与托盘; 代理怎么走不在这里改\n"
              + "客户端 v" + appVersion + " · " + (backend.connected ? "已连接 " + hostText : "未连接")
              + (backend.daemonVersion.length > 0 ? " · 后台 hx-pxyd " + backend.daemonVersion : "")
    maxContentWidth: 880

    // screenshot settings-agent: bring 接入 Agent into view
    function demoAgent() { page.scrollTo(agentTitle); }
    // screenshot settings-ipaudit: bring IP 质量 (automatic audit, class groups) into view
    function demoIpAudit() { page.scrollTo(ipAudit); }
    // screenshot settings-speed: bring 网速抽样 (sampler switch, 按流量计费, budget, traffic) into view
    function demoSpeed() { page.scrollTo(speedSampler); }
    // screenshot settings-ipkeys: bring 纯净度数据源密钥 into view
    function demoIpKeys() { page.scrollTo(ipKeys); }

    SectionTitle { text: "常规"; iconName: "sliders-horizontal"; Layout.topMargin: 0 }
    Card {
        spacing: Theme.space4
        SettingRow {
            iconName: "link"
            title: "守护进程地址"
            text: page.cfg.urlFromEnv ? "由启动环境指定" : ""
            InfoTip {
                text: (page.cfg.urlFromEnv ? "HX_PXY_URL=" + page.cfg.effectiveBaseUrl + "\n" : "")
                      + "客户端只是界面, 代理由后台的 hx-pxyd (控制面) 管; 这里填它的 API 地址\n"
                      + "默认 http://127.0.0.1:19090, 由客户端自己的守护进程监听 (由客户端托管);"
                      + " 填别的地址则连接外部实例 (不受客户端管理), 客户端不会启动或停止它"
            }
            TextField {
                id: urlField
                implicitWidth: 280
                size: "sm"
                font.family: Theme.fontMono
                enabled: !page.cfg.urlFromEnv
                text: page.cfg.urlFromEnv ? page.cfg.effectiveBaseUrl : page.cfg.baseUrl
                placeholderText: "http://127.0.0.1:19090"
                onAccepted: page.cfg.baseUrl = text
            }
        }
        SettingRow {
            iconName: "key"
            divider: true
            title: "令牌"
            text: page.cfg.tokenFromEnv ? "由启动环境指定" : page.cfg.tokenFile.length > 0 ? "" : "自动查找"
            InfoTip {
                text: "正在使用 " + page.cfg.effectiveTokenFile
                      + "\n查找顺序: HX_PXY_CLIENT_TOKEN_FILE > 这里 > ~/.local/share/hx-pxy/client-token > $HX_PXY_DATA_DIR/client-token"
            }
            TextField {
                id: tokenField
                implicitWidth: 280
                size: "sm"
                font.family: Theme.fontMono
                enabled: !page.cfg.tokenFromEnv
                text: page.cfg.tokenFile
                placeholderText: "令牌文件路径 (可留空)"
                onAccepted: page.cfg.tokenFile = text
            }
        }
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space3
            Badge {
                text: backend.connected ? "已连接" : "未连接"
                tone: backend.connected ? "success" : "danger"
                dot: true
            }
            // whose daemon this is: our unit (退出 stops it) or an external one we never start or stop
            Badge {
                visible: daemon.ownership !== "none"
                text: daemon.ownershipText
                tone: daemon.ownership === "managed" ? "info" : "warning"
            }
            // the daemon's own version (system/info, #111): it can differ from the client's
            Badge {
                visible: backend.daemonVersion.length > 0
                text: "hx-pxyd " + backend.daemonVersion
                tone: backend.schemaNewer ? "warning" : "neutral"
            }
            Text {
                Layout.fillWidth: true
                text: backend.connected ? page.hostText : (backend.connectionError || "正在重试…")
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
                font.family: backend.connected ? Theme.fontMono : Theme.fontSans
                elide: Text.ElideRight
            }
            Button {
                size: "sm"
                kind: "secondary"
                iconName: "refresh-cw"
                text: "应用并重连"
                onClicked: {
                    page.cfg.baseUrl = urlField.text;
                    page.cfg.tokenFile = tokenField.text;
                    backend.reconnect();
                }
            }
        }
        SettingRow {
            iconName: "power"
            divider: true
            title: "登录时启动"
            text: "启动后只在托盘"
            InfoTip { text: "默认开启 (首次运行时打开, 关掉后不再自动打开); 写入 ~/.config/autostart/hx-pxy-client.desktop" }
            ToggleSwitch {
                checked: page.cfg.autostart
                onToggled: {
                    page.cfg.autostart = checked;
                    checked = Qt.binding(() => page.cfg.autostart);
                }
            }
        }
    }

    SectionTitle { text: "网络"; iconName: "wifi" }
    Card {
        spacing: Theme.space4
        // kept by hx-pxyd (/status switchClose, #261), so every front end shows the same choice
        SettingRow {
            id: switchCloseRow
            readonly property var modes: ["smart", "all", "off"]
            iconName: "unplug"
            title: "切换后断开旧连接"
            text: backend.status.switchClose === "all" ? "换节点后, 经原节点的连接全部断开, 立即重连到新节点"
                : backend.status.switchClose === "off" ? "旧连接留在原节点, 直到程序自己断开; 有的页面会一直卡住"
                : "原节点还通时保留 SSH 和正在传大文件的长连接, 其余重连到新节点; 原节点不通时全部断开"
            InfoTip {
                text: "智能: 原节点还通时保留目的端口 22 与超过 5 分钟仍在走流量的连接, 其余断开; 原节点不通时全部断开\n"
                      + "全部断开: 经原节点到这个组的连接一律断开\n不断开: 旧连接留在原节点\n"
                      + "手选, 自动选, 组自己换节点, 订阅删掉节点都按这里的方式处理"
            }
            SegmentedControl {
                size: "sm"
                enabled: backend.connected
                model: ["智能", "全部断开", "不断开"]
                currentIndex: Math.max(0, switchCloseRow.modes.indexOf(backend.status.switchClose))
                onActivated: i => {
                    backend.setSwitchClose(switchCloseRow.modes[i]);
                    currentIndex = Qt.binding(() => Math.max(0, switchCloseRow.modes.indexOf(backend.status.switchClose)));
                }
            }
        }
        // kept by hx-pxyd (/status blockPCDN): the built-in list goes before every profile rule
        SettingRow {
            divider: true
            iconName: "shield"
            title: "屏蔽 PCDN"
            text: "拒绝 B 站等视频站的 PCDN / P2P 节点, 播放器立刻改用正常 CDN"
            InfoTip { text: "失效的 PCDN 节点会让播放器干等几秒; 名单随客户端内置, 排在订阅规则之前" }
            ToggleSwitch {
                enabled: backend.connected
                checked: backend.status.blockPCDN
                onToggled: {
                    backend.setBlockPCDN(checked);
                    checked = Qt.binding(() => backend.status.blockPCDN);
                }
            }
        }
        SettingRow {
            divider: true
            iconName: "zap"
            title: "延迟测试地址"
            InfoTip { text: "测延迟时 hx-pxyd 经每个节点请求这个地址" }
            TextField {
                implicitWidth: 320
                size: "sm"
                font.family: Theme.fontMono
                text: page.cfg.latencyUrl
                onEditingFinished: page.cfg.latencyUrl = text
                Component.onCompleted: cursorPosition = 0
            }
        }
        SettingRow {
            iconName: "timer"
            divider: true
            title: "延迟超时"
            InfoTip { text: "超过即记为超时 (500 – 30000 ms)" }
            TextField {
                implicitWidth: 90
                size: "sm"
                font.family: Theme.fontMono
                horizontalAlignment: TextInput.AlignRight
                text: page.cfg.latencyTimeoutMs
                validator: IntValidator { bottom: 500; top: 30000 }
                onEditingFinished: page.cfg.latencyTimeoutMs = parseInt(text) || 5000
            }
            Text { text: "ms"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        }
        SettingRow {
            iconName: "gauge"
            divider: true
            title: "网速测试文件"
            InfoTip { text: "网速测试经所选节点下载这个文件" }
            TextField {
                implicitWidth: 320
                size: "sm"
                font.family: Theme.fontMono
                text: backend.prefs.speedTestUrl
                onEditingFinished: backend.prefs.speedTestUrl = text
                Component.onCompleted: cursorPosition = 0  // show where the URL starts, not its tail
            }
        }
        SettingRow {
            iconName: "timer"
            divider: true
            title: "网速测试上限"
            text: "先到者为止"
            InfoTip { text: "最多 60 秒, 200 MB" }
            TextField {
                implicitWidth: 64
                size: "sm"
                font.family: Theme.fontMono
                horizontalAlignment: TextInput.AlignRight
                text: backend.prefs.speedTestSeconds
                validator: IntValidator { bottom: 3; top: 60 }
                onEditingFinished: backend.prefs.speedTestSeconds = parseInt(text) || 15
            }
            Text { text: "秒"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
            TextField {
                implicitWidth: 64
                size: "sm"
                font.family: Theme.fontMono
                horizontalAlignment: TextInput.AlignRight
                text: backend.prefs.speedTestMaxMB
                validator: IntValidator { bottom: 1; top: 200 }
                onEditingFinished: backend.prefs.speedTestMaxMB = parseInt(text) || 25
            }
            Text { text: "MB"; color: Theme.mutedForeground; font.pixelSize: Theme.fontSmall }
        }
        SettingRow {
            iconName: "shield-check"
            divider: true
            title: "TUN 授权"
            text: !daemon.managed ? "由外部 hx-pxyd 负责" : backend.status.tunAvailable ? "已授权" : "需要授权一次"
            InfoTip {
                text: "TUN = 虚拟网卡, 接管所有程序的流量 (包括不认系统代理的终端, 游戏)\n"
                    + (daemon.managed ? "TUN 需要 Mihomo 带 CAP_NET_ADMIN; 用 pkexec 对内置的 Mihomo 执行一次 setcap, 之后无需 root"
                                     : "当前连接的是外部 hx-pxyd, TUN 权限由它的 systemd 单元负责")
            }
            Button {
                size: "sm"
                kind: backend.status.tunReason === "no_capability" ? "primary" : "secondary"
                iconName: "shield-check"
                text: daemon.tunBusy ? "正在授权…" : backend.status.tunAvailable ? "已可用" : "授权"
                loading: daemon.tunBusy
                enabled: daemon.managed && !daemon.tunBusy && !backend.status.tunAvailable
                onClicked: daemon.enableTun()
            }
        }
        EnvFixRow {}
    }

    SpeedSamplerSettings { id: speedSampler }
    IpAuditSettings { id: ipAudit }
    IpAuditKeysSettings { id: ipKeys }
    SectionTitle { text: "外观"; iconName: "palette" }
    Card {
        spacing: Theme.space4
        SettingRow {
            iconName: "monitor"
            title: "主题"
            SegmentedControl {
                size: "sm"
                model: [{ text: "跟随系统", icon: "monitor" }, { text: "深色", icon: "moon" }, { text: "浅色", icon: "sun" }]
                currentIndex: Math.max(0, page.themes.indexOf(page.cfg.theme))
                onActivated: i => {
                    page.cfg.theme = page.themes[i];
                    currentIndex = Qt.binding(() => Math.max(0, page.themes.indexOf(page.cfg.theme)));
                }
            }
        }
        SettingRow {
            iconName: "activity"
            divider: true
            title: "托盘图标"
            InfoTip { text: "指示器: 上下两列网速格, 数字在悬停提示里\n数字: 图标里直接写网速\n图标: 只显示应用图标" }
            SegmentedControl {
                size: "sm"
                model: ["指示器", "数字", "图标"]
                currentIndex: Math.max(0, ["indicator", "text", "icon"].indexOf(backend.prefs.trayStyle))
                onActivated: i => backend.prefs.trayStyle = ["indicator", "text", "icon"][i]
            }
        }
        SettingRow {
            iconName: "picture-in-picture-2"
            divider: true
            title: "悬浮网速窗"
            text: "置顶小窗, 双击打开主窗口"
            InfoTip { text: "可拖动; Wayland 下位置由合成器决定" }
            ToggleSwitch { checked: backend.prefs.speedBar; onToggled: backend.prefs.speedBar = checked }
        }
        SettingRow {
            visible: backend.prefs.speedBar
            iconName: "eye-off"
            title: "鼠标穿透"
            InfoTip { text: "点击落到下面的窗口; 打开后要在这里关掉才能再拖动" }
            ToggleSwitch { checked: backend.prefs.speedBarClickThrough; onToggled: backend.prefs.speedBarClickThrough = checked }
        }
        SettingRow {
            visible: backend.prefs.speedBar
            iconName: "activity"
            title: "显示曲线"
            ToggleSwitch { checked: backend.prefs.speedBarGraph; onToggled: backend.prefs.speedBarGraph = checked }
        }
        SettingRow {
            iconName: "layout-dashboard"
            divider: true
            title: "KDE 面板小部件"
            text: plasmoid.message.length > 0 ? plasmoid.message : plasmoid.available ? "在面板上显示网速" : "需要 KDE Plasma 6"
            InfoTip { text: "用 kpackagetool6 安装到 ~/.local/share/plasma" }
            Button {
                size: "sm"
                kind: "secondary"
                iconName: "download"
                text: plasmoid.busy ? "正在安装…" : "安装 / 更新"
                loading: plasmoid.busy
                enabled: plasmoid.available && !plasmoid.busy
                onClicked: plasmoid.install()
            }
        }
    }

    SectionTitle { id: agentTitle; text: "接入 Agent"; iconName: "sparkles" }
    AgentAccessCard {}
    SectionTitle { text: "关于"; iconName: "info" }
    Card {
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space4
            Avatar { source: "qrc:/icons/hx-pxy-256.png"; name: "HX-Pxy"; size: 48 }
            ColumnLayout {
                Layout.fillWidth: true
                spacing: 2
                Text { text: "HX-Pxy " + appVersion; color: Theme.foreground; font.pixelSize: Theme.fontLarge; font.weight: Font.DemiBold }
                Text {
                    Layout.fillWidth: true
                    text: "Qt " + qtVersion + " · HX-UI-Qt " + HxUtil.version
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall
                    font.family: Theme.fontMono
                    elide: Text.ElideRight
                }
            }
            Button {
                size: "sm"
                kind: "ghost"
                iconName: "external-link"
                text: "GitHub"
                onClicked: Qt.openUrlExternally("https://github.com/HengXin666/hx-pxy")
            }
        }
        Rectangle { Layout.fillWidth: true; implicitHeight: 1; color: Theme.border }
        UpdateStatus { updater: appUpdater; showPrefs: true }
        Text {
            Layout.fillWidth: true
            visible: daemon.message.length > 0
            text: daemon.message
            color: Theme.textFaint
            font.pixelSize: Theme.fontCaption
            wrapMode: Text.Wrap
        }
    }
}

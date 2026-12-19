// 设置: update status first, then the backend connection, appearance, startup, desktop (tray style, floating speed
// bar, KDE panel widget), latency and speed test, TUN
// permission and about. Only local UI preferences live here; proxy state is in hx-pxyd.
import QtQuick
import QtQuick.Layouts
import HxUi

Page {
    id: page
    readonly property var cfg: backend.settings
    readonly property var themes: ["system", "dark", "light"]

    title: "设置"
    subtitle: "这里只有本机界面偏好; 代理状态都在 hx-pxyd 里, 与 Web 控制台共享"
    maxContentWidth: 880


    Card {
        title: "版本与更新"
        subtitle: "从 GitHub Release (client-v*) 下载新的 AppImage, 校验 SHA256 后原地替换"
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

    Card {
        title: "连接 hx-pxyd"
        spacing: Theme.space4
        SettingRow {
            iconName: "link"
            title: "控制面地址"
            text: page.cfg.urlFromEnv ? "由环境变量 HX_PXY_URL 指定: " + page.cfg.effectiveBaseUrl
                                      : "当前 " + page.cfg.effectiveBaseUrl + " (默认 http://127.0.0.1:19090, 无响应时启动内置守护进程)"
            TextField {
                id: urlField
                implicitWidth: 280
                size: "sm"
                font.family: Theme.fontMono
                enabled: !page.cfg.urlFromEnv
                text: page.cfg.baseUrl
                placeholderText: "http://127.0.0.1:19090"
                onAccepted: page.cfg.baseUrl = text
            }
        }
        SettingRow {
            iconName: "key"
            divider: true
            title: "令牌文件"
            text: (page.cfg.tokenFromEnv ? "由 HX_PXY_CLIENT_TOKEN_FILE 指定: " : "正在使用: ") + page.cfg.effectiveTokenFile
                  + "\n查找顺序: HX_PXY_CLIENT_TOKEN_FILE > 这里 > ~/.local/share/hx-pxy/client-token > $HX_PXY_DATA_DIR/client-token"
            TextField {
                id: tokenField
                implicitWidth: 280
                size: "sm"
                font.family: Theme.fontMono
                enabled: !page.cfg.tokenFromEnv
                text: page.cfg.tokenFile
                placeholderText: "留空按默认顺序查找"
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
            Text {
                Layout.fillWidth: true
                text: backend.connected ? "状态版本 #" + backend.status.revision + " · " + page.cfg.effectiveBaseUrl : (backend.connectionError || "正在重试…")
                color: Theme.mutedForeground
                font.pixelSize: Theme.fontSmall
                elide: Text.ElideRight
            }
            Button {
                size: "sm"
                kind: "primary"
                iconName: "refresh-cw"
                text: "应用并重连"
                onClicked: {
                    page.cfg.baseUrl = urlField.text;
                    page.cfg.tokenFile = tokenField.text;
                    backend.reconnect();
                }
            }
        }
    }

    Card {
        title: "外观与启动"
        spacing: Theme.space4
        SettingRow {
            iconName: "palette"
            title: "主题"
            text: "跟随系统时随桌面的深色 / 浅色切换"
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
            iconName: "power"
            divider: true
            title: "登录时启动"
            text: "写入 ~/.config/autostart/hx-pxy-client.desktop, 启动后只在托盘"
            ToggleSwitch {
                checked: page.cfg.autostart
                onToggled: {
                    page.cfg.autostart = checked;
                    checked = Qt.binding(() => page.cfg.autostart);
                }
            }
        }
    }

    Card {
        id: desktopCard
        title: "桌面"
        subtitle: "托盘图标, 悬浮网速窗与 KDE 面板小部件"
        spacing: Theme.space4
        SettingRow {
            iconName: "activity"
            title: "托盘样式"
            text: "指示器: 上下两列的网速格, 精确数字在悬停提示里; 数字: 图标里直接写网速; 图标: 只显示应用图标"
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
            text: "置顶的小窗显示实时网速, 可拖动; 双击打开主窗口 (Wayland 下位置由合成器决定)"
            ToggleSwitch { checked: backend.prefs.speedBar; onToggled: backend.prefs.speedBar = checked }
        }
        SettingRow {
            visible: backend.prefs.speedBar
            iconName: "eye-off"
            title: "鼠标穿透"
            text: "点击落到下面的窗口; 打开后要在这里关掉才能再拖动"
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
            text: plasmoid.message.length > 0 ? plasmoid.message
                  : plasmoid.available ? "在 Plasma 6 面板上显示 ↑/↓ 网速 (kpackagetool6 安装到 ~/.local/share/plasma)"
                  : "需要 KDE Plasma 6 (kpackagetool6)"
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

    Card {
        title: "延迟测试"
        spacing: Theme.space4
        SettingRow {
            iconName: "zap"
            title: "测试地址"
            text: "代理页测速时由 hx-pxyd 经每个节点请求此地址"
            TextField {
                implicitWidth: 320
                size: "sm"
                font.family: Theme.fontMono
                text: page.cfg.latencyUrl
                onEditingFinished: page.cfg.latencyUrl = text
            }
        }
        SettingRow {
            iconName: "timer"
            divider: true
            title: "超时"
            text: "超过即记为超时 (500 – 30000 ms)"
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
            title: "网速测试地址"
            text: "代理页 网速测试 经所选节点下载此文件"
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
            title: "网速测试上限"
            text: "先到者为止 (最多 60 秒, 200 MB)"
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
    }

    Card {
        title: "TUN 权限"
        SettingRow {
            iconName: "shield-check"
            title: "启用 TUN 权限"
            text: daemon.managed
                  ? "TUN 需要 Mihomo 带 CAP_NET_ADMIN; 用 pkexec 为内置的 Mihomo 授权一次 (setcap), 之后无需 root"
                  : "当前连接的是外部 hx-pxyd, TUN 权限由它的 systemd 单元负责"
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
    }

    Card {
        title: "关于"
        RowLayout {
            Layout.fillWidth: true
            spacing: Theme.space4
            Avatar { source: "qrc:/icons/hx-pxy-256.png"; name: "HX-Pxy"; size: 56 }
            ColumnLayout {
                Layout.fillWidth: true
                spacing: 2
                Text { text: "HX-Pxy " + appVersion; color: Theme.foreground; font.pixelSize: Theme.fontLarge; font.weight: Font.DemiBold }
                Text {
                    Layout.fillWidth: true
                    text: "hx-pxyd 的 Linux 桌面客户端, 取代 Clash Verge Rev · Qt " + qtVersion + " · HX-UI-Qt " + HxUtil.version
                    color: Theme.mutedForeground
                    font.pixelSize: Theme.fontSmall
                    wrapMode: Text.Wrap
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
    }
}

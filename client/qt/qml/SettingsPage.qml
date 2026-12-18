// 设置: backend address and token file, theme, autostart, latency test
import QtQuick
import QtQuick.Controls.Basic
import QtQuick.Layouts

Flickable {
    id: page
    readonly property var cfg: backend.settings
    contentHeight: col.implicitHeight + 48
    clip: true
    boundsBehavior: Flickable.StopAtBounds
    ScrollBar.vertical: ScrollBar {}

    ColumnLayout {
        id: col
        x: 24
        y: 22
        width: Math.min(page.width - 48, 820)
        spacing: 14

        PageHeader { title: "设置"; subtitle: "这里只有本机界面偏好; 代理状态都在 hx-pxyd 里, 两个前端共享" }

        Card {
            title: "连接 hx-pxyd"
            icon: Icons.link
            Layout.fillWidth: true
            spacing: 14
            SettingRow {
                text: "控制面地址"
                hint: page.cfg.urlFromEnv ? "由环境变量 HX_PXY_URL 指定: " + page.cfg.effectiveBaseUrl
                                          : "当前 " + page.cfg.effectiveBaseUrl + " (默认 http://127.0.0.1:19090)"
                FieldBox {
                    id: urlField
                    implicitWidth: 280
                    mono: true
                    enabled: !page.cfg.urlFromEnv
                    text: page.cfg.baseUrl
                    placeholder: "http://127.0.0.1:19090"
                    onAccepted: page.cfg.baseUrl = text
                }
            }
            SettingRow {
                text: "令牌文件"
                hint: (page.cfg.tokenFromEnv ? "由 HX_PXY_CLIENT_TOKEN_FILE 指定: " : "正在使用: ") + page.cfg.effectiveTokenFile
                      + "\n查找顺序: HX_PXY_CLIENT_TOKEN_FILE > 这里 > ~/.local/share/hx-pxy/client-token > $HX_PXY_DATA_DIR/client-token"
                FieldBox {
                    id: tokenField
                    implicitWidth: 280
                    mono: true
                    enabled: !page.cfg.tokenFromEnv
                    text: page.cfg.tokenFile
                    placeholder: "留空按默认顺序查找"
                    onAccepted: page.cfg.tokenFile = text
                }
            }
            RowLayout {
                spacing: 10
                Rectangle { width: 8; height: 8; radius: 4; color: backend.connected ? Theme.success : Theme.destructive }
                Text {
                    Layout.fillWidth: true
                    text: backend.connected ? "已连接, 状态版本 #" + backend.status.revision : (backend.connectionError || "未连接")
                    color: Theme.mutedForeground
                    font.pixelSize: 12
                    elide: Text.ElideRight
                }
                PillButton {
                    text: "应用并重连"
                    kind: "accent"
                    size: 30
                    onClicked: {
                        page.cfg.baseUrl = urlField.text;
                        page.cfg.tokenFile = tokenField.text;
                        backend.reconnect();
                    }
                }
            }
        }

        Card {
            title: "外观"
            icon: Icons.palette
            Layout.fillWidth: true
            SettingRow {
                text: "主题"
                hint: "跟随系统时随桌面的深色 / 浅色切换"
                Segmented {
                    itemWidth: 72
                    value: page.cfg.theme
                    options: [{ label: "跟随系统", value: "system" }, { label: "深色", value: "dark" }, { label: "浅色", value: "light" }]
                    onPicked: v => page.cfg.theme = v
                }
            }
        }

        Card {
            title: "启动"
            icon: Icons.power
            Layout.fillWidth: true
            SettingRow {
                text: "登录时启动"
                hint: "写入 ~/.config/autostart/hx-pxy-client.desktop, 启动后只在托盘"
                ToggleSwitch { checked: page.cfg.autostart; onToggled: on => page.cfg.autostart = on }
            }
        }

        Card {
            title: "延迟测试"
            icon: Icons.bolt
            Layout.fillWidth: true
            spacing: 14
            SettingRow {
                text: "测试地址"
                hint: "代理页测速时由 hx-pxyd 经每个节点请求此地址"
                FieldBox {
                    implicitWidth: 320
                    mono: true
                    text: page.cfg.latencyUrl
                    onEditingFinished: page.cfg.latencyUrl = text
                }
            }
            SettingRow {
                text: "超时"
                hint: "超过即记为超时 (500 – 30000 ms)"
                FieldBox {
                    implicitWidth: 100
                    mono: true
                    text: page.cfg.latencyTimeoutMs
                    field.validator: IntValidator { bottom: 500; top: 30000 }
                    onEditingFinished: page.cfg.latencyTimeoutMs = parseInt(text) || 5000
                }
                Text { text: "ms"; color: Theme.mutedForeground; font.pixelSize: 12 }
            }
        }

        Text {
            Layout.topMargin: 4
            text: "hx-pxy-client " + Qt.application.version + " · Qt " + qtVersion
            color: Theme.textFaint
            font.pixelSize: 11
        }
    }
}

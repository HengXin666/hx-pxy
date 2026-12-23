// 设置 · 接入 Agent (the page puts its section heading above): hands this machine's hx-pxy to an Agent (Claude Code, Cursor ...). The MCP address comes from
// the daemon's system/info; 复制 MCP 配置 reads the token file only on the click and puts the JSON on the clipboard,
// nothing shows or logs the token. 复制给 Agent 的说明 is a short prompt that points at the skill and carries no token.
import QtQuick
import QtQuick.Layouts
import HxUi
import HxPxy.Backend

Card {
    id: card
    spacing: Theme.space4
    property string copyError: ""

    function ago(iso) {
        if (!iso) return "还没有 Agent 调用过";
        const seconds = Math.max(0, Math.round((Date.now() - Date.parse(iso)) / 1000));
        if (seconds < 60) return "最近一次 Agent 调用: 刚刚";
        if (seconds < 3600) return "最近一次 Agent 调用: " + Math.round(seconds / 60) + " 分钟前";
        if (seconds < 86400) return "最近一次 Agent 调用: " + Math.round(seconds / 3600) + " 小时前";
        return "最近一次 Agent 调用: " + Math.round(seconds / 86400) + " 天前";
    }

    AgentAccess {
        id: agent
        baseUrl: backend.settings.effectiveBaseUrl
        tokenFile: backend.settings.effectiveTokenFile
    }
    Component.onCompleted: agent.refresh()
    onVisibleChanged: if (visible) agent.refresh()
    Connections {
        target: backend
        function onConnectedChanged() { if (backend.connected) agent.refresh(); }
    }

    Text {
        Layout.fillWidth: true
        text: "让 Agent 查询和操作这台机器的代理: 某个站点走哪条规则, 哪个出口节点, 节点活不活; 也能切节点, 临时全局, 看连接, 诊断。"
        color: Theme.mutedForeground
        font.pixelSize: Theme.fontSmall
        wrapMode: Text.Wrap
    }
    SettingRow {
        iconName: "plug"
        title: "MCP 地址"
        text: agent.available ? "" : (agent.error || "正在读取…")
        InfoTip {
            text: "MCP (streamable HTTP), 鉴权 Authorization: Bearer <本机令牌>, 只接受本机直连。"
                  + "\n工具: status, explain_route, list_groups, group_members, select, set_mode, test_delay, connections, diagnose"
                  + "\n用法见仓库 skills/hx-pxy/SKILL.md"
        }
        Text {
            text: agent.mcpUrl
            color: agent.available ? Theme.foreground : Theme.mutedForeground
            font.family: Theme.fontMono
            font.pixelSize: Theme.fontSmall
            elide: Text.ElideMiddle
            Layout.maximumWidth: 320
        }
        IconButton {
            iconName: "refresh-cw"
            tip: "重新读取"
            busy: agent.loading
            onClicked: agent.refresh()
        }
    }
    RowLayout {
        Layout.fillWidth: true
        spacing: Theme.space3
        Button {
            size: "sm"
            iconName: "copy"
            text: "复制 MCP 配置"
            enabled: agent.available
            onClicked: {
                const json = agent.configJson();
                card.copyError = json.length === 0 ? "读不到本机令牌文件 " + backend.settings.effectiveTokenFile : "";
                if (json.length > 0) backend.copyText(json, " MCP 配置 (含令牌, 别贴到公开的地方)");
            }
        }
        Button {
            size: "sm"
            kind: "secondary"
            iconName: "file-text"
            text: "复制给 Agent 的说明"
            enabled: agent.available
            onClicked: backend.copyText(agent.agentPrompt(), "给 Agent 的说明")
        }
        Item { Layout.fillWidth: true }
        Text {
            visible: agent.available
            text: card.copyError || card.ago(agent.lastCallAt)
            color: card.copyError ? Theme.destructive : Theme.textFaint
            font.pixelSize: Theme.fontCaption
        }
    }
}

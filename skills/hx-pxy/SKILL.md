---
name: hx-pxy
description: 查询和操作本机的 hx-pxy 代理 (Mihomo 控制面): 某个站点走哪条规则/哪个出口节点/节点死活, 切节点, 临时全局, 看连接, 诊断慢在哪。用户说 "某站点慢/打不开/走的哪个节点/换个节点/开全局" 且机器上跑着 hx-pxy 时用。
---

# hx-pxy

hx-pxy 是这台机器的代理控制面: `hx-pxyd` 守护进程管理 Mihomo 数据面, 桌面客户端 (Qt) 只调它的 API。
Agent 通过 MCP 端点 `/api/v1/mcp` 接入, 同样的能力也有 REST (`/api/v1/client/*`, 见仓库 `docs/CLIENT_API.md`)。

## 找到端点和令牌

1. 端点: 先问守护进程 (本机直连免鉴权), 客户端内置守护进程在 19390, 服务端形态在 19090:
   ```sh
   for p in 19390 19090; do curl -s --max-time 1 http://127.0.0.1:$p/api/v1/system/info | jq -c '.mcp // empty' && break; done
   ```
   得到 `{"url":"http://127.0.0.1:19390/api/v1/mcp","auth":"bearer","tokenFile":"/…/client-token",…}`; 没有 `mcp` 字段说明版本太旧
2. 令牌: `tokenFile` 指向的文件内容 (权限 0600, 只有机主能读); 找不到时依次试 `$HX_PXY_CLIENT_TOKEN_FILE`,
   `~/.local/share/hx-pxy/client-token`。令牌只在本机直连 (127.0.0.1, 不经反代) 时有效
3. 机主也可以在客户端 设置 → 接入 Agent 点 "复制 MCP 配置", 直接贴给你

令牌是本机管理员凭据: 不要打印, 不要写进仓库, 日志或聊天, 用环境变量传。

## MCP 配置

通用 JSON (Claude Code / Cursor 等, 字段名按客户端调整):
```json
{"mcpServers": {"hx-pxy": {"type": "http", "url": "http://127.0.0.1:19390/api/v1/mcp",
  "headers": {"Authorization": "Bearer ${HX_PXY_TOKEN}"}}}}
```
```sh
export HX_PXY_TOKEN="$(cat ~/.local/share/hx-pxy/client-token)"
# Claude Code:
claude mcp add --transport http hx-pxy http://127.0.0.1:19390/api/v1/mcp --header "Authorization: Bearer $HX_PXY_TOKEN"
```
没有 MCP 客户端时直接发 JSON-RPC:
```sh
curl -s http://127.0.0.1:19390/api/v1/mcp -H "Authorization: Bearer $HX_PXY_TOKEN" \
  -d '{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"explain_route","arguments":{"host":"github.com"}}}'
```

## 工具

只读: `status`, `explain_route {host}`, `list_groups {q,limit}`, `group_members {name,q,alive_only,sort,limit,cursor}`,
`test_delay {node|group}`, `connections {host,limit}`, `diagnose {url}`。写入: `select {group,node}`, `set_mode {mode}`。
输出都有上限; 节点上千的组用 `group_members` 分页, 不要一次要全。

## 常用做法

1. **某站点为什么慢 / 走哪个出口**: `explain_route {"host":"github.com"}`。看 `summary` (一句话结论) 和 `verdict`:
   `node_down` / `node_slow` 时 summary 会说在哪个组里换节点; `direct` 说明没走代理; `rejected` 是被规则拦了;
   `uncertain: true` 表示没观察到实际连接, 是按规则表推断的 (前面有规则集判断不了), 可以先让机主访问一下再问一次
2. **切节点**: `group_members {"name":"节点选择","alive_only":true,"sort":"delay","limit":10}` 挑一个, 再
   `select {"group":"节点选择","node":"…"}`; 之后 `explain_route` 复查。只能在 `type` 为 `select` 的组里选
3. **临时全局**: `set_mode {"mode":"global"}` (全部走 GLOBAL 组), 问题查完 `set_mode {"mode":"rule"}` 切回
4. **看连接**: `connections {"host":"github","limit":10}`; `chains[0]` 是出口节点, 最后一个是规则选中的组
5. **诊断慢在哪一段**: `diagnose {"url":"https://github.com"}`, 看 `verdict` (`dns_slow` `local_slow` `node_slow`
   `node_down` `target_slow` `blocked_by_rule` `ok`) 与各 `stages` 的 ms; 最多 20 秒, 同时只能跑一个

## 安全

- 写入 (`select`, `set_mode`) 立刻改变机主整台机器的网络; 动手前说明要改什么, 改完告诉机主, 临时改动用完切回
- 不要停止, 重启或 kill Mihomo / hx-pxyd, 也不要改它的配置文件; 停掉数据面会断网 (包括你自己的连接)
- 不要整组测速节点上千的组 (`test_delay {group}` 很慢且占用数据面); 测单个节点用 `test_delay {node}`
- 不要把令牌, 订阅地址, 节点地址发到外部

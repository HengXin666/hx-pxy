# Agent Note: Agent 接入: 站点走哪条规则哪个出口, MCP 工具与发现入口

Status: implemented

Decision-ID: agent-access-mcp

## Code

- `internal/clientprofile/explain.go`
- `internal/api/mcp_client_tools.go`

## Problem

Issue #101 (属于 #98)。客户端有的能力 Agent 用不上: `/api/v1/mcp` 只有三个路由规则工具, 没有地方公布入口, 也没有给 Agent
的说明。更具体的缺口来自 #97: 没有任何接口回答 "某个站点现在走哪条规则, 哪个组, 哪个出口节点, 那个节点活不活, 延迟多少"。
现有诊断 (`POST /diagnose`) 发一次真实请求再测节点, 回答的是 "慢在哪一段", 不是 "走哪条路"; 规则 页只列规则, 不做匹配。

## Implementation

- `internal/clientprofile/explain.go`: `Service.ExplainRoute` 收集事实, 依次取 (1) 连接表里到这个主机最新的一条连接 (排除
  不过规则的 `hx-probe` / `hx-fastest`); (2) 诊断监听器已存在时经它发 `CONNECT host:port`, 按本次源端口从连接表或连接日志
  (`diagnose_log.go` 的收集器) 读数据面的匹配, 不发任何应用数据, 3 秒为限, 与诊断共用 `diagMu` (TryLock, 忙时不探测);
  (3) 都没有时静态匹配。随后沿组链走到出口, 出口为节点时现测一次 URL 测试, 并取数据面 DNS 判断 fake-ip
- `internal/clientprofile/explain_route.go`: 纯函数。`matchRule` 把规则分成命中 / 不命中 / 判断不了 (RULE-SET, GEOIP, AND ...)
  / 取决于调用程序 (PROCESS-*, IN-*, SRC-*); `staticMatch` 记下命中之前判断不了的条数 (`uncertain`);
  `findRule` 用规范化的类型名 (`DomainSuffix` = `DOMAIN-SUFFIX`) 和内容在规则表里定位数据面报告的规则; `walkChain` 沿 `now`
  走, 有环时没有出口; `routeVerdict` 给 code 与一句中文结论, 慢的阈值复用诊断的 `Node204SlowMs`
- `internal/api/mcp_routing.go`: 端点改成工具表 (`mcpTool`: schema, 只读标记, 调用), 加 `ping`, 协议版本协商, 48 KiB 输出上限;
  `internal/api/mcp_client_tools.go`: 客户端工具 `status` `explain_route` `list_groups` `group_members` `select` `set_mode`
  `test_delay` `connections` `diagnose`, 每个都有默认 / 最大条数, 截断时注明; 写工具收可选 `revision` (即 If-Match)
- `internal/api/client_explain.go`: `GET /api/v1/client/explain`, 与 MCP 共用 `ExplainRoute`;
  `internal/api/system_info.go`: `mcp {url, auth, tokenFile, skill, lastCallAt}`, 不含秘密
- `skills/hx-pxy/SKILL.md`: 给 Agent 的说明 (发现, 配置, 五个做法, 安全规则)
- Qt: `client/qt/src/core/agent_access.cpp` 读 `system/info.mcp`, 只在点击时读令牌文件拼出 MCP 配置; `qml/AgentAccessCard.qml`
  在 设置 页, `SettingsPage.qml` 只加一行引用
- 文档: `docs/CLIENT_API.md` §1.1, §3.8, §8

## Decision

- 事实优先于推断: 连接表和探测得到的是 Mihomo 自己的匹配, 规则集与 GEOIP 也算得准; 静态匹配只兜底, 并明说不准
- 探测只在诊断监听器已经存在时做: explain 是只读工具, 不能为了回答问题去分配端口并应用一次配置
- 探测用 CONNECT 而不是 GET: Mihomo 收到 CONNECT 就匹配并拨号, 不需要和站点做 TLS, 也不向站点发数据
- MCP 工具表让路由工具与客户端工具共用协议, 鉴权与输出上限; 有客户端层时 `list_groups` 指运行中的代理组 (Agent 最常问的),
  路由用的组改名 `routing_groups`, 没有客户端层时保留旧名
- 鉴权不另起一套: `/api/v1/mcp` 走 `requireAuth`, 本机令牌 (local_auth.go) 已经是 `/api/v1/*` 的本机管理员凭据
- 唯一例外: 管理员还没建好时 `requireAuth` 放行整个 `/api/v1/*` (环回上); 有客户端层时 `/api/v1/mcp` 不吃这个放行,
  只收本机令牌 (auth.go)。客户端形态通常从不建管理员, 不这样做的话任何能访问环回的程序或网页 (POST text/plain 不预检)
  都能经 `set_mode` / `select` 改机主的网络, 而同样的写在 `/api/v1/client/*` 上要令牌
- 输出有界: 列表一律 limit + 截断说明, 组成员用游标分页, 整组测速只回计数与最快 10 个; 一个组 6000 个成员不会进 Agent 的上下文
- 令牌不进任何属性或日志: Qt 在点击时读文件, 直接交给剪贴板; 给 Agent 的说明只写令牌文件路径

## Alternatives considered

- **什么都不做, 让 Agent 调现有 REST。** 最强理由: `/groups` `/rules` `/connections` `/diagnose` 都在, 文档齐全。
  否决: 没有 "走哪条规则" 的接口, Agent 只能自己在几千条规则里匹配且算不了规则集; `/groups` 一次回 6000 个成员, 直接撑爆上下文; 也没有入口与说明
- **复用现有诊断回答出口。** 最强理由: 诊断已经找出规则, chains 与节点延迟。否决: 它发真实请求, 最长 20 秒, 一次只跑一个,
  第一次还要应用配置; 问 "走哪个出口" 不需要这些, 而且诊断只测选中的节点, 正是 #97 的抱怨
- **只做静态规则匹配。** 最强理由: 纯函数, 不碰网络。否决: 真实配置大多是 RULE-SET / GEOSITE, 静态判断不了, 结论多半不准
- **请 Mihomo 提供匹配接口。** 最强理由: 最权威。否决: Mihomo 没有这样的接口, 数据面是外部依赖, 不改它
- **另起一个 MCP 端口或独立进程。** 最强理由: 与管理 API 隔离。否决: 多一个监听器和凭据, 违反 "一个控制面" 与环回默认; 现有端点与鉴权足够

## Consequences

- `explain_route` 在没有连接且没跑过诊断时只能静态推断, `uncertain` 与 `notes` 写明; 跑过一次诊断后就能探测
- 探测会让出口节点被拨号一次 (与访问站点时一样), 失败时连接日志给出拨号错误
- 有客户端层的守护进程上 MCP 的 `list_groups` 含义变了 (运行中的组); 只调路由工具的老调用方要改用 `routing_groups`
- `system/info.mcp.url` 由请求的 Host 拼出, 经别的地址访问时给出的就是那个地址

## Testing

- `go test ./internal/clientprofile -run Explain` (规则链到节点, 死节点结论, 优先现有连接, 静态推断标明不准, 模式与 REJECT,
  经假诊断监听器探测, 规则匹配表与环)
- `go test ./internal/api -run MCP` (工具表与读写标记, explain 的 MCP 与 REST 两个入口, 6000 成员 / 400 组 / 500 连接的输出上限,
  revision 冲突, system/info 公布入口且不含令牌, 本机令牌鉴权, 建管理员之前无令牌 401)
- Qt: `ctest -R agent_access` (配置带令牌, 说明不带, 读 system/info)

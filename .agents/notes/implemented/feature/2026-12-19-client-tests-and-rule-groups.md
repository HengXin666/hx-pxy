# Agent Note: 客户端的真延迟, 优选, 网速测试走一个隐藏的测试入口; 规则表由后端折叠

Status: implemented

Decision-ID: client-tests-and-rule-groups

## Code

- `internal/api/client_probe_routes.go`
- `internal/clientprofile/probe.go`
- `internal/dataplane/mihomo/client_providers.go`

## Context

Partially superseded: Qt 客户端的整组测速与优选改为客户端逐节点流式发起, 见
[Qt 客户端的整组测速, 优选与真延迟改为客户端流式](2026-12-19-client-latency-streaming.md); 下文 `POST /groups/{name}/best` 仍保留。

## Problem

用户第二轮反馈: 客户端只有 Mihomo 的 URL 测试, 没有 Verge 那样的真延迟, 没有「优选」(一键选整组最快的节点),
也不能测某个节点的下载速度; 规则页是几百行的平表 (一个订阅里 bilibili 的 DIRECT 就有几百条), 真正要看的几条被淹没,
RULE-SET 只显示名字, 看不出里面有多少条, 也不能更新。

Mihomo 的 `/proxies/{name}/delay` 每次新建到节点的连接, 测出来的是握手加一次请求; 它的混合端口按规则走, 没有
「这一个请求走指定节点」的接口。控制面又不能直连节点替用户转发流量 (AGENTS.md §1)。

## Implementation

- `internal/clientprofile/probe.go` (测试入口, 真延迟, 优选)
- `internal/clientprofile/speedtest.go` (网速测试)
- `internal/clientprofile/rule_groups.go` (规则折叠, rule providers)
- `internal/dataplane/mihomo/compiler_client_probe.go` (编译时加 `hx-probe` 组与监听器)
- `internal/dataplane/mihomo/client_providers.go`
- `internal/api/client_probe_routes.go`
- `docs/CLIENT_API.md` §3.3 - §3.5

## Decision

- **测试入口**: 第一次真延迟或网速测试时挑一个空闲环回端口存进客户端设置 `ports.probe` 并重新应用; 之后每次编译都带一个
  隐藏的 select 组 `hx-probe` (`include-all` 加 DIRECT) 和同名 mixed 监听器 `127.0.0.1:<probe>`, 监听器的 `proxy` 直接
  指向该组, 不过规则。测试 = 在 `hx-probe` 上选中节点, 再经这个监听器发请求。用户的组, 规则与 GLOBAL 列表都看不到它;
  订阅里有同名组或监听器时编译失败 `name_conflict`, 端口与其他入站冲突时也失败。
- 同一时刻只有一个测试 (`probeMu.TryLock`, 忙时 409 `probe_busy`): 入口只有一个选择, 两个测试并发会互相改节点。
- **真延迟** (`POST /proxies/{name}/real-delay`): 经入口对同一地址发两次请求 (keep-alive), 第二次复用隧道的耗时为
  `delay`, 第一次为 `cold`。组名解析为它当前选中的节点。
- **优选** (`POST /groups/{name}/best`): 先用 Mihomo 的组测试 (快, 并发由 Mihomo 管), 再选最快的可用成员; 并列按成员顺序,
  结果稳定; 全部超时不改选择; 只对 select 组 (自动组选了也会被它自己覆盖)。
- **网速测试** (`GET /speedtest`, SSE): 经入口下载测试文件 (默认 Cloudflare 25 MB), 约 250 ms 一个 progress, 字节上限
  (默认 25 MB, 最多 200 MB), 时间上限 (默认 15 s, 最多 60 s) 与请求上下文 (关掉流即取消) 三重约束; 只丢弃数据, 不落盘。
- **规则折叠**放在后端 (`GET /rules/groups`): 纯函数, 有单测, Web 与 Qt 共用一份语义。默认 `segment` 把相邻且来源与策略
  相同的规则并成一段, 段序即匹配顺序 —— 折叠后从上往下读仍是从上往下匹配; 另有按来源, 策略, 类型。搜索在后端对全部规则做,
  只返回命中的行。RULE-SET 行带 provider 的 behavior 与条数, 段的 `coverage` 把它们计入。
- `GET /groups` 的 `type` 换算成配置写法 (`Selector` → `select` 等): 运行时写法让客户端把所有 select 组当成不可选,
  托盘菜单也是空的, 这是同一轮发现的契约偏差。

## Alternatives considered

- **什么都不做 / 复用现有: 只用 Mihomo 的 `/delay`, 规则页保持平表, 前端自己分组。** 最强理由: 没有新的编译产物,
  没有新端口, 前端分组也够用。否决: 真延迟与网速测试都需要「这一个请求走指定节点」, Mihomo 没有; 前端分组要每端各写一份,
  搜索还得先拉全表
- **每次测试临时加监听器再撤掉。** 最强理由: 平时没有多余端口。否决: 每次测试两次完整 apply (Mihomo 重载, 连接抖动),
  比一个常驻的环回端口代价大得多
- **在 GLOBAL 上切换节点后经混合端口测。** 最强理由: 不加任何东西。否决: 只在全局模式下成立, 而且会把用户的流量一起切走
- **控制面自己直连节点 (实现协议或 TCP 握手 ping)。** 最强理由: 不依赖数据面。否决: AGENTS.md §1 禁止控制面实现代理协议;
  TUN 开着时 TCP 握手被本机 TUN 栈先应答, 测出来接近 0, 没有意义
- **优选在前端做 (测完再 PUT)。** 最强理由: 后端少一个接口。否决: 两步之间别的前端可能已改了选择, 后端一次完成更一致,
  Web 与 Qt 也不用各写一遍

## Consequences

- 用过一次测试后, 本机多一个只监听 127.0.0.1 的 mixed 端口; 它不过规则, 但只有本机进程能连
- 测试期间 `hx-probe` 的选择会变, 这不影响任何用户可见的组
- provider 的内容 (每条域名) Mihomo 不提供, 只显示条数, behavior 与更新时间; inline provider 的 payload 暂未展示

## Testing

`go test ./internal/clientprofile ./internal/api ./internal/dataplane/mihomo`: 规则折叠 (段序, 按策略并搜索, RULE-SET 覆盖数,
非法 by), provider 列表与更新; 真延迟经假代理发两次请求并解析组; 网速测试的字节上限, 读完, 非法地址, 取消; 测试互斥;
优选选最快可用, 拒绝 url-test 组, 全部超时不改; 编译只在端口设置后加入口, 端口冲突与重名失败; 组类型换算。
另在容器里用真 Mihomo v1.19.29 跑了 client 形态的 hx-pxyd: `/rules/groups`, `/rule-providers`, 真延迟 (DIRECT 与死节点),
优选 (选中 DIRECT), 网速测试 (Cloudflare 25 MB, size_cap) 均按契约返回。

## Related

- [Qt 客户端的整组测速, 优选与真延迟改为客户端流式](2026-12-19-client-latency-streaming.md) — 替代了下文「优选在前端做」
  被否决的那条: 客户端用「开始与结束时选择未变」换来进度与取消

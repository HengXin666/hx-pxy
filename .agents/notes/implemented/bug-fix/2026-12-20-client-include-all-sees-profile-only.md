# Agent Note: 客户端层合并时, profile 组的 include-all 只看 profile 自己的节点, 不看 hx-pxy 的服务端节点

Status: implemented

Decision-ID: client-include-all-sees-profile-only

## Code

- `internal/dataplane/mihomo/compiler_client_include_all.go`

## Problem

issue #20 (客户端与服务端合一) 之后, 桌面只跑一个 server 形态 hx-pxyd (`HX_PXY_CLIENT_LAYER=1`, 127.0.0.1:19090),
订阅 profile 合并进服务端自己的 Mihomo 文档 (`compiler_client.go mergeClientDocument`). 服务端文档里有约 8100 个 `hx-node-<hex>`
节点 (加 IOA-VM 等). 用户机器上实测: 用 `include-all: true` 的 profile 组 (如负载均衡 `🔁 非港轮询`) 收进了合并文档的全部约 8150 个节点,
用户流量被均衡到服务端节点上. 纯 client 形态 (19390) 的文档只有 profile 的节点, 从没出过这个问题.
隐藏的 `hx-fastest` (自更新与规则集下载的最快节点组, 同样 `include-all`) 也会每 10 分钟测 8000 多个服务端节点并可能选中其中之一.

## Decision

- 合并时改写 profile 的每个代理组 (`limitIncludeAll`): `include-all` 拆成 `include-all-providers: true` (profile 的 proxy-provider 照旧进来),
  去掉 `include-all-proxies`, 把 Mihomo 本会加进来的节点名显式追加在组自己的 `proxies` 之后, 节点范围只有 profile 的内联 `proxies`.
- 精确照搬 Mihomo (v1.19.35, `adapter/outboundgroup/parser.go ParseProxyGroup`, `groupbase.go GetProxies`, `config/config.go`):
  AllProxies 按名字字节序排序 (`slices.Sort`); `filter` 按 '`' 切开, 每段是 regexp2 (`regexp2.None`) 模式; 外层按排序遍历节点, 内层遍历模式,
  一个节点匹配几段就加几次 (Mihomo 不去重, 这里也不去重); 结果为空且没有 `use` (含 include-all-providers 带来的 provider) 时取
  `empty-fallback` (默认 `COMPATIBLE`). `exclude-filter`, `exclude-type` 留在组上: Mihomo 在运行时对全部成员 (含显式 `proxies`) 应用它们,
  结果相同; `filter` 也留在组上, 它运行时只过滤 provider, 从不过滤组自己的 compatible provider. profile 的原始 map 不被修改.
- 总是改写, 不只在合并文档有服务端节点时改写: 纯 client 文档里只有 profile 节点, 改写前后 Mihomo 得到的成员完全一样 (见 Testing 的实测), 少一个分支.
- `hx-fastest` 用同一个函数限制到 profile 的节点与 provider: 它的用途就是"订阅里最快的节点".
- `hx-probe` (测试入口) 不限制: 它是 select 组, 只承载用户点名的测试请求, 不做健康检查也不分流; 用户在 GLOBAL 等处看得到的任何节点都应可测.
- 依赖 `github.com/dlclark/regexp2` 从 indirect (goja 引入) 升为 direct, 不新增模块: Go `regexp` (RE2) 不支持订阅常用的 `(?!...)` 等环视,
  用同一个引擎才能保证与 Mihomo 匹配一致. 版本沿用 go.sum 里的 v1.11.4 (Mihomo 用 v1.12.0), 不为此动 goja 的依赖.

## Alternatives considered

- **什么都不做: 让用户的 profile 不用 include-all.** 最强理由: 零改动. 否决: 机场订阅普遍用 include-all, 用户不改也不该改; 流量走错节点是正确性问题.
- **把服务端节点放到 proxy-provider 里, 让 include-all-proxies 看不到它们.** 最强理由: 不用改写用户的组. 否决: include-all 同时带 include-all-providers, 照样收进来; 还要重做整个服务端编译.
- **只在合并文档有服务端节点时改写.** 最强理由: 纯 client 输出逐字不变. 否决: 运行时结果本来就一样, 多一个分支和一种输出形态.
- **用 Go regexp 或自己做 exclude-filter / exclude-type.** 否决: RE2 不支持环视; exclude-* 本来就由 Mihomo 在运行时作用于全部成员, 再做一遍只会多一份类型名映射 (yaml `ss` ↔ 运行时 `Shadowsocks`) 出错的机会.
- **按 profile 顺序并去重 (最初的设计).** 否决: Mihomo 按名字排序且不去重, 改写后的组就和纯 client 形态不一样了.

## Consequences

- 合并文档里 profile 组的 YAML 变成显式节点列表加 `include-all-providers`; Mihomo 运行时成员与纯 client 形态一致, 服务端节点只出现在 hx-pxy 自己的组和 GLOBAL 里.
- 非法的 `filter` 现在在编译时报错 (组名加模式); 以前是 Mihomo 加载时 `MustCompile` panic.
- 客户端 0.3.11.

## Testing

- `go test ./internal/dataplane/mihomo -run IncludeAll`: 合并文档含 `hx-node-*` 时各 profile 组 (无 filter, 多段 filter 的顺序与重复, 环视, `(?i)`, 空结果的 COMPATIBLE 与 empty-fallback,
  include-all-proxies 不带 provider, exclude-filter / exclude-type 保留) 与 `hx-fastest` 只含 profile 节点; 纯 client 文档得到同样列表; profile map 不被改; 非法 filter 报错.
  PATH 上有 `mihomo` 时两份文档都过 `mihomo -t`.
- 2026-12-20 实测 (Mihomo v1.19.35 linux-arm64, 一次性脚本未入库): 原始 profile, 改写后的纯 client 文档, 改写后的合并文档三者 `/proxies` 中每个 profile 组的 `all` 完全一致 (含 file provider 节点);
  未修复的合并文档里 `🔁 非港轮询` 等组含 `hx-node-*`.

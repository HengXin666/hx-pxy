# Agent Note: Mihomo 自己测速的组默认最多带 200 个订阅节点, 成员按 Retain 保持稳定

Status: implemented

Decision-ID: bounded-mihomo-health-checks

## Code

- `internal/dataplane/mihomo/compiler_health_bound.go`

## Problem

2026-12-28 00:58 机主机器 (0.3.15) 的 mihomo.log 每秒 5 到 20 条
`hx-node-… failed to get the second response from http://cp.cloudflare.com/generate_204`, 两分钟里 616 个不同节点.
active.yaml 有 6595 个 proxy, 17 个组; url/interval 组共 3958 个成员, 其中 `proxyscrape-pool`
(load-balance) 2199 个, `nm-datacenter` (url-test) 1445 个, 全是不设 limit 的订阅池.
Mihomo v1.19.29 `adapter/provider/healthcheck.go`: 每个带 url 的组在每次加载配置时立刻测一遍全部成员
(`process` 开头的 `go hc.check()`, 不看 lazy), 之后每个 interval 在被用过时再测一遍; 每遍 10 个并发
(`b.SetLimit(10)`), 每个默认 5 s 超时, `unified-delay` 下一个成员发两次 HEAD. 2199 个大多已死的免费代理一遍要
2199 / 10 × 5 s ≈ 18 分钟, 比 300 s 的 interval 长得多, 所以只要池子有流量 Mihomo 就一刻不停地测, 每次 Apply 再从头来一遍.

## Decision

- 编译时, url-test / fallback / 全部 load-balance 组的订阅成员在 spec 没写 `limit` 时按 `limit: 200` 解析, 并在 spec
  没写 `retain` 时带上 `retain {margin: 50, min_dwell_seconds: 1800}`: 先按原来的排序 (默认延迟) 取最好的 200 个,
  之后新节点要比被替换的成员快 50 ms 且对方已在位 30 分钟才换上, 探测抖动不会改写配置, 不会多触发重载.
- 显式 `node_ids`, `group_ids`, `include_direct` 不受限; 写了 `limit` 的组照用户的值; select 组 (Mihomo 不测) 不受限.
- 文档里的 proxy 列表不变: 节点质量检查 (`node.Service.CheckDue`) 经 `/proxies/<name>/delay` 测每个节点, 池外节点仍要在里面.

## Alternatives considered

- **什么都不做.** 最强理由: 用户可以自己给组设 limit. 否决: 默认值让每个大池子都把 Mihomo 测满, 机主并不知道要设.
- **复用现有: 只靠 `lazy: true`.** 最强理由: 已经在发. 否决: lazy 只跳过没人用的周期, 加载配置时那一遍照测,
  有流量的池子每个周期全测.
- **给 Mihomo 打补丁, 让 lazy 也跳过加载时那一遍, 或限并发.** 最强理由: 不改成员. 否决: 服务端用上游二进制,
  补丁只管客户端; 有流量的大池子仍然全测.
- **只发组里用到的节点, 缩小 proxy 列表.** 最强理由: 配置和内存都小. 否决: 节点质量检查与组的延迟排序靠
  Mihomo 测池外节点, 去掉它们要先把质量检查搬到别的探测器, 是另一项改动.
- **按延迟取前 200 但不带 Retain.** 最强理由: 更简单. 否决: 每轮质量检查都会改变前 200 名, 改写配置, 每次重载又触发一整遍测速.

## Consequences

- 一个 2000 节点的 load-balance 池只在最快的 200 个之间分流; 要更多就在组上写 `limit`.
- 节点从未测过延迟时排在最后, 新池子先按订阅顺序取 200 个, 质量检查跑过之后才换成最快的.
- 每个这样的组一遍测速最坏 200 / 10 × 5 s = 100 s, 小于默认 300 s 的 interval.

## Testing

`go test ./internal/dataplane/mihomo/ -run 'TestMihomoTestedGroupsCarryAtMostTheCapOfFastestNodes|TestCapLeavesSelectGroupsAndExplicitLimitsAlone'`.

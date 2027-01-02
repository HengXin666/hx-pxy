# Agent Note: 死节点清理先出只读演练报告

Status: implemented

Decision-ID: node-dead-cleanup

## Code

- `internal/node/cleanup.go`
- `internal/api/nodes_cleanup.go`
- `internal/proxygroup/node_references.go`

## Problem

Issue #254。节点只有 candidate / disabled / retired 等生命周期, 没有删除, 也没有 "死了多久" 的判据; 死节点一直占着组成员与探测预算。
直接删行没用: 订阅刷新按指纹又把它带回来; 被组在 `node_ids` 里点名的节点删了, 组就少了成员。机主要先看到 "会删哪些, 为什么", 再决定。

## Implementation

- `internal/node/cleanup.go`: `Service.CleanupPlan` 分页读节点 (每页 1000, 最多 20 页, 超出置 `truncated`), `classifyDead` 纯函数判死:
  disabled 不列; retired 且 `retired_at` 早于 `DeadFor` 列 `retired`; 其余连续失败 ≥ `MinFailures` 且 `first_seen_at` 早于 `DeadFor` 列 `probe_failed`;
  再批量补活动来源与引用 (`ReferenceLister`), 被引用的 `action` = `skip_referenced`。默认 5 次, 72h; 越界返回 `ErrInvalidCleanup` (API 422)
- `internal/proxygroup/node_references.go`: `Service.NodeReferences` 读全部组的 `SourceSpec.NodeIDs`, 反查节点 → 组 id; `cmd/hx-pxyd/main.go` 启动时 `SetReferenceLister`
- `internal/api/nodes_cleanup.go`: `GET /api/v1/nodes/cleanup-plan?min_failures=&dead_for=`, 只读; 文档 `docs/SUBSCRIPTIONS.md`

## Decision

- 先只做只读演练, 不带 plan_id: 执行 (墓碑, 源头删除) 需要另外的数据与确认流程, 在 #254 后续切片里加, 届时演练结果加 plan_id 与过期
- 判死用现有的连续失败计数与首次出现时间, 不新增 "最后成功时间" 列: 连续失败已随退避拉长间隔, 再加首次出现的宽限期, 新节点不会刚进来就被判死
- disabled 不列: 那是管理员留着的选择, 清理不替他做第二次决定
- 组引用由 proxygroup 自己反查再注入 node 服务, node 包不解析组的 SourceSpec

## Alternatives considered

- **什么都不做, 继续靠 retired / disabled。** 最强理由: 不加代码, 死节点已不进编译配置。否决: 它们仍在库里, 列表, 探测与组成员里占位, 机主问的正是能不能清掉
- **复用现有: 前端按节点列表的 `consecutive_probe_failures` 自己筛。** 最强理由: 不加接口。否决: 前端拿不到组引用, 页数多时要全量拉取, 判据会在 Web 与 Qt 各写一遍
- **直接做删除接口。** 最强理由: 一步到位。否决: 没有墓碑时订阅刷新会让节点复活, 没有演练时误删被组引用的节点; 先把判据与报告定下来
- **新增 last_success_at 列判死。** 最强理由: 判据更精确。否决: 要迁移与写路径改动, 首个切片只读, 连续失败加宽限期已够区分

## Consequences

- 报告是快照: 两次请求之间探测可能改变结果; 执行切片要以 plan_id 锁定条目
- 超过 20000 个节点的库一次只看到前 20000 个 (`truncated`)
- 来源是否支持源头删除 (CF Worker, 住宅) 尚未标出, 随执行切片加

## Testing

- `go test ./internal/node -run 'ClassifyDead|NormalizeCleanupCriteria|CleanupPlan'`
- `go test ./internal/proxygroup -run NodeReferences`
- `go test ./internal/api -run NodeCleanupPlan`

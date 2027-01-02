# Agent Note: 死节点清理: 只读演练, 带 plan_id 的确认执行, 墓碑与源头删除

Status: implemented

Decision-ID: node-dead-cleanup

## Code

- `internal/node/cleanup.go`
- `internal/api/nodes_cleanup.go`
- `internal/proxygroup/node_references.go`
- `internal/store/node_tombstones.go`
- `internal/residential/cleanup_source.go`
- `internal/fleet/cleanup.go`
- `cmd/hx-pxyd/cleanup_sources.go`

## Problem

Issue #254。节点只有 candidate / disabled / retired 等生命周期, 没有删除, 也没有 "死了多久" 的判据; 死节点一直占着组成员与探测预算。
直接删行没用: 订阅刷新按指纹又把它带回来; 被组在 `node_ids` 里点名或被 Listener 绑定的节点删了, 组少成员, Listener 失去出口。
机主要先看到 "会删哪些, 为什么", 再确认; 从已接入服务 (住宅 HX-CF-WsPxy, fleet CF Worker) 导入的死节点希望能在源头一起删。

## Implementation

- 判死 (`internal/node/cleanup.go`): `Service.CleanupPlan` 分页读节点 (每页 1000, 最多 20 页, 超出置 `truncated`), `classifyDead` 纯函数:
  disabled 不列; retired 且 `retired_at` 早于 `DeadFor` 列 `retired`; 其余连续失败 ≥ `MinFailures` 且 `first_seen_at` 早于 `DeadFor` 列 `probe_failed`。
  `attachCleanupContext` 批量补来源, 组引用 (`ReferenceLister`), Listener 引用与用量账本最后流量 (`NodeCleanupFacts`), 来源类别 (`SourceResolver.DescribeSource`, 每个 origin 一次);
  被引用 `skip_referenced`, 近 7 天有流量 `skip_recent_traffic`
- 执行 (`internal/node/cleanup_confirm.go`): `CreateCleanupPlan` 把报告存内存 (`cp-` 随机 id, 10 分钟, 最多 8 个); `ConfirmCleanup` 校验请求后才消耗计划 (只能确认一次),
  逐条复核 (判死, 引用, 流量), 先做勾选的源头删除 (并发 4, 每个 20s, 总 90s, 同一 Worker 合并一次), 再逐条 `TombstoneNode`; 源头失败不挡本地删除
- 墓碑 (`internal/store/node_tombstones.go`, 迁移 52 `node_tombstones`): 一个事务存节点行 (加密配置, origin, 活动快照关联) 再删节点, 有 Listener 绑定则拒绝;
  `upsertSnapshotNode` 遇墓碑指纹跳过; `RestoreNodeTombstone` 以原 id 恢复为 candidate 并恢复仍活动的关联, 指纹已被来源重建时只删墓碑
- 源头 (`cmd/hx-pxyd/cleanup_sources.go` 接线): 订阅不可删; 住宅按渠道主供应商的轮换方式: `hx-cf-wspxy` → `residential.DestroyNodeSession` 销毁该节点的会话;
  `cf-worker` 且 fleet 有对应 Worker → `fleet.DeleteProviderWorker` (`DeleteWorker` + 停用供应商 + 删 fleet 记录, 与判封同一套收尾, 维护轮进行中则 `TryLock` 失败直接报错不排队); 其余不可删
- 接口 (`internal/api/nodes_cleanup.go`): `GET|POST /api/v1/nodes/cleanup-plan`, `POST /api/v1/nodes/cleanup/{planId}/confirm`, `GET /api/v1/nodes/tombstones`,
  `POST /api/v1/nodes/tombstones/{nodeId}/restore`; 文档 `docs/SUBSCRIPTIONS.md`, `docs/CLIENT_API.md` §3.3.2

## Decision

- 两步: 演练 / 计划只读, 执行必须带 `plan_id` 与 `confirm: true`; 计划 10 分钟过期 (409), 与 NETWORK_OPERATIONS 的计划确认一致; 计划放内存, 重启失效即可, 不为它加表
- 确认时复核而不是信任计划: 两次请求之间探测可能恢复节点, 组可能开始引用它
- 真删行 + 墓碑, 不新增生命周期状态: `lifecycle_state` 有 CHECK 约束, 加状态要重建 nodes 表; 删行后节点自动离开列表, 探测与组成员; 墓碑保留撤销所需的一切
- 被引用的只跳过, 不自动改派: 改派等于替机主改组, 先让他在组里处理
- 源头删除逐条勾选且只在集成真有删除能力时可勾; 删 Worker 会带走该渠道全部节点, detail 写明
- 判死沿用连续失败计数与首次出现时间, 不新增 "最后成功时间" 列; disabled 不列, 那是管理员留着的选择

## Alternatives considered

- **什么都不做, 继续靠 retired / disabled。** 最强理由: 不加代码, 死节点已不进编译配置。否决: 它们仍在库里, 列表, 探测与组成员里占位, 机主问的正是能不能清掉
- **复用现有: 把清理实现成 disable。** 最强理由: 无迁移, 订阅刷新本就保留 disabled, 撤销就是 enable。否决: 节点仍在列表与库里, 与管理员手动停用混在一起, 机主要的是删掉
- **加 `deleted` 生命周期状态 (软删)。** 最强理由: 不丢质量记录。否决: 要重建带 CHECK 的 nodes 表, 每个读节点的查询都要排除它; 墓碑表同样可撤销
- **计划存 SQLite。** 最强理由: 重启后还能确认。否决: 计划 10 分钟就过期, 重启后重新出计划代价很小
- **确认时自动把引用改派到同组别的节点。** 最强理由: 一步清完。否决: 替机主改组, 且 "同组好节点" 正是智能选配 (#254 第四刀) 的事

## Consequences

- 删除会连带删掉节点的质量记录, 出口画像与流量统计 (外键 / 触发器); 撤销恢复节点但不恢复这些历史
- 住宅节点的生命周期归住宅服务: 会话还在时可能以同一指纹重建, 所以住宅节点应配合源头删除; 墓碑只挡订阅刷新
- 墓碑不自动清理, 数量等于被清掉的节点数
- 超过 20000 个节点的库一次只看到前 20000 个 (`truncated`); 一次确认最多 1000 条
- fleet CF Worker 的删除没有单元测试 (要真的 Cloudflare API); 编排与结果回报由 node 包的假集成覆盖

## Testing

- `go test ./internal/node -run 'ClassifyDead|NormalizeCleanupCriteria|CleanupPlan|ConfirmCleanup'`
- `go test ./internal/store -run 'NodeTombstone|PendingMigrationSnapshotsFirst'`
- `go test ./internal/proxygroup -run NodeReferences`
- `go test ./internal/api -run NodeCleanup`

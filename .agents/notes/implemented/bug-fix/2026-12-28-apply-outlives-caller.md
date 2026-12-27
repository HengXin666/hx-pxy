# Agent Note: 配置生效是调用方中途不能打断的事务, 回滚有自己的上下文

Status: implemented

Decision-ID: apply-outlives-caller

## Code

- `internal/clientprofile/service.go`
- `internal/dataplane/mihomo/manager.go`

## Problem

2026-12-28 00:49 机主在 GUI 概览点了模式 (PUT /api/v1/client/mode global, 日志 duration 16502 ms).
hx-pxyd 先把 mode=global 写进库, 再让 Mihomo 重载 1.4 MB 的配置; Mihomo 当时 65% 到 120% CPU, 重载超过 15 秒,
GUI 的 15 秒超时断开请求, 请求的 context 随之取消. 取消一路传下去: 数据面的回滚里 `stopLocked(ctx)` 立刻
SIGKILL Mihomo ("Mihomo stop timed out; sending SIGKILL" reason=context), 客户端层的 revert 用同一个已取消的
context 写库失败 ("revert client change failed ... context canceled"), re-apply 也失败. 库里留下 mode=global,
之后每一次 Apply (看护重启, 节点维护, 其他改动) 都把 `mode: global` 编进 active.yaml, 断网. GUI 只看到
"无法连接 hx-pxyd (Operation canceled)", 模式按钮随状态显示成 全局, 像是切换成功.

## Decision

- `clientprofile.Service.commit`: 写库之后的 apply, revert, re-apply 跑在 `context.WithoutCancel` 的上下文上,
  apply 限 60 秒; 失败后的 `undo` 另起 30 秒的上下文, 不和失败的 apply 共用预算. undo 失败时返回的错误写明
  库与数据面可能不一致, 不再只记一条日志就当没事. 模式只有 SetMode 会改, revert 写回的是改动前读出的整份设置.
- `mihomo.Manager`: 校验通过之前 (编译, `mihomo -t`) 仍跟随调用方的取消, 那时什么都没改; 校验通过之后
  (发布 active.yaml, 重载或重启, 失败回滚), idle 文档的停止, 以及失败后的 last-known-good 拉起, 都不再跟随
  调用方的取消. 各步骤原有的超时 (重载 8 秒, 等就绪 8 秒, 停止 5 秒) 照旧限制时长.
- GUI `ApiClient::send` (所有写请求) 的超时从 15 秒放到 95 秒, 等到守护进程的真实结果
  (`apply failed, previous settings restored: ...`), 读请求仍是 15 秒.

## Alternatives considered

- **什么都不做.** 最强理由: Mihomo 不忙时重载远低于 15 秒. 否决: 忙的时候正是用户最需要它可靠的时候, 一次断开就把错误模式永久写进库.
- **复用现有: 只把 GUI 超时调大.** 最强理由: 一行改动, 正好避开这次的触发. 否决: 任何调用方 (MCP, 脚本, 网络抖动) 断开都会再来一遍; 根因是事务跟着请求取消.
- **整个 Apply 不跟随取消.** 最强理由: 改一处覆盖所有路径. 否决: 校验前中止是安全的, 现有 R15 用例要求校验阶段尊重调用方期限, 没必要放弃.
- **先 apply 再写库.** 最强理由: 失败时库天然没变. 否决: 数据面从库编译文档 (`ClientDocument`), 先写库是现有契约, 改它牵动所有服务端调用方.

## Consequences

- 写请求断开后守护进程仍会把这次改动做完或回滚完; GUI 等待最长 95 秒.
- 数据面一旦开始发布就会做完, 调用方的取消只在校验前有效.

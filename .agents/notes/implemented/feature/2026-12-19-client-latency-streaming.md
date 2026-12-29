# Agent Note: Qt 客户端的整组测速, 优选与真延迟流式出结果, 到一个显示一个; URL 测速由守护进程批量跑

Status: implemented

Decision-ID: client-latency-streaming

## Code

- `client/qt/src/core/backend_latency.cpp`
- `internal/clientprofile/delay_batch.go`
- `internal/api/client_delay_batch.go`

## Context

Partially supersedes the 优选 part of
[客户端的真延迟, 优选, 网速测试走一个隐藏的测试入口](2026-12-19-client-tests-and-rule-groups.md):
`POST /groups/{name}/best` 仍保留 (Web 与脚本可用), 但 Qt 客户端不再调用它。

## Problem

用户原话 (0.2.1 反馈): 点「测速」或「优选」后整组卡片一起转圈, 要等最慢的节点超时 (默认 5 s, 真延迟一组几十个节点要
一分多钟) 才一次性出结果, 中途看不到进度也停不下来。Mihomo 的组测试 (`/group/{name}/delay`) 与后端的
`POST /groups/{name}/best` 都是「全部测完才返回」的一个请求, 客户端没办法边测边显示。

## Implementation

- `internal/clientprofile/delay_batch.go` (`ProxyDelays`: 共享 64 个 worker, 断开即取消, 结束推一次 groups)
- `internal/api/client_delay_batch.go` (`POST /proxies/delay`: NDJSON, 最后一行 done 或 error)
- `internal/api/system_info.go` (能力 `client.delay-batch`)

- `client/qt/src/core/latency_run.h`, `client/qt/src/core/latency_run.cpp` (`LatencyRun`: 并发上限, 逐个结果, 取消)
- `client/qt/src/core/backend_latency.cpp` (`Backend::startRun`: 整组测速, 优选, 真延迟)
- `client/qt/src/models/group_model.cpp` (`setProgress`, `testableMembers`)
- `client/qt/qml/GroupCard.qml` (进度 `n/m`, 测试中点按钮停止)
- `client/qt/tests/test_client021.cpp`

## Decision

- **URL 测速 (整组测速, 优选) 是一个流式批量请求** (#155): 守护进程声明 `client.delay-batch` 时, 客户端把全部成员放进一次
  `POST /proxies/delay`, 守护进程用 64 个 worker (所有批次共享) 跑, 一行一个结果; 停止即断开请求, 守护进程随之取消。
  整批只推一次 groups。下面的逐节点方式只留给真延迟和旧守护进程。
  起因是 GLOBAL 组 6739 个节点: 客户端名义并发 8, 但 Qt 对守护进程最多 6 条连接, 其中 3 条被事件流占住, 实测平均在途
  3.37, 1.09 个/s, 测完要约 103 min; 每个结果还各触发一次 groups 推送, 守护进程 CPU 吃满一核。

- 整组测试由客户端拆成每个成员一个请求: URL 测试 `POST /proxies/{name}/delay`, 真延迟 `POST /proxies/{name}/real-delay`;
  每个结果到达就更新对应卡片, 组头显示 `已测/总数`, 测试中再点测速按钮即停止 (提示「点击停止」), 取消立即清空队列并忽略迟到的结果。
- 并发上限: URL 测试 8 个 (`kLatencyConcurrency`), 真延迟 1 个 —— 守护进程只有一个测试入口, 并发会 409 `probe_busy`。
  同一时刻只允许一个真延迟整组测试。守护进程断开, 数据面未运行或 (真延迟) 入口被别的前端占用时整轮停止, 只提示一次。
- **优选 = 流式 URL 测试 + `PUT /groups/{name}`**: 测完取最快的可用成员 (并列取成员顺序在前的, 与后端 `best` 相同),
  只有当该组的当前选择自测试开始后未被改动时才切换; 被改过则提示「测试期间被改动, 未优选」, 全部超时则不改。
  这替代了旧决策「优选一次请求在后端完成以保证一致」的理由: 用「开始时的选择 == 结束时的选择」这个比较换来了进度与取消。

## Alternatives considered

- **什么都不做 / 复用现有: 继续调 Mihomo 组测试与 `POST /groups/{name}/best`, 只加一个不确定进度条。** 最强理由: 后端
  一致性最好, 客户端最简单。否决: 用户要的正是逐个看到结果和能停下; 一个请求做不到。
- **什么都不做 / 复用现有: 只把 `kLatencyConcurrency` 调大, 或给事件流另开一个 `QNetworkAccessManager`。** 最强理由: 改动
  最小。否决: Qt 每主机 6 条连接是硬上限, 腾出事件流也只到 6 个在途 (约 1.5 个/s, 6739 个要 70 min 以上), 每个结果一次
  HTTP 往返加一次 groups 推送的开销不变。
- **改用 Mihomo 的组测试 `/group/{name}/delay`。** 最强理由: 一个请求, Mihomo 自己并发。否决: 全部测完才返回, 没有进度
  也停不下, 正是本决策要解决的; 且对 6739 个成员不设并发上限。
- **后端流式批量接口 (本决策采用)。** 早先因「单节点接口已够用」否决; 前提是一组十几到几十个节点, 对 GLOBAL 不成立。
- **客户端不限并发, 一次发出全部请求。** 最强理由: 最快。否决: 几十个并发握手会挤占用户正在用的连接, Mihomo 自己的组测试
  也有并发上限; 8 个对一组十几到几十个节点已足够快。

## Consequences

- 新守护进程上一次整组 URL 测试是一个 HTTP 请求; 旧守护进程上仍是 N 个请求, 日志里逐个记录。
- 批量模式下组里尚未出结果的节点都显示测试中 (排队也算), 不再只有在途的几个。
- 预期 (推断, 按实测的延迟分布): 64 / 3.9 s 约 16 个/s, 6739 个约 7 min。
- 优选在测试与切换之间有一个很小的窗口: 比较与 PUT 之间别的前端改了选择, 仍会被覆盖 (与手动选择的竞争相同)。
- 后端的 `POST /groups/{name}/best` 不再被 Qt 使用, 保留给 Web 与脚本。

## Testing

`internal/clientprofile/delay_batch_test.go`: 在途不超过 64 且确实并发, 多个批次共享上限, 调用方断开后停止并归还名额,
数据面挂掉即停, 名单校验。`internal/api/client_delay_batch_test.go`: 一行一个结果, 去重, 最后一行 done, 空名单 400。
`client/qt/tests/test_client021.cpp`: 批量模式一个请求, 重复和未请求的行被忽略, 由流决定结束, 被截断是 fatal, 取消后迟到的行被忽略。

`client/qt/tests/test_client021.cpp`: `LatencyRun` 的并发上限 (同时在途不超过 cap), 结果逐个到达, 取消后迟到结果被忽略,
fatal 停止整轮, 隐藏组与测试中的转圈节点。优选的「选最快, 选择被改动时不切换」目前只在 mock 上手动核对, 尚无单测。
另用 mock (`go run ./client/qt/mock`) 截图核对进度与按钮状态。

## Related

- [客户端的真延迟, 优选, 网速测试走一个隐藏的测试入口](2026-12-19-client-tests-and-rule-groups.md) — 真延迟入口与 `probe_busy`
  互斥的来源; 其中「优选在后端一次完成」的部分由本决策部分替代
- [Qt 桌面客户端](2026-12-19-qt-desktop-client.md)
- `docs/CLIENT_API.md` §3.3 - §3.4

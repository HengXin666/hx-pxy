# Agent Note: Qt 客户端的整组测速, 优选与真延迟改为客户端逐节点流式发起, 结果到一个显示一个

Status: implemented

Decision-ID: client-latency-streaming

## Code

- `client/qt/src/core/backend_latency.cpp`

## Context

Partially supersedes the 优选 part of
[客户端的真延迟, 优选, 网速测试走一个隐藏的测试入口](2026-12-19-client-tests-and-rule-groups.md):
`POST /groups/{name}/best` 仍保留 (Web 与脚本可用), 但 Qt 客户端不再调用它。

## Problem

用户原话 (0.2.1 反馈): 点「测速」或「优选」后整组卡片一起转圈, 要等最慢的节点超时 (默认 5 s, 真延迟一组几十个节点要
一分多钟) 才一次性出结果, 中途看不到进度也停不下来。Mihomo 的组测试 (`/group/{name}/delay`) 与后端的
`POST /groups/{name}/best` 都是「全部测完才返回」的一个请求, 客户端没办法边测边显示。

## Implementation

- `client/qt/src/core/latency_run.h`, `client/qt/src/core/latency_run.cpp` (`LatencyRun`: 并发上限, 逐个结果, 取消)
- `client/qt/src/core/backend_latency.cpp` (`Backend::startRun`: 整组测速, 优选, 真延迟)
- `client/qt/src/models/group_model.cpp` (`setProgress`, `testableMembers`)
- `client/qt/qml/GroupCard.qml` (进度 `n/m`, 测试中点按钮停止)
- `client/qt/tests/test_client021.cpp`

## Decision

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
- **后端新增 SSE 流式测速接口 (像 `/speedtest`)。** 最强理由: Web 也能直接复用, 并发上限集中在一处。否决: 要新契约,
  新的取消与互斥语义, 而现有的单节点接口已够用; 客户端 100 行就能做完。以后 Web 需要时再把同样的语义搬到后端。
- **客户端不限并发, 一次发出全部请求。** 最强理由: 最快。否决: 几十个并发握手会挤占用户正在用的连接, Mihomo 自己的组测试
  也有并发上限; 8 个对一组十几到几十个节点已足够快。

## Consequences

- 一次整组测试变成 N 个 HTTP 请求 (都在本机环回上), 守护进程日志里多出逐个的 delay 记录。
- 优选在测试与切换之间有一个很小的窗口: 比较与 PUT 之间别的前端改了选择, 仍会被覆盖 (与手动选择的竞争相同)。
- 后端的 `POST /groups/{name}/best` 不再被 Qt 使用, 保留给 Web 与脚本。

## Testing

`client/qt/tests/test_client021.cpp`: `LatencyRun` 的并发上限 (同时在途不超过 cap), 结果逐个到达, 取消后迟到结果被忽略,
fatal 停止整轮, 隐藏组与测试中的转圈节点。优选的「选最快, 选择被改动时不切换」目前只在 mock 上手动核对, 尚无单测。
另用 mock (`go run ./client/qt/mock`) 截图核对进度与按钮状态。

## Related

- [客户端的真延迟, 优选, 网速测试走一个隐藏的测试入口](2026-12-19-client-tests-and-rule-groups.md) — 真延迟入口与 `probe_busy`
  互斥的来源; 其中「优选在后端一次完成」的部分由本决策部分替代
- [Qt 桌面客户端](2026-12-19-qt-desktop-client.md)
- `docs/CLIENT_API.md` §3.3 - §3.4

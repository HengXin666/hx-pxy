# Agent Note: 各条事件流共用一次组读取

Status: implemented

Decision-ID: shared-groups-feed

## Code

- `internal/api/client_groups_feed.go`

## Context

issue #159。机主 6739 个节点, 17 个组。Qt 窗口, 灵动岛和别的客户端各开一条带组 topic 的 `/events` 流。

## Problem

- 每次组变更通知, 每条流各自 `GET /proxies` 并解码 (`sendGroups`), 三条流就是三次读取和三次解码; 剖析里 `encoding/json` 解码占 CPU 约一半。
- 每条流还各自编码一遍 `groups` / `groups.summary`, 各自对同一份数据算一遍差分。

## Decision

- `clientprofile` 给组变更计代数 (`GroupsGeneration`), 代数在发信号之前加一。
- `internal/api` 的 `groupsFeed` 按代数缓存一帧: 被唤醒的第一条流去读, 同一代数的其他流等这次读取 (单飞); 读取不跟随发起流的取消, 自带 15 s 上限。
- 帧里懒做一次: `groups` 与 `groups.summary` 的事件编码, 以及相对上一帧的差分; 上一帧正好是这条流上次发出的帧时直接用共享差分, 否则这条流自己算。
- 帧只记上一帧的列表, 不串成链; 每条流只记自己上次推送的帧和自己的版本号, 协议不变。
- 新开的 `groups.delta` 流仍现读一次 (`fresh`), 因为 Mihomo 的 url-test 自己改延迟不发信号, 缓存可能旧。
- 同一帧再次唤醒 (没有新变更) 的流什么都不做。

## Alternatives considered

- **什么都不做 / 复用每流各读。** 最强理由: 每流独占状态, 无锁。否决: 7k 节点三条流每次变更约 237 ms CPU, 两次读取和解码纯属重复。
- **守护进程里定时轮询 Mihomo 再广播。** 最强理由: 也能发现 url-test 自己的变化。否决: 没人订阅时也在付解码; 本 issue 只去掉重复, 轮询另议。
- **全局版本号让各流共用同一条 delta 事件字节。** 最强理由: 连编码也只做一次。否决: 各流的 `from` / `version` 是流内序号, 改成全局要动 Qt 客户端协议; delta 事件很小, 编码不是瓶颈。

## Consequences

- 三条流 (两条 `groups.delta`, 一条 `groups`) 每次变更: Mihomo 读取 3 → 1, CPU 约 237 ms → 81 ms, 到三条流都收到约 128 ms → 77 ms (`BenchmarkGroupsChangeThreeStreams7kNodes`, 容器 arm64 2 核)。
- 守护进程多留两份列表 (当前帧和它的上一帧), 外加每条流上次的帧。
- 发起读取的流断开后, 它的处理协程最多再等 15 s 读完。

## Testing

`internal/api/client_groups_feed_test.go` (三条流一次读取, 无新变更不读, 新开流现读, 各流从各自的帧得到正确增量, 晚到的旧读取不覆盖新帧),
`internal/api/client_events_groups_test.go`, `internal/api/client_events_bench_test.go`。

## Related

- [组走增量事件流](2026-12-28-groups-delta-stream.md)

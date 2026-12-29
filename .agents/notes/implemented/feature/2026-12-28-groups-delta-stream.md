# Agent Note: 组走增量事件流, 隐藏的客户端不再定时拉全量

Status: implemented

Decision-ID: groups-delta-stream

## Code

- `internal/api/client_events_groups.go`
- `internal/clientprofile/groupsdelta/delta.go`
- `client/qt/src/core/backend.cpp`

## Context

issue #145。机主的订阅有一个 10388 成员的组 (也进 GLOBAL), 一份完整 `groups` 约 1.9 MB。#142 让窗口隐藏时停掉 `groups`
流, 改成每 15 s `GET /groups` 给托盘菜单。

## Problem

- 隐藏且空闲时客户端仍有 CPU: 每 15 s 拉一次全量并在线程池里解析, 即使什么都没变。
- 显示时健康检查期间约 28 份完整 groups/s, 每份都要解析再逐组比较; hx-pxyd 对内容没变的通知也照推。

## Decision

- 新 topic `groups.delta` (按需订阅, `groups` / `groups.summary` 照旧): 流开始先发 `groups.snapshot {version, groups}`,
  之后只发 `groups.delta {from, version, order?, groups:[{name, head?, all?, members?}]}` (CLIENT_API §4)。
  版本是每条流自己的序号: 流由一个 handler goroutine 独占, 它记住自己上次发出的帧 (`streamGroups`); 帧本身和它的编码, 差分由各流共享
  (2026-12-29, [各条事件流共用一次组读取](2026-12-29-shared-groups-feed.md))。
- 差分与应用是 `internal/clientprofile/groupsdelta` 里的纯函数, 组的类型也搬到那里 (clientprofile 用别名), 这样 Qt 客户端的
  mock 不必带上 clientprofile 的依赖就能发和 hx-pxyd 一样的增量。
- `groups` 与 `groups.summary` 在内容 (编码后字节) 与这条流上一份相同时不发。
- 应用配置后总是通知 groups (原来只在有记住的选择时), 因为切换 profile 后客户端不再 `GET /groups`, 全靠流。
- Qt 客户端: 连接期间一直订阅 `groups.delta`, 窗口隐藏也订阅 (没变化就没有流量), 去掉 15 s 轮询; `GroupsFeed` 持有增量描述的
  列表, 照旧按 250 ms / 3 s 的间隔交给模型; `from` 对不上就重连拿新快照。守护进程回 400 `invalid_request` (旧版) 时退回
  `groups` + 隐藏时 15 s 轮询, 守护进程重连后再试增量。
- mock (`client/qt/mock`) 用同一个 `groupsdelta` 发快照与增量, 性能脚本因此量的是同一协议。

## Alternatives considered

- **什么都不做 / 复用现有 (`groups` + 隐藏时 15 s 轮询)。** 最强理由: #142 刚上线, 协议简单, 其他前端也在用。否决: 隐藏空闲
  仍为一份不会变的 1.9 MB 列表每 15 s 付一次解析, 显示时每次测速一份全量; 增量把两者都降到 "只为变化付费"。
- **复用 `groups.summary`。** 最强理由: 已有, 体积小。否决: 代理页要每个成员的延迟, 摘要没有成员。
- **守护进程全局单调版本号。** 最强理由: 多条流可以共用同一条 delta 事件。否决: 版本只在一条流内有意义, 改全局要动客户端协议;
  共享读取与差分后来由 `groupsFeed` 做了, 版本仍按流 (2026-12-29)。
- **JSON Patch (RFC 6902)。** 最强理由: 标准格式。否决: 成员按下标定位会因换序失效, 客户端还要通用的 patch 实现; 按组名 /
  成员名替换更贴合数据。

## Consequences

- 隐藏空闲时 groups 一侧没有任何工作; 托盘菜单在下一个增量到来时更新 (最多晚 3 s, 不再是 15 s)。
- 每条 `groups.delta` 流在守护进程里多留一份列表 (上万成员约几 MB, 最多 32 条流)。
- Mihomo 自己的 url-test 健康检查改的延迟仍不触发推送, 与 `groups` 相同。
- 旧客户端与灵动岛不受影响; 新客户端连旧守护进程退回原行为。

## Testing

`internal/clientprofile/groupsdelta/delta_test.go` (增量往返等于全量, 只带变化的成员, 换序与增删组),
`internal/api/client_events_groups_test.go` (快照后只发变化, 老 topic 去重), `client/qt/tests/test_groups_feed.cpp`
(增量重建整份列表, 快照解析中的增量排队, 版本断档要求重连, 隐藏时按长间隔交付), `client/qt/tests/perf/big_groups.sh`
(hidden-idle / hidden-churn 场景的 CPU)。

## Related

- [万级节点的代理组在客户端线性更新](../bug-fix/2026-12-28-client-big-groups-linear-updates.md)
- [隐藏的客户端不为没人看的流量重排](../bug-fix/2026-12-28-client-hidden-traffic-unwatched.md)

# Agent Note: 隐藏的客户端不为没人看的流量重排

Status: implemented

Decision-ID: client-hidden-traffic-unwatched

## Code

- `client/qt/src/models/traffic_history.cpp`

## Context

issue #145。主窗口关到托盘后客户端仍有可观的空闲 CPU。

## Problem

`traffic` 事件每秒一次, `TrafficHistory` 每次发 `updated`; 主窗口 (隐藏也还在) 的标题栏网速文字, 概览的网速图与 Top 出口
全部重新求值并重新排版文字。隐藏时没人看这些, 托盘图标自己每秒取一次数, 不靠这个信号。

## Decision

`TrafficHistory::setWatched(bool)`: 不被观看时照记样本但不发 `updated`, 重新被观看时发一次。Backend 在
`窗口在屏幕上 || 悬浮网速窗开着` 时置为观看 (悬浮窗是独立窗口, 主窗口隐藏时也要实时)。

## Alternatives considered

- **什么都不做 / 复用现有。** 最强理由: 每秒一次看起来很轻。否决: 实测隐藏空闲 CPU 的主要部分就是这些绑定 (PR 正文的数字)。
- **隐藏时退订 `traffic`。** 最强理由: 连数据都不收。否决: 托盘图标与悬浮窗要实时网速, 而改 topic 会重连主事件流。
- **在 QML 里给每个绑定加 `win.shown ?` 条件。** 最强理由: 改动就在视图里。否决: 散在多个文件, 新加的绑定容易漏; 一个开关在源头
  覆盖全部读者。

## Consequences

- 回到屏幕时网速图一次补齐这段时间的样本 (样本一直在记)。
- 新增读 `TrafficHistory` 的 C++ 代码若在隐藏时需要实时值, 应像托盘一样自己取, 不依赖 `updated`。

## Testing

`client/qt/tests/test_models_misc.cpp` (`trafficUnwatchedHoldsUpdates`), `client/qt/tests/perf/big_groups.sh` 的
hidden-idle 场景。

## Related

- [组走增量事件流](../feature/2026-12-28-groups-delta-stream.md)

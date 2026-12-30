# Agent Note: 订阅刷新记下节点增减, 看板订阅卡片显示

Status: implemented

Decision-ID: client-board-subscription-change

## Code

- `internal/clientprofile/profile_changes.go`

## Problem

机主 (#207): 节点看板要看到订阅更新情况, 不只是 "上次更新 2 小时前", 还要知道这次更新带来了什么: 现在多少个节点, 新增几个, 移除几个。
守护进程刷新订阅时直接覆盖内容, 之前的节点列表不留, 事后无法比较。

## Decision

- 每次 **成功** 的刷新 (`RefreshProfile` 提交后) 比较新旧两份 Clash YAML 的 `proxies` 名字, 记 `ProfileChange`
  (时间, 节点数, 新增数, 移除数, 新增与移除各按名字排序留前 8 个) 到元数据 `client_profile_changes` (按订阅 id, 顺带清掉已删订阅)。
  失败的刷新不动它, 卡片继续显示上一次真实的变化。
- 记录失败只打 Warn, 不让已经成功的刷新报错。
- `GET /board/groups` 的 `subscription` 多 `lastChange` (没有记录时 null); 不在每次轮询时解析订阅 (七千节点的 YAML 每 5 秒解析一次太贵)。
- Qt 看板 组 页订阅卡片: 节点数, +新增 (绿), −移除 (红), 以及前几个名字的徽章。

## Alternatives considered

- **什么都不做 / 只显示上次更新时间。** 最强理由: 已有, 零成本。否决: 机主明确要看新增与移除; 时间看不出订阅是不是悄悄砍了一半节点。
- **每次请求时和上一版快照比较。** 最强理由: 不用新存储。否决: 守护进程不留上一版内容, 要留就得存整份旧订阅 (可能几 MB), 比存差异贵得多。
- **存完整新增/移除名单。** 最强理由: 信息全。否决: 一次换机场可能上千个名字, 元数据无界增长; 计数精确加前 8 个够看出发生了什么。

## Consequences

- 新元数据键 `client_profile_changes`; 升级后第一次成功刷新之前 `lastChange` 为 null。
- `docs/CLIENT_API.md` §3.13 写明 `lastChange` 形状。

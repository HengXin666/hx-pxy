# Agent Note: 万级节点的代理组在客户端线性更新, groups 解析离开 GUI 线程

Status: implemented

Decision-ID: client-big-groups-linear-updates

## Code

- `client/qt/src/models/node_model.cpp`
- `client/qt/src/core/groups_feed.cpp`

## Context

机主的订阅里有 10388 个 hx-node 成员 (一个选择组, 加上 GLOBAL)。issue #136。

## Problem

打开主窗口后约 1 fps, hx-pxy-client 65% CPU。hx-pxyd 在每次单节点测速 (`ProxyDelay`) 后都推一份完整 `groups`,
上万成员是几 MB JSON; 客户端在 GUI 线程解析它, 再由 `NodeModel` 对每个变动行 `indexOf` (O(N²)), 按延迟排序时逐行
`beginMoveRows` 上万次; 每个测速结果又在所有组的所有成员上线性扫一遍。窗口隐藏时这些照做。

## Decision

- `NodeModel` 维护 名字 -> 成员下标 与 成员下标 -> 可见行 两张表, 查找与变更通知都是 O(1) / O(N)。换序时按最长的已就位子序列
  (最长递增子序列) 算出最少的行移动: 不超过 64 次就逐行移动 (瓦片滑过去), 否则一次 reset (视图只重建可见的瓦片);
  超过 64 行的变更按连续行段或整表报告, 少量仍逐行报告。
- `GroupsFeed` 在 QtConcurrent 里解析 `groups` (事件与 GET /groups), 解析中只保留最新一份, 两次应用间隔至少 250 ms;
  窗口不在屏幕上 (隐藏或最小化, QML 绑定 `backend.windowShown`) 时间隔 3 s, 回到屏幕立即应用最新一份。
- 流式测速结果每 50 ms 合并成一批再进模型。
- 组单独一路事件流 (主流只剩 state/traffic/logs)。#145 起它是 `groups.delta`: `GroupsFeed` 在线程池里解析快照, 增量在
  GUI 线程合进它持有的列表, 照同样的间隔交给模型 ([组走增量事件流](../feature/2026-12-28-groups-delta-stream.md))。
  只有不认识增量的旧守护进程才用整份 `groups`, 并在窗口不在屏幕上时停掉流, 每 15 s 拉一次 GET /groups 给托盘菜单。

## Alternatives considered

- **什么都不做 / 复用现有: 只靠 GridView 虚拟化。** 最强理由: 瓦片已经只建可见的那些。否决: 卡的是模型更新与 GUI 线程上的
  JSON 解析, 不是瓦片数量。
- **守护进程不在每次测速后推 groups, 或只推变化的节点。** 最强理由: 从源头少传数据。否决 (本次): 改契约, 其他前端 (Web,
  灵动岛) 也依赖现有事件; 客户端仍要能扛住一次全量变化 (健康检查一轮会改掉所有延迟)。可以另开守护进程侧的优化。
- **QSortFilterProxyModel 代替手写排序与过滤。** 最强理由: Qt 自带。否决: 冻结排序 (测速中不重排) 与选中节点不隐藏的
  规则仍要手写, 收益不抵改动。

## Consequences

- 需要超过 64 次行移动的换序 (按延迟排序时一轮健康检查) 不再滑动, 直接重排, 网格回到顶部。
- 窗口隐藏时托盘菜单里的组最多晚 3 s 更新 (旧守护进程上是 15 s)。

## Testing

`client/qt/tests/test_big_groups.cpp` (`tenThousandMemberChurn`: 10388 成员全部延迟变化与 500 个逐个结果的耗时上限),
`client/qt/tests/perf/big_groups.sh` (mock + 离屏客户端的 CPU 与 GUI 卡顿, PR 工作流 `client-qt` 写进摘要)。

## Related

- [Qt 客户端的整组测速](../feature/2026-12-19-client-latency-streaming.md)
- [Qt 桌面客户端](../feature/2026-12-19-qt-desktop-client.md)

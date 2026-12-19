# Agent Note: 流量按最终出口拆成 直连 / 代理 / 拒绝, 由守护进程从连接快照算

Status: implemented

Decision-ID: client-traffic-split

## Code

- `client/qt/src/models/traffic_history.cpp`
- `internal/clientprofile/traffic.go`

## Problem

用户原话 (0.2.1 反馈): 流量要能明显看出哪些是**直连** (DIRECT, 不走订阅) 哪些是经**代理**节点, 最好还有 REJECT。
之前 `/traffic` 只有 Mihomo 总量的差分 `{up, down}`, 前端无从区分。

## Implementation

- `internal/clientprofile/traffic.go` (`ConnectionClass`, `splitTraffic`)
- `docs/CLIENT_API.md` §3.4.1
- `client/qt/src/models/traffic_history.cpp` (分类序列), `client/qt/qml/OverviewPage.qml` (堆叠面积图),
  `client/qt/src/models/connection_model.cpp` / `connection_filter.cpp` (连接页徽章与筛选), `client/plasmoid/contents/ui/main.qml` (提示)
- `client/qt/mock/group_edit.go` (`trafficView`)

## Decision

- 分类看最终出口: Mihomo 的 `chains` 由内向外排, `chains[0]` 是实际承载字节的出站。`DIRECT` → direct,
  `REJECT*` → reject, 其他 → proxy; 无 chains 视为 direct。
- 速率来自已有的每连接差分 (`trafficCache` 本来就为 `/connections` 算 `upSpeed`/`downSpeed`), 按类求和; 同一个快照,
  同一把锁, 不多调一次控制器。`up`/`down` 仍是控制器总量的差分, 两次采样之间开关的短连接只在总量里, 文档写明三类之和可能偏小。
- 顺带给 `top`: 按 (出口节点, 规则选中的组 = chains 最后一个) 合并, 前 5。

## Alternatives considered

- **什么都不做 / 复用现有: 前端订阅 `connections` 自己分类。** 最强理由: 后端零改动, Qt 连接页本来就拿全量连接。
  否决: 概览页和托盘, 面板小部件并不订阅 `connections` (几千条连接每秒一次, 只为一个数字太贵); 分类规则也该只有一份。
- **用 Mihomo 的 `/traffic` 加规则统计。** 最强理由: 是 Mihomo 的原生总量。否决: Mihomo 不按出口分流量计数; 只能从连接推。
- **把 residual (总量减三类) 按比例摊回去。** 最强理由: 三类之和等于总量, 图更整齐。否决: 那是编出来的数; 宁可如实偏小。

## Consequences

- `traffic` 事件每秒多几十字节。
- 分类只依据出口, 不看规则: 规则写 `DIRECT` 的组里选了节点, 算 proxy; 代理组里选了 DIRECT, 算 direct, 这正是用户要看的「有没有走订阅」。

## Testing

internal/clientprofile/traffic_test.go (`ConnectionClass` 的 DIRECT / REJECT-DROP / 节点 / 空, `splitTraffic` 的分类与 top 排序,
空列表为 `[]`); internal/api/client_probe_routes_test.go `TestClientAPITrafficPoll` (字段齐全)。

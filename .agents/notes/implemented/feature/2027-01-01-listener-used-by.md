# Agent Note: 被谁使用 — 共享入口按成员记账, 中转页最近使用与闲置清理

Status: implemented

Decision-ID: listener-used-by

## Code

- `internal/dataplane/mihomo/traffic_identity.go`
- `internal/store/traffic_usage.go`
- `internal/listener/usage.go`
- `internal/api/client_listener_usage.go`
- `client/qt/src/core/server_relay.cpp`
- `client/qt/src/models/relay_usage.cpp`

## Problem

Issue #231。中转页 40 多个监听器看不出哪些还有人用。共享入口的连接在 Mihomo 里只报聚合入口名 `hx-in-shared-<家族>-<协议>`, 采集器按 `listenerConfigName(id)` 认监听器, 所以成员监听器从来没有流量记录, 聚合行也对不上。`traffic_totals.updated_at` 每分钟落库都会动 (只要上一分钟有过活动), 不能当「最近使用」。

## Decision

- 编译器在每条 `IN-USER` 成员规则旁带上 `SharedMember{Inbound, Username, ListenerID, CarrierID}`, 随 `Compiled.SharedMembers` 进运行视图; 流量身份表加 `入口名\x00用户名` → 成员监听器, `入口名` → 聚合行。一条共享入口连接同时记到两者。
- 迁移 49 给 `traffic_totals` 加 `last_used_at`: 这一分钟有字节、新连接或开着的连接才前移; 已有流量的行用 `updated_at` 回填, 累计不动。迁移的 `applied_at` 就是共享成员开始单独记账的时间, 不另建表。
- `listener.UsageService`: 每个监听器的 `tracked_since` (创建时间, 共享成员取它与记账起点的较晚者), `last_used_at` 为 null 只表示记账后没用过。删除闲置要求记账满窗口、窗口内无连接、此刻无连接、不是聚合行; 任一不符整批拒绝, 删完一次 Apply (与 #218 共用 `deleteAndApply`)。
- REST 挂在客户端层: `GET /api/v1/client/listeners/usage`, `POST /api/v1/client/listeners/unused/delete` (`ids`, `idle_days` 都必填)。
- Qt 中转页: 每行「最近使用」一格 (使用中绿点呼吸, 用过灰点 + 「3 天前」, 从未空心点), 悬停看累计与记账起点; 顶部两个筛选 Tag「从未使用 N / 30 天未用 N」与排序「默认 / 最近使用 / 久未使用」; 筛选后「删除这 N 个」, ConfirmDialog 列名字并单独点出记账不满 7 天的行。筛选规则在 `relay_usage.cpp` 与守护进程同一条, 删除仍以守护进程复核为准。只读本机守护进程, 远程服务器时不显示。

## Alternatives considered

- 只用 `updated_at` 当最近使用: 最强理由是零迁移。否决: 空闲那一分钟的落库也会刷新它, 且共享成员根本没有行。
- 新建 `listener_usage` 表单独记成员: 最强理由是不碰 `traffic_totals`。否决: 采集、落库、保留、删除触发器都要再写一遍; 成员本来就是 `listener` 资源。
- 接口挂在服务端 `/api/v1/listeners/usage`, 远程服务器也能看: 否决 (这次): 主人用本机守护进程; 与 #218 的改钉接口一起放客户端层, 远程以后要再加。
- 升级前的共享成员一律算「从未」: 否决, 会把昨天还在用的服务列进 30 天未用; 记账起点让「从未」说实话。

## Consequences

- 聚合行开始有流量 (之前对不上名字为 0)。成员行从升级起才有数, 历史补不回来, 界面显示记账天数。
- 删除是持久改动, 只能删守护进程复核过的闲置行。

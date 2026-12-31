# Agent Note: 被谁使用 — 共享入口按成员记账, 中转页最近使用与闲置清理, 使用者到 systemd 单元

Status: implemented

Decision-ID: listener-used-by

## Code

- `internal/dataplane/mihomo/traffic_identity.go`
- `internal/store/traffic_usage.go`
- `internal/listener/usage.go`
- `internal/api/client_listener_usage.go`
- `client/qt/src/core/server_relay.cpp`
- `client/qt/src/models/relay_usage.cpp`
- `internal/clientprofile/procunit/unit.go`
- `internal/clientprofile/usage/identity.go`
- `internal/clientprofile/traffic.go`

## Problem

Issue #231。中转页 40 多个监听器看不出哪些还有人用。共享入口的连接在 Mihomo 里只报聚合入口名 `hx-in-shared-<家族>-<协议>`, 采集器按 `listenerConfigName(id)` 认监听器, 所以成员监听器从来没有流量记录, 聚合行也对不上。`traffic_totals.updated_at` 每分钟落库都会动 (只要上一分钟有过活动), 不能当「最近使用」。

第 2 步 (#233): 用量账本的使用者只到进程名, webx 拉起的几个 `python3` 服务是同一个使用者; 出口组页, 节点池页看不到谁在用某个组或节点。

## Decision

- 编译器在每条 `IN-USER` 成员规则旁带上 `SharedMember{Inbound, Username, ListenerID, CarrierID}`, 随 `Compiled.SharedMembers` 进运行视图; 流量身份表加 `入口名\x00用户名` → 成员监听器, `入口名` → 聚合行。一条共享入口连接同时记到两者。
- 迁移 49 给 `traffic_totals` 加 `last_used_at`: 这一分钟有字节、新连接或开着的连接才前移; 已有流量的行用 `updated_at` 回填, 累计不动。迁移的 `applied_at` 就是共享成员开始单独记账的时间, 不另建表。
- `listener.UsageService`: 每个监听器的 `tracked_since` (创建时间, 共享成员取它与记账起点的较晚者), `last_used_at` 为 null 只表示记账后没用过。删除闲置要求记账满窗口、窗口内无连接、此刻无连接、不是聚合行; 任一不符整批拒绝, 删完一次 Apply (与 #218 共用 `deleteAndApply`)。
- REST 挂在客户端层: `GET /api/v1/client/listeners/usage`, `POST /api/v1/client/listeners/unused/delete` (`ids`, `idle_days` 都必填)。
- Qt 中转页: 每行「最近使用」一格 (使用中绿点呼吸, 用过灰点 + 「3 天前」, 从未空心点), 悬停看累计与记账起点; 顶部两个筛选 Tag「从未使用 N / 30 天未用 N」与排序「默认 / 最近使用 / 久未使用」; 筛选后「删除这 N 个」, ConfirmDialog 列名字并单独点出记账不满 7 天的行。筛选规则在 `relay_usage.cpp` 与守护进程同一条, 删除仍以守护进程复核为准。只读本机守护进程, 远程服务器时不显示。
- 第 2 步 `procunit.Resolver`: 来源 ip:端口 → `/proc/net/{tcp,udp}{,6}` inode → `/proc/*/fd` 的 pid (整表扫描最多每 5 秒一次) → `/proc/<pid>/cgroup` 最内层非通用的 `.service`/`.scope`。webx 契约 (HX-Home `wiki/shared/launcher-units.md`): `hxwebx-<名>-<时间>.scope`, `hx-app-svc-<slug>[-6hex].service`, `hx-app-<id>.service` → `Service`; `app-<desktop>@hex.service` / `app-<desktop>-N.scope` → `Desktop`; `docker-<id>.scope` → `Container`。采样 (`traffic.go`) 只对新连接问一次, 结果跟着连接 id 走; 没找到且连接不满 8 秒就下次再问。
- 使用者名字 `Caller`: webx 服务名 > 桌面显示名 > `容器 <id>` > unit > 进程名; `Chain` 从外往里写怎么找到的。服务, 容器, 非桌面 unit 进 `Key` (`@svc:` / `@docker:` / `@<unit>`), 同一解释器的不同服务分成不同使用者; 桌面应用不进, 免得每次启动的 scope 把一个应用拆成多个。
- Qt `UsedBy` 读 `/usage?window=24h` (本机账本; 远程服务器时清空并隐藏): 出口组按组名, 节点池按 `hx-node-<指纹前 16>`。出口组折叠头是重叠图标 + `+N`, 展开后一行「使用者」药丸; 节点池行一列重叠图标; 正在用的在前, 窗口内用过的淡显, 悬停看名字与调用链。页面可见时每 20 秒刷新。

## Alternatives considered

- 只用 `updated_at` 当最近使用: 最强理由是零迁移。否决: 空闲那一分钟的落库也会刷新它, 且共享成员根本没有行。
- 新建 `listener_usage` 表单独记成员: 最强理由是不碰 `traffic_totals`。否决: 采集、落库、保留、删除触发器都要再写一遍; 成员本来就是 `listener` 资源。
- 接口挂在服务端 `/api/v1/listeners/usage`, 远程服务器也能看: 否决 (这次): 主人用本机守护进程; 与 #218 的改钉接口一起放客户端层, 远程以后要再加。
- 升级前的共享成员一律算「从未」: 否决, 会把昨天还在用的服务列进 30 天未用; 记账起点让「从未」说实话。
- 第 2 步什么都不做 / 复用 Mihomo 连接里的 `process`: 最强理由是零代码。否决: webx 服务都是 `python3` `node`, 主人看不出是哪个服务。
- 用 `ss -p` / netlink sock_diag 查 pid: 最强理由是一次调用拿全。否决: 要外部命令或 CAP_NET_ADMIN, 读同用户进程的 `/proc` 就够。
- 每次采样对每条连接都查: 最强理由是实现最直。否决: 几千条连接时 fd 扫描太贵, 连接的持有者不会变。
- 出口组 / 节点池用 1h 窗口: 否决, 出口组的用户常是定时任务, 24h 才看得出「还有人用」。

## Consequences

- 聚合行开始有流量 (之前对不上名字为 0)。成员行从升级起才有数, 历史补不回来, 界面显示记账天数。
- 删除是持久改动, 只能删守护进程复核过的闲置行。
- 守护进程读不到别的用户 (root 服务) 的 fd, 这类连接仍只到进程名。使用者 key 多了单元后缀, 升级当天窗口里同一程序会按旧 key 再出现一次, 直到窗口滚过去。

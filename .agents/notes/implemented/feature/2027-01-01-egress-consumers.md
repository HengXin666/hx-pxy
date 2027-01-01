# Agent Note: 出口组谁在用 — 用量采样按监听器记下拨进来的程序

Status: implemented

Decision-ID: egress-consumers

## Code

- `internal/metrics/consumers.go`
- `internal/listener/usage.go`
- `client/qt/src/core/server_groups.cpp`
- `client/qt/src/models/exit_rows.cpp`

## Problem

Issue #245。出口组只经监听器 (代理服务) 接入, 共享入口按 IN-USER 把连接分到成员监听器 (`2027-01-01-listener-used-by`)。守护进程只记每个监听器的字节和连接数, 不记是哪个程序拨进来的, 出口组页只能列成员; 机主问 "本地的哪些服务用了它"。

## Decision

- Mihomo 的连接元数据本来就有 `process` / `processPath` (客户端配置 `find-process-mode: always`)。流量采集 (`metrics.Service.Collect`, 每秒) 读连接时顺带把程序记到该连接经过的每个监听器资源上: 键是可执行文件路径, 没有就用进程名, 再没有就用源地址 (`ip:<地址>`, 局域网设备)。
- 只在内存 (`consumerBook`), 每个监听器最多 16 个, 满了丢最久没见的; 每次采样先把 `active` 清零再数。不落库: 要的是 "现在和最近谁在用", 重启后几秒内从新连接重新认出来。
- `listener.UsageService.SetConsumers` 接上采集器, `GET /api/v1/client/listeners/usage` 每项多 `consumers`。
- 客户端出口组页: 每个组按 `proxy_group_id` 找到指向它的监听器 (跳过共享入口的聚合行, 它重复成员的连接), 每个入口一段 "谁在用: claude · curl (经 美国落地入口 入口)", 最多列 6 个程序; 收起时组头是 "N 个程序在用" 徽标; 没有监听器写 "没有代理服务用它", 有入口没连接写入口名; 远程服务器 (没有本机用量) 只列入口。

## Alternatives considered

- 什么都不做, 让机主去 连接 页按入口筛: 最强理由是零改动, 连接页已有进程列。否决: 只看得到此刻开着的连接, 看不到几分钟前用过的, 也不按出口组汇总。
- 落库 (新表或 `traffic_totals` 加列): 最强理由是重启不丢。否决: 每秒采样要写, 或者要做聚合和保留; 进程路径不是计量数据, 重启后很快重新出现。
- 让服务注册时声明出口组 (HX-webx): 最强理由是能写 "谁接入的" 这种人写的说明。留作后续 (HX-webx 承载 hxoad, 这次不碰), 自动识别先回答 "谁在用"。

## Consequences

- 连接详情 (`/api/v1/traffic/connections`) 多两个可选字段 `process`, `process_path`。
- 常驻内存上界: 监听器数 × 16 条。

## Testing

- `test_exit_page`: 每个入口一段, 可执行文件名 / 路径文件名 / 局域网地址, 聚合行不算, 重取组列表后保留, 远程只列入口; 上限 6 个。

- `go test ./internal/metrics -run 'Consumers|WhoUses'`: 两次采样后的连接数与在开数, 源地址兜底, 聚合行也记, 节点资源不记; 上限与淘汰顺序。

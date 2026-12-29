# Agent Note: 用量在已有的流量采样里按使用者, 组, 节点折叠进内存有界桶

Status: implemented

Decision-ID: client-usage-ledger

## Code

- `internal/clientprofile/usage/identity.go`
- `internal/clientprofile/usage_view.go`
- `internal/api/client_usage.go`
- `internal/dataplane/mihomo/client_controller.go`

## Problem

机主 (#164): 几千个节点, 加上 Agent 和外部服务在用, 管理很乱; 要图标化, 可视化地看到每个节点被谁用 (服务名, 进程名,
应用显示名, 来自 mihomo 连接的调用链, Agent / 外部客户端身份), 每个代理组的状态 (存活率, 延迟分布, 选中节点, 流量),
以及用量随时间的变化。之前只有每秒的总速率和前 5 个出口, 没有按使用者的累计, 也没有时间序列。

## Decision

- 使用者识别是一个纯函数 (`usage.Identify`): hx-pxy 的 Listener (`hx-in-*`, 再带 `inboundUser` 槽位与背后的进程)
  > 进程 (`processPath`, 显示名取 XDG `.desktop` 的 `Name[zh_CN]` / `Name`) > 非本机来源地址 > 本机按入口类型。
  显示名 > 进程名 > 路径, 与审批要写明调用方的口径一致。
- 字节在 `trafficCache.sample` 里折叠: 它本来就每次求每条连接的差分, 同一把锁, 同一个快照, 不多调一次控制器,
  不另起 goroutine。新出现的连接带上它至今的字节, 守护进程启动后第一次采样不计。
- `usage.Ledger` 只在内存: 60 个 1 分钟桶 + 24 个 1 小时桶, 每桶每维 (使用者, 组, 节点) 最多 128 个键, 多出的并入 `~other`;
  视图里使用者和节点最多 100 条, 序列最多 60 点。组健康 (存活率, 延迟分布, p50/p90) 按请求从组列表算。
- 服务名在 API 层用 Listener 列表映射 (`mihomo.ListenerInboundName`), clientprofile 不依赖 listener 包。

## Alternatives considered

- **什么都不做 / 复用现有: 前端订阅 `connections` 自己累计。** 最强理由: 后端零改动, Qt 连接页已有全量连接。
  否决: 窗口关着就没有累计; 每个前端 (Qt, Web, 面板小部件) 各写一份识别和累计; 几千条连接每秒推一次只为聚合太贵。
- **写 SQLite 做持久的用量历史。** 最强理由: 重启不丢, 能看更久。否决: AGENTS.md §8 禁止默认逐连接写库;
  第一步先证明视图有用, 持久化只需要把小时桶批量落盘, 以后再加。
- **独立 goroutine 每秒采样。** 最强理由: 没有订阅者时也在计。否决: 违反 AGENTS.md §5 的少建常驻任务; 托盘一直订阅
  `traffic`, 采样本来就在跑, 文档写明只在有人订阅时累计。
- **在 Qt 客户端解析 .desktop。** 最强理由: 图标与显示名本就是界面的事。否决: Web 与 MCP 也要同一个名字, 守护进程和
  桌面在同一台机器, 一处解析, 有界缓存 10 分钟。

## Consequences

- `GET /api/v1/client/usage` (CLIENT_API §3.4.2); `/connections` 多两个可选字段 `processPath` `inboundUser`。
- 守护进程重启后用量清零; 没有人订阅流量的时段不计。
- Agent 经 MCP / client API 的调用身份不在这次范围 (#164 后续)。

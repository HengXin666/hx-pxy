# Agent Note: 流量统计的标签映射按已接受的配置缓存, 小部件轮询成功时按 DEBUG 记日志

Status: implemented

Decision-ID: traffic-identity-cache

## Code

- `internal/dataplane/mihomo/traffic_identity.go`
- `internal/api/request_log.go`

## Problem

指标服务每秒调用一次 `Manager.TrafficSnapshot`, 它每次都先 `ListNodeConfigs` 读出全部节点行
(机主机器约 6.6k 行), 再读代理组和住宅通道, 拼出 Mihomo 名称到资源的映射, 只为给这一秒的连接贴标签.
这张映射只在 Mihomo 换配置时才会变, 每秒重建是白做: 机主机器上 hx-pxyd 常驻约 6% CPU, 这是其中一块.
同时守护进程把每个 `GET /api/v1/client/traffic` (KDE 面板小部件和 HX-Island 各约每秒一次) 都按 INFO 写进
journal, 一天几十万行, 把真正的请求淹没.

## Decision

- `trafficIdentities` 把映射缓存在 Manager 上, 键是已接受配置的事实: `LastApplyAt` 与 endpoint 切片 (每次 Apply
  整体替换, 不原地改). 键不变就复用, 变了或缓存超过 1 分钟就重建. 映射只读, 多个调用者共享.
- `serveLogged`: `GET /api/v1/client/traffic` 与 `GET /api/v1/system/info` 成功时请求日志降为 DEBUG;
  失败的轮询和其他请求不变, 仍是 INFO. 只包这两条不流式的路由, `/events` 等流仍拿原始 writer.

## Alternatives considered

- **什么都不做.** 最强理由: 6.6k 行一次 SQLite 读只要几毫秒. 否决: 每秒一次, 常驻且和有没有人看无关, 日志噪声也一直在.
- **复用现有: 在编译时把映射存进 `Compiled`.** 最强理由: 映射和配置同生同灭, 不需要键. 否决: 编译器不读
  住宅通道的直连监听, 而且服务端也走这条路径, 改 `Compiled` 牵动面更大; 缓存只动一个文件.
- **只用固定 TTL.** 最强理由: 最简单. 否决: Apply 后最多一个 TTL 内新节点没有标签; 以 Apply 为键时立即更新, TTL 只兜底.
- **把全部 GET 降为 DEBUG.** 最强理由: 规则简单. 否决: 用户点出来的读请求排障时有用, 只有轮询是噪声.

## Consequences

- 改了数据库却没有 Apply 的名称 (比如只改了组名行) 最多晚 1 分钟出现在流量统计里.
- 默认 INFO 级别下 journal 不再出现成功的小部件轮询; 要看就把日志级别调到 DEBUG.

## Testing

`go test ./internal/dataplane/mihomo/ -run TestTrafficIdentities` (30 次轮询只读 1 次节点表, Apply 后与超时后重读),
`go test ./internal/api/ -run TestSuccessfulPollsLogAtDebug`.

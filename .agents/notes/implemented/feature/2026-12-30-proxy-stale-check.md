# Agent Note: 体检与修复环境逐个后端查系统代理死端口

Status: implemented

Decision-ID: proxy-stale-check

## Code

- `internal/envrepair/proxy.go`
- `internal/checkup/verdict_proxy.go`
- `internal/sysproxy/backend_repair.go`
- `internal/clientprofile/role_ports.go`
- `cmd/hx-pxyd/checkup.go`

## Problem

Issue #182。机主 2026-12-30 的 KDE 机器: GSettings `org.gnome.system.proxy` 留着旧版写的 `manual 127.0.0.1:12334`,
没有程序在听, Firefox 断网; kioslaverc 是对的 17897。一键诊断的「系统代理」只读主桌面一份, 显示正常;
修复环境 (#163) 也只看主桌面, 发现不了。#181 让 sysproxy 写入全部后端, 但 hx-pxy 系统代理关着时没人去碰那份旧值。

## Implementation

- `internal/sysproxy/backend_repair.go` 按后端名读写一个后端: `ReadBackend` / `WriteBackend` (备份与撤销),
  `PointBackend` (指向 host:port), `ClearBackend` (按 #51 R17 的 dropLocal 关掉本机代理); 后端表与 DBus 地址来自 #181
- `internal/envrepair/proxy.go` 端口归属与检测: 当前配置或实际端口 → hx-pxy; Verge `verge.yaml` 的端口 → Verge;
  `HistoricalPorts` (7897, 12334-12336, 17897 起 64 个) 或 hx-pxyd 自己写的 environment.d 文件里的端口 → hx-pxy; 其余未知。
  `detectProxyBackends` 对每个手动且指向本机没人听的端口的后端出一项: hx-pxy 的可执行 (`proxy_backend`, 先备份可撤销),
  桌面代理开着改成当前混合端口, 关着改为不用代理; Verge 和未知的只报告。桌面代理开着且值就是当前端口 (Mihomo 没起) 不算残留
- environment.d 文件同一规则: hx-pxy 的死端口变量在代理开着时改成当前端口, 否则删掉; env 后端就是其中的 90-hx-pxy.conf, 不重复出项
- `ProxyStates` 列出每个后端 (桌面存储与带代理变量的 environment.d 文件) 的值, 是否有人在听, 归属
- `internal/checkup/verdict_proxy.go` 系统代理层: 详情逐个后端列出; 任一后端指向没人听的本机端口就标红 (系统代理开关关着也红,
  Firefox 照样断网), 修复按钮 `open_envfix`; 开关开着而某个后端指向别的端口标黄; 读不到后端时退回 `/status` 的 applied
- `cmd/hx-pxyd/checkup.go` 把 envrepair 的 `ProxyFacts` + `ProxyStates` 接成体检来源; `envfix.go` 补 Daemon 的历史端口,
  Verge 端口 (`VergeDetector.ConfiguredPorts`), 桌面代理开关与当前混合端口
- 旧版备份的 `desktop_proxy` 项仍可撤销 (按桌面名映射到后端)

- #190: 只报告的 KDE / GSettings 死端口带上关掉它的命令 (`backendManual`); `ProxyStates` 也列 git 配置里的代理 (`Reader: git`), 见 quick-triage

## Decision

- 归属只看端口, 不看值是谁写的: 桌面设置里没有作者; hx-pxy 用过的端口集合是确定的, Verge 的端口读它自己的设置, 两者冲突时 Verge 优先
- 修复目标跟着 hx-pxy 桌面代理开关走, 不猜用户要不要代理: 开着就和其他后端一致, 关着就是不用代理
- 体检只读不改, 系统层修复一律经修复环境预览, 与 #162 / #163 一致

## Alternatives considered

- **什么都不做, 等 #181 的 Enable 顺手改掉。** 最强理由: 开系统代理时 #181 已写全部后端。否决: 代理关着 (服务角色, 或用 TUN) 时没人改那份旧值, 机主正是这种情况
- **复用 `ReadDesktop` / `WriteDesktop`。** 最强理由: 现成接口。否决: 只管主桌面那一份, KDE 会话里改不到 GSettings
- **只要端口没人听就清掉, 不分归属。** 最强理由: 用户能马上上网。否决: 机主定 Clash Verge 的设置一样都不动 (#163), 只报告
- **记一份 hx-pxy 用过的端口历史文件。** 最强理由: 最准。否决: 旧版本没写过, 留不下 12334 这种值; 固定集合加自己写的环境文件已覆盖已知情况

## Consequences

- `HistoricalPorts` 是手写表, 以后再换默认端口时要加进去
- 7897 同时是 hx-pxy 旧默认和 Verge 默认: 没有 `verge.yaml` 时算 hx-pxy 的
- 体检每次多读一遍 /proc 的监听端口 (与修复环境同一份代码)

## Testing

`go test ./internal/envrepair ./internal/checkup ./internal/sysproxy ./cmd/hx-pxyd -run 'Checkup|EnvFix'`: 假后端, 假监听表, 假 gsettings/kreadconfig6 运行器; 不碰真实系统代理

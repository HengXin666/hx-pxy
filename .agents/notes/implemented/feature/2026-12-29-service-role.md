# Agent Note: 服务 / 桌面代理两种角色, 服务角色与 Clash Verge 共存不接管

Status: implemented

Decision-ID: service-role

## Code

- `internal/clientprofile/role.go`
- `internal/dataplane/mihomo/compiler_client_coexist.go`
- `internal/entry/router.go`

## Problem

#171: 机主日常用 Clash Verge (TUN + 系统代理), 想让 hx-pxy 同时跑而互不接管。客户端形态的 hx-pxyd 一直当自己是桌面代理:
每次启动 (以及数据面每次恢复, `FollowDataPlane` 调 `Startup`) 发现 Verge 就杀 GUI, 发 `DELETE /clash/stop`, 隐藏自启项 (#150),
写系统代理, 出站和 unified entry 绑物理网卡。journal 2026-12-29 00:30 与 21:09 两次 `DELETE /clash/stop: 422`:
clash-verge-service 2.7.7 (clash-verge-service-ipc) 只认启动内核的所有者会话, 未鉴权的 stop 永远被拒。

## Decision

- `Settings.Role` = `service` | `desktop`, `RoleReason` = `user` | `verge_detected` | `foreign_tun` | `no_other_proxy`。
  没有角色的安装 (升级前的设置) 在 `Startup` 里 (第一次 Apply 之前) 按检测定一次并落盘: 有 Verge unit / 进程或外来 TUN 为服务, 否则桌面代理。
  未定之前读作桌面代理 (旧行为), 定角色失败按服务处理 (什么都不碰)。
- 服务角色: `Document.TUN` 恒 false, `Document.Service` = true; `SetTUN(true)` / `SetSystemProxy(true)` 回 `ErrServiceRole` (409 `service_role`);
  系统代理只还原不写; 不跑接管; 端口里属于 Clash 默认 (7890-7899, 9090, 9097) 或 Verge `verge.yaml` 的挪到 17897 起的空闲端口。
  存着的 TUN / 系统代理开关不改, 切回桌面代理时恢复。
- 编译: `Document.Service` 时 `coexistWithForeignTUN` 不论有无外来 TUN 都按共存出文档 (无 `interface-name`, `redir-host`, 无 `fake-ip-*`),
  另去掉 `dns.listen`, `iptables`, `ebpf`, `routing-mark`; `Coexist.Reason` = `service_role`, `coexistStaleLocked` 对它恒 false (否则每次巡检重应用)。
- unified entry: `entry.Config.EgressPinned` 每次拨号判断, 服务角色或有外来 TUN 时不绑网卡, 修掉 0.3.17 起的缺口。
- 接管 (`takeOverVerge`) 只在 `Role=desktop` 且 `RoleReason=user` 时跑: `Startup` 一次, `SetRole(desktop, confirm)` 一次; 默认得来的桌面代理不碰后装的 Verge。
  `FollowDataPlane` 不再调 `Startup`, 只对齐系统代理。
- `PUT /role {role, confirm}`: 切到桌面代理且 `status.role.takeover` 非空时没 confirm 回 409 `confirmation_required`。

## Alternatives considered

- **什么都不做 (`HX_PXY_VERGE_TAKEOVER=off`).** 最强理由: 现成开关, 零代码。否决: 只关接管, TUN 开关, 系统代理, 绑网卡和抢 7897 照旧; 环境变量用户看不见也切不了。
- **复用现有 foreign_tun 共存, 不加角色.** 最强理由: 外来 TUN 在时数据面已经让路。否决: 只看 TUN, Verge 只开系统代理时 hx-pxy 仍会写系统代理和接管; 用户没法表达 "我只要服务"。
- **角色做成两个可执行文件或两个 systemd unit.** 最强理由: 隔离彻底。否决: Agent/MCP, 订阅, 测速与客户端 API 两边都要, 重复部署; 一个设置位就够。
- **每次检测到 Verge 都自动切服务角色.** 最强理由: 永远不打架。否决: 用户明确选了桌面代理时应接管; 只对未定角色的安装自动选。

## Consequences

- 装着 Verge 的机器升级后落到服务角色: TUN 与系统代理停用 (开关保留), 混合端口可能从 7897 变到 17897 附近, `/status.ports` 报实际端口。
- 服务角色下桌面上网完全是 Clash Verge 的事; hx-pxy 的监听器与 entry 走系统路由 (经 Verge 的 TUN)。

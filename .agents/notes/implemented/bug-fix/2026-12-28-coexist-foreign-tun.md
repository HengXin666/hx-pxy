# Agent Note: 别的 TUN 接管默认路由时客户端数据面让路, 状态报实际端口

Status: implemented

Decision-ID: coexist-foreign-tun

## Code

- `internal/dataplane/mihomo/compiler_client_coexist.go`
- `internal/clientprofile/status_facts.go`

## Problem

2026-12-28 机主改用 Clash Verge (TUN 开, 设备 `Meta`, 默认 fake-ip 198.18.0.1/16, 劫持任意 :53, 占 12333/2333/2334)。
hx-pxy 0.3.15 的 TUN 已因 `foreign_tun` 让出, 但:

- `/api/v1/client/status` 报 `ports.mixed=12333`, 而它的 Mihomo 因端口被占挪到了 12334/2335/2336
  (`degradeTakenPorts`)。GUI 的升级看门狗, 站点测试, 复制代理命令和系统代理都按 12333 走, 实际打到 Clash 上。
- Mihomo 文档带 `interface-name: wlo1`: `/dns/query` 与 DIRECT 测速都超时。主机上 `dig @223.5.5.5` 拿到 Clash 的
  fake-ip 198.18.9.153, `-b 192.168.5.189` 才拿到真实地址: Clash 劫持了 DNS, 绑在物理网卡上的拨号把 fake-ip 发到局域网。
- 两边 fake-ip 池都是 198.18.0.1/16, 经我们端口去往 Clash fake-ip 的连接会被当成我们池里的地址。

## Decision

- 编译 (`Compiler.coexistWithForeignTUN`): 有客户端层, 客户端 TUN 没开 (关着或已让出), 且 `foreignTUNs()` 非空时,
  删掉 `interface-name`, DNS `enhanced-mode` 改 `redir-host` (`normal` 保留), 去掉所有 `fake-ip-*` 键; 结果写进
  `Compiled.Coexist` (原因, 外来设备, 跳过的网卡, DNS 模式, 去掉的 fake-ip 范围)。其余情况文档逐字节不变。
- 数据面: 接受后 `recordCoexistLocked` 记进 `Status.Coexist`, 进入 / 退出共存各打一条日志; 看护者
  `reconcileWithheldTUNLocked` 在客户端 TUN 关着时发现共存状态与主机不符 (`coexistStaleLocked`) 就重新应用一次, 计入 tunRetries 窗口。
- 端口: `Manager.ClientStatus` 从 `ActiveListeners` 读 `client-mixed/socks/http` 的实际端口 (`DataplanePorts`); 兜底的
  last-known-good 文档的顶层端口也带上这些 ID。`/status` 的 `ports.mixed/socks/http` 报实际端口, `ports.configured` 报设置值,
  `dataplane.coexist` 报共存原因。系统代理的写入, 读回与诊断用 `servedMixedPort` (实际端口, 没在跑时用设置值)。

## Update 2026-12-29 (#171)

服务角色 (`Document.Service`) 不论有无外来 TUN 都按共存出文档, `Coexist.Reason` = `service_role`, 另去掉 `dns.listen` / `iptables` / `ebpf` / `routing-mark`;
`coexistStaleLocked` 对它恒 false。见 `2026-12-29-service-role.md`。

## Alternatives considered

- **什么都不做, 让用户自己关掉一边.** 最强理由: 一台机器只该有一个代理客户端 (`docs/CLIENT.md`), 共存不是目标形态。
  否决: 机主正是在这种状态下测试和迁移, hx-pxy 的状态误导 GUI (看门狗经 Clash 判定升级成功), DIRECT 全超时。
- **复用现有: 只换一个不重叠的 fake-ip 范围 (如 198.20.0.1/16), 保留 `interface-name`.** 最强理由: 改动最小, fake-ip 语义保留。
  否决: 超时的根因是 Clash 劫持 DNS 返回它的 fake-ip, 绑网卡的拨号无论我们的池在哪都送不到; 没有我们的 TUN 时 fake-ip 池本来没人用。
- **共存时去掉整个 DNS 模块, 用系统解析.** 最强理由: 最彻底地不和对方争。否决: 丢掉订阅里的 nameserver-policy 等配置, 改动面大于问题。
- **状态里保留设置值, 另加 `ports.bound`.** 最强理由: 字段语义不变。否决: 所有消费者 (GUI, 灵动岛, MCP) 都把 `ports.mixed` 当作
  "往哪连", 加新字段要全部改; 设置值另有 `GET /settings` 与新的 `ports.configured`。

## Consequences

- 共存时 DIRECT 与节点连接再经对方的 TUN 出去, 由对方的规则决定; GEOIP 规则看到的是对方的 fake-ip。
- 外来 TUN 出现 / 消失后最多一个看护周期 (默认 15 秒) 才切换。
- 端口在运行中挪动后, 系统代理要到下一次写入 (开关, 启动, 数据面恢复服务) 才跟上; 之前 `systemProxy.applied` 如实为 false。
- hx-pxyd 自己的入口路由器 (`entry.Router.SetEgressInterface`) 仍绑出口网卡, 不在本决策范围。

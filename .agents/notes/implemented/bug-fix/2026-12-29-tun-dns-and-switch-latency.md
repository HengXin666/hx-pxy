# Agent Note: TUN 的 resolved DNS 由 hx-pxyd 子进程设置, 开关显示目标状态, 退出等关 TUN 应答

Status: implemented

Decision-ID: tun-dns-and-switch-latency

## Code

- `internal/resolved/link.go`
- `internal/dataplane/mihomo/tun_link_dns.go`
- `cmd/hx-pxyd/tun_dns.go`

## Problem

#174, client 0.3.18 机主三条反馈, 全部有日志为证:

- 每次开 TUN 弹三张授权卡: Mihomo v1.19.29 的 sing-tun v0.4.21 在 TUN 启动时 exec `resolvectl domain|default-route|dns`,
  关闭时同步 `resolvectl revert`。polkit 的 subject 是 `/usr/bin/resolvectl`, HX-ArchGuard 的 `hx-pxy-dns` 信任条目只认
  数据目录的 mihomo / hx-pxyd, 从未命中; `resolve1.set-*` 属高风险, 不进「总是允许」, 于是每轮三张卡都要手点。
  带文件能力的 mihomo / hx-pxyd 不可 dump, 同 uid 的 agent 读不到它们的 `/proc/<pid>/exe`, 直接由它们发 D-Bus 也匹配不上。
  setcap 本身没有反复: 二进制在稳定路径, 能力一直在。
- 开关卡: `PUT /tun` 是一次完整 Apply (1.5–3.2 s); QML 点下后立刻把开关绑回旧状态, 应答前看着没反应, 连点产生被拒的 PUT。
- 退出: `restoreNetwork` 对两个 PUT 各给 3 s, 关 TUN 用了 3168 ms, `systemctl --user stop` 落在 Apply 中途; 期间窗口卡在
  GUI 线程上。

## Decision

- `WithTUNLinkDNS` (客户端形态, 能找到 `setpriv` 时): Mihomo 以空 `PATH` 运行, sing-tun 找不到 resolvectl, 启停都不碰
  resolved; 受管 TUN 就绪 (`waitReadyLocked`) 后 `tunLinkDNS` 在自己的 goroutine 里跑
  `setpriv --no-new-privs -- <hx-pxyd> tun-dns hx-pxy-tun`, 每个 TUN 链接 (ifindex) 成功一次即止, 失败下次就绪再试,
  Close 取消并等待。更正 (0.3.19, 按 VM 证据推断, 未直接确认): 子进程实际仍带 CAP_NET_ADMIN (no_new_privs 只挡
  exec 时新增的文件能力, 不清掉继承的能力), systemd-resolved 对带 CAP_NET_ADMIN 的调用者直接放行, 不走 polkit;
  VM 里从启动到退出 polkit / 授权代理请求为 0, 并没有用到 ArchGuard 的 `hx-pxy-dns` 条目。TUN 撤掉时链接消失, resolved 自己忘掉设置, 代替 revert。
- `tun-dns` 子命令用 `internal/resolved` 的最小 D-Bus 客户端 (EXTERNAL 认证, Hello, 带
  ALLOW_INTERACTIVE_AUTHORIZATION 的方法调用) 依次调 `SetLinkDomains(~.)`, `SetLinkDefaultRoute(true)`, `SetLinkDNS`,
  DNS 取 TUN 自身地址的下一个 (与 sing-tun 相同, 默认 198.18.0.2)。
- Qt: `SwitchOp` (pending, target) 让系统代理与 TUN 开关在 PUT 期间显示目标状态并丢弃重复点击, 卡片与托盘共用。
- 退出: 先藏窗口与托盘图标, `restoreNetwork` 等两个 PUT 都应答 (上限 10 s) 再停单元。

## Alternatives considered

- **什么都不做 / 让机主在卡片上点「总是允许」。** 最强理由: 零改动。否决: `resolve1.set-*` 是高风险, ArchGuard 不记忆,
  每次 TUN 启动仍是三张卡。
- **复用现有: 给 trust.toml 加 `/usr/bin/resolvectl` 请求者。** 最强理由: 一行配置。否决: 等于信任任何进程跑 resolvectl
  改 DNS, 也超出现有信任规则; 任务要求不新增静默批准。
- **升级 Mihomo, 用 `tun.dns-mode: disabled` 关掉 sing-tun 的 resolvectl。** 最强理由: 上游开关, 不靠 PATH。否决为这一步:
  v1.19.29 没有这个键, 换内核版本牵动面大; 换版本后可改用它, 本机制不变。
- **hx-pxyd 主进程直接发 D-Bus。** 最强理由: 不用子进程。否决: 它带 CAP_NET_ADMIN, agent 读不到 exe, 照样出卡。
- **用 godbus。** 最强理由: 成熟库。否决: 只需三个调用, 标准库 200 行可测, 不加依赖。
- **不设 resolved, 只靠 dns-hijack。** 最强理由: 什么权限都不要。否决: 局域网段在 route-exclude 里, 发往路由器 DNS 的
  查询不进 TUN, fake-ip 与按域名分流失效。

## Consequences

- hx-pxyd 带 CAP_NET_ADMIN 时 (开 TUN 的一次性授权已给), TUN 开关不再弹卡, 与 ArchGuard 无关 (推断, 见上); 没有 setpriv 时回到旧行为 (Mihomo 跑 resolvectl)。
- 旧版 hx-pxyd 起的 Mihomo 被新版接管时仍带旧 PATH, 直到它下次重启。
- 关 TUN 和退出不再等 `resolvectl revert` 的授权。

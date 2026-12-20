# Agent Note: 只有接管默认路由的外来 TUN 才算冲突, 其余共存并留在我们的 TUN 路由之外

Status: implemented

Decision-ID: coexisting-host-tuns

## Code

- `internal/dataplane/mihomo/tun_devices.go`

## Problem

#51 R12。任何 up 的 `IFF_TUN` 设备都算外来 TUN: `tailscale0` (Tailscale) 和只推几个网段的 OpenVPN `tun0` 也是 TUN,
于是客户端 TUN 被拒 (`foreign_tun`), 已开的 TUN 在下一次 Apply 被编译悄悄关掉 (#49 的让出逻辑), 出口 `auto`
还会把受管 Mihomo 钉到物理网卡上, tailnet 地址反而连不上。Tailscale 的规则 (表 52) 只接管 tailnet 网段,
和 mihomo 共存是常见用法。

## Decision

- 领域分类 `tunRole`: `tunOurs` (`hx-pxy-tun`), `tunConflicting`, `tunCoexisting`; `classifyHostTUNs` 给每个 up 的 TUN 定角色,
  `hostTUNs.conflicting()` 与 `hostTUNs.coexistingRoutes()` 是唯一出口。sysfs 判 TUN (`upTUNDevice`, 原 `tunDevicePresent`) 不变。
- 冲突 = 接管默认路由: 在某张 "被查询" 的表里, 出口为该设备的 unicast 路由合起来覆盖 IPv4 空间或 IPv6 全球单播 (2000::/3)
  至少一半 (`takeoverShare`)。被查询的表 = main, 加上任一 `ip rule` 以 lookup 动作指向的表。这样 0/0, OpenVPN
  redirect-gateway def1 的 0/1 + 128/1, Mihomo TUN 的 "0/0 减 route-exclude-address", Tailscale exit node 的表 52 默认路由
  都算冲突; Tailscale 只有 peer /32 与 MagicDNS 的表 52, 分流 OpenVPN 的 10.8.0.0/24 算共存。
- 不按 issue 字面 "有指向非 main 表的全量 ip rule 就算冲突": Tailscale 自己就有 `5270: from all lookup 52`;
  而 Mihomo 的 lookup 规则都带 `iif` 选择器, 不是全量。看表里路由的覆盖面才把两者分开。
- 规则与路由用 rtnetlink dump 读 (`host_routing_linux.go`, 与 TUN 绕过共用 `netlinkRequest`), 普通用户即可;
  只有出现我们以外的 TUN 时才读。读不到 (非 Linux, netlink 出错) 时所有外来 TUN 按冲突算, 保持旧行为这一安全侧。
- 共存 TUN 在被查询表里的网段 (去掉默认大小, link-local, 组播, 被包含的前缀, 最多 256 条) 并进客户端 TUN 的
  `route-exclude-address`, 不论两边规则先后都不进我们的 TUN。
- 同一分类驱动三处: TUN 可用性 (`foreign_tun` 只列冲突的), 编译时的 TUN 让出 (`Compiler.foreignTUNs`), 出口 `auto`
  (只有冲突 TUN 才钉网卡; 共存 TUN 的网段要能经它出去)。`Compiler.hostTUNs` 由 Manager 设置 (manager.go 一行)。

## Alternatives considered

- **什么都不做 / 复用现有方案: 任何 up 的 TUN 都算外来。** 最强理由: 永远不会和别的 TUN 抢路由。
  否决: 开着 Tailscale 就用不了客户端 TUN, 而两者本来互不干扰; 出口还被钉死, tailnet 不通。
- **按设备名白名单 (`tailscale0`, `tun0`)。** 最强理由: 简单, 无需读路由。否决: OpenVPN 同名设备既可能全量也可能分流,
  Tailscale 开 exit node 后确实接管默认路由, 名字说明不了行为。
- **只看 0/0 路由。** 最强理由: 规则直白。否决: Mihomo 带 route-exclude-address 时表里没有 0/0, 而是一组拆开的前缀;
  OpenVPN def1 也没有 0/0。
- **用 `ip` 命令解析文本。** 否决: 依赖 iproute2 在 PATH 和输出格式; 仓库已有 rtnetlink 读写。

## Consequences

- Tailscale (无 exit node) 与分流 VPN 开着时客户端 TUN 可用且保持开启, tailnet 网段留在系统路由。
- 状态 API 不变: `foreignTun` 只列冲突的 TUN, 共存 TUN 不上报 (需要时再加字段)。
- 冲突判定有 netlink dump 的开销, 只在有外来 TUN 时发生; 状态轮询与看护每次都会读一次。

## Testing

`internal/dataplane/mihomo/tun_devices_test.go`: sysfs + 规则/路由夹具覆盖 Tailscale 只有表 52 (共存),
exit node (冲突), Meta 带表 2022 规则 (冲突), Meta 的表没有规则 (共存), OpenVPN def1 (冲突), 分流 OpenVPN (共存),
IPv6 全球单播接管 (冲突), 路由读不到 (全部冲突), 只有我们的 TUN (不读路由)。`TestTailscaleCoexistsWithTheClientTUN`
端到端: `tun.available=true`, 编译后 TUN 开着且 `route-exclude-address` 含 tailnet 网段, 出口 `auto` 为空;
Meta 时出口绑 `wlo1`。`host_routing_linux_test.go` 校验 rtmsg / fib_rule_hdr 解析, 并在本机真实 dump 一次。
本机待验: 真 Tailscale (含 exit node 开关) 与 Verge 并存时的判定。

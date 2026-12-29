# Agent Note: 客户端 TUN 只覆盖 hx-pxy 必须拥有的键, 其余沿用 profile, 默认 MTU 1500

Status: implemented

Decision-ID: client-tun-keeps-profile-keys

## Code

- `internal/dataplane/mihomo/compiler_client_tun.go`

## Problem

#51 R18。编译客户端文档时用一个新 map 整块替换 `document["tun"]`, profile 里的 `mtu`, `stack`, `route-exclude-address`,
`inet6-address` 全被丢掉; 没设 MTU 时 sing-tun 用 9000 (mihomo `listener/sing_tun/server.go`), 经代理的大包都要再拆;
Clash Verge 默认 1500。profile 为某个网段 (例如 100.64.0.0/10) 写的排除也失效。

## Decision

- `clientTUNBlock` 从 profile 的 `tun` 出发: hx-pxy 拥有 `enable`, `device` (`hx-pxy-tun`), `auto-route`,
  `auto-detect-interface` 与全部 `iproute2-*` (自有表 2468 / 规则 9100, profile 的 `iproute2-*` 丢弃);
  `auto-detect-interface` 也归 hx-pxy, 因为出口 `auto` 在只有我们的 TUN 时不写 `interface-name` (#51 R10), 靠它跟随默认网卡。
- 并集: `route-exclude-address` (hx-pxy 的私有网段减去规则送代理的网段, 再并 profile 的), `exclude-interface` (libvirt 网桥),
  `exclude-uid` (65534), `dns-hijack` (至少 `any:53`, fake-ip 劫持靠它)。共存 TUN 的网段在编译末尾再并入 (#51 R12)。
- 其余键全部沿用 profile, `auto-redirect` 也是; profile 没写时 `mtu: 1500`, `stack: system`, `auto-redirect: false`, 和 Clash Verge 的 TUN 一样 (#156)。
  只是对齐: Verge 的 `system` 栈下经 TUN 的 UDP 7844 同样查不到进程 (2026-12-29 Verge `/connections`), 进程规则本来就管不住 UDP。
- `strict-route` 由 hx-pxy 拥有, 固定为 false: 绕过路由 (8990), 绑网卡地址的套接字和排除的虚拟机/局域网路径都要求流量能走 TUN 之外。
  `auto-redirect` 不影响这些: 没有 `route-address-set` / `route-exclude-address-set` 时 sing-tun 的 nft 输出链只重定向 `oifname` 为 TUN 的包,
  也就是 ip 规则已经送进 TUN 的那些 (sing-tun `redirect_nftables.go`); 有这两项时进入标记模式, 输出链按网段集合重定向, 8990 的地址会先进 Mihomo,
  再由绕过域名的 `DOMAIN-SUFFIX,...,DIRECT` 直连, 仍不经代理, 只是不再独立于数据面。

## Alternatives considered

- **什么都不做 / 复用现有方案: 继续整块替换, 只补 `mtu: 1500`。** 最强理由: hx-pxy 完全掌控 TUN, 行为可预期。
  否决: 用户在 profile 里写的 MTU, 协议栈, IPv6 地址与排除网段仍被静默丢弃, 和 Verge 行为不一致。
- **profile 的值全部优先, hx-pxy 只补缺。** 最强理由: 最大限度尊重订阅。否决: profile 写 `device: Meta` 或
  `iproute2-table-index: 2022` 会让我们的 TUN 和 Verge 抢表与设备名, 正是 #49 修掉的问题; 关掉 `auto-route` 则 TUN 名存实亡。
- **排除列表以 profile 为准。** 否决: 局域网, 虚拟机和 libvirt dnsmasq 的排除是客户端 TUN 正确工作的前提, 不能被 profile 去掉。

## Consequences

- profile 写的 `stack: gvisor`, `auto-redirect: true` 等会生效, 行为随 profile 变化; 这和 Verge 一致。
- 状态里报告 IPv6 是否进 TUN (issue 中的附带项) 没有做。

## Testing

`internal/dataplane/mihomo/compiler_client_tun_test.go`: profile `tun` 写 `mtu: 1400`, `stack: gvisor`, `inet6-address`,
`route-exclude-address: [100.64.0.0/10, 192.168.0.0/16]`, `exclude-uid`, `exclude-interface`, `dns-hijack`, 冲突的
`device` / `iproute2-*` / `enable: false`, `auto-redirect: true`: 拥有的键是 hx-pxy 的, 其余保留, 排除列表为并集且不重复, 并用本机 `mihomo -t` 校验;
profile 不写 `tun` 时 `mtu=1500`, `stack=system`, `auto-redirect=false` (`TestClientTUNDefaultsMatchClashVerge`)。

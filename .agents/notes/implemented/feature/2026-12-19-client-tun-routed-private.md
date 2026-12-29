# Agent Note: 客户端 TUN 只把没被规则送去代理的私有网段留给系统路由

Status: implemented

Decision-ID: client-tun-routed-private

## Code

- `internal/dataplane/mihomo/compiler_client_tun_routes.go`

## Problem

用户原话: 「你这个规则根本就没路由生效啊 …… 我们不是有 WOA 的规则去给我路由到 VM 里面去吗? 咋没生效?」
配置里有 `IP-CIDR,10.0.0.0/8,IOA-VM,no-resolve`, 但客户端 TUN 写死 `route-exclude-address` 含 `10.0.0.0/8`,
发往 10.x 的包走系统路由直接从物理网卡出去, 根本进不了 TUN, 规则永远匹配不到。

## Implementation

- `internal/dataplane/mihomo/compiler_client_tun_routes.go` (`tunRouteExcludes`, `subtractPrefix`)
- `docs/CLIENT.md` §3

## Decision

- 默认排除的私有网段 (10/8, 172.16/12, 192.168/16, 回环, 链路本地, ULA) 减去所有目标不是 DIRECT 的 `IP-CIDR` / `IP-CIDR6` 规则网段,
  按最少前缀拆分后写进 `route-exclude-address`。规则送去代理的网段进 TUN, 其余私有网段 (LAN, Docker, 本机虚拟机) 仍走系统路由

- 客户端不加 `sniffer`, 订阅写了才有, 和 Clash Verge 一样 (#156)。曾经在订阅没写时打开嗅探 (TLS / HTTP / QUIC, `parse-pure-ip`, `override-destination`),
  为的是火狐 DoH (`network.trr.mode=3`) 按 IP 连接时 example.com 规则也能命中 (用户原话: 「为什么我本机的火狐浏览器它不会去走这个?」);
  但 `override-destination` 让 443 / 8443 / 80 上按 IP 去的连接改按嗅探到的域名重新解析再连, DIRECT 也一样, 和 Verge 的行为不同;
  主人在 Verge (不嗅探) 下一切正常, 换成 hx-pxy 的 TUN 后 hxoa 掉线, 对齐时一并去掉。按域名分流火狐 DoH 的连接改由订阅自己写 `sniffer`, 或关掉火狐 DoH

## Alternatives considered

- **什么都不做 / 复用现有: 让用户自己在增强里改 tun。** 最强理由: 不动编译器。否决: 客户端的 tun 段由守护进程生成, 用户改不到; 规则写了却不生效是错的
- **不排除任何私有网段。** 最强理由: 最简单, 一切交给规则。否决: Docker 网桥, 本机虚拟机和局域网会被吸进 TUN, 之前的 KVM 回环就是这样出的
- **按本机网卡上的直连网段排除。** 最强理由: 最贴近实际拓扑。否决: 编译时读本机网卡让配置随环境漂移, 且网卡上没有的私有网段被规则送 DIRECT 时仍要进 TUN 走一圈

- **改火狐设置关掉 DoH。** 最强理由: 根因在浏览器。现为建议的做法之一: 客户端不再注入嗅探, Chrome 的安全 DNS 等同样只按 IP 规则分流
- **保留注入的嗅探, 只关 `override-destination` / `parse-pure-ip` 并跳过 7844 与 DIRECT。** 最强理由: 改动最小。否决: 火狐 DoH 的连接是纯 IP, 不开 `parse-pure-ip` 就不嗅探, 保留它也救不回原来的用途, 只剩与 Verge 不同的行为

## Consequences

- 规则里有 `IP-CIDR,10.0.0.0/8,<代理>` 时, 本机发往任意 10.x 的流量都按规则走; 若本机同时有 10.x 的直连网段, 需要另写一条更早的 DIRECT 规则
- 排除列表随规则变化, 改规则会让 TUN 路由变化

- 订阅自己写了 `sniffer` (含关闭) 时以订阅为准; 没写时没有嗅探

## Testing

- `go test ./internal/dataplane/mihomo -run TUNRouteExcludes`
- 本机热更新后 `ip route get 10.20.30.40` 从 `dev wlo1` 变为 `dev hx-pxy-tun`
- `TestClientTUNLeavesTheSnifferToTheProfile`: 订阅没写时文档里没有 `sniffer`, 写了 (含关闭) 原样保留

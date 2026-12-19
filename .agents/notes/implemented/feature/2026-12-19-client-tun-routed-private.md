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

- 订阅没写 `sniffer` 时, 客户端 TUN 打开嗅探 (TLS / HTTP / QUIC, `parse-pure-ip`, `override-destination`)。用户原话: 「为什么我本机的火狐浏览器它不会去走这个?」火狐开着 DoH (`network.trr.mode=3`), 直接按 Cloudflare 解析出的 IP 连接, 绕过 fake-ip, 规则只看到 IP, example.com 规则匹配不到。嗅探从 SNI 还原域名后规则照常命中, 目标也换回域名, IOA-VM 拿到的是域名

## Alternatives considered

- **什么都不做 / 复用现有: 让用户自己在增强里改 tun。** 最强理由: 不动编译器。否决: 客户端的 tun 段由守护进程生成, 用户改不到; 规则写了却不生效是错的
- **不排除任何私有网段。** 最强理由: 最简单, 一切交给规则。否决: Docker 网桥, 本机虚拟机和局域网会被吸进 TUN, 之前的 KVM 回环就是这样出的
- **按本机网卡上的直连网段排除。** 最强理由: 最贴近实际拓扑。否决: 编译时读本机网卡让配置随环境漂移, 且网卡上没有的私有网段被规则送 DIRECT 时仍要进 TUN 走一圈

- **改火狐设置关掉 DoH。** 最强理由: 根因在浏览器。否决: 只修一个浏览器, Chrome 的安全 DNS 和其他自带 DoH 的程序照样绕过; 嗅探对所有程序生效

## Consequences

- 规则里有 `IP-CIDR,10.0.0.0/8,<代理>` 时, 本机发往任意 10.x 的流量都按规则走; 若本机同时有 10.x 的直连网段, 需要另写一条更早的 DIRECT 规则
- 排除列表随规则变化, 改规则会让 TUN 路由变化

- 订阅自己写了 `sniffer` (含关闭) 时以订阅为准

## Testing

- `go test ./internal/dataplane/mihomo -run TUNRouteExcludes`
- 本机热更新后 `ip route get 10.20.30.40` 从 `dev wlo1` 变为 `dev hx-pxy-tun`
- 本机加嗅探后, 按 IP 连 43.159.158.141 且 SNI 为 km.example.com 的连接命中 `DomainSuffix example.com` 走 IOA-VM

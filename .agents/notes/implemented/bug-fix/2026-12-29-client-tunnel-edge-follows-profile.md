# Agent Note: cloudflared 不再有直连进程规则, 隧道边缘按订阅的规则走

Status: implemented

Decision-ID: client-tunnel-edge-follows-profile

## Code

- `internal/dataplane/mihomo/compiler_client.go`

## Problem

#156。主人开 Clash Verge TUN 时本机与 hxoa 都在线, 换成 hx-pxy 的 TUN 后掉线。#138 在客户端规则最前写死了
`PROCESS-NAME,hxoad,DIRECT` 与 `PROCESS-NAME,cloudflared,DIRECT`。本机三个 cloudflared 同名同路径:
直连连接器 (`--edge-bind-address <网卡地址>`), 代理连接器, 以及一个 `--protocol quic` 的连接器。进程规则分不开它们,
经 TUN 的 UDP 又查不到进程 (Verge 的 `system` 栈下也一样): QUIC 的 UDP 7844 落到订阅的 `CF-Tunnel`, TCP 7844 却被送 DIRECT。

只读对比 (2026-12-29, Verge 控制器 `/rules` `/connections`, hx-pxy `runtime/active.yaml`):

- Verge 没有 cloudflared 进程规则; 订阅的 `DOMAIN-SUFFIX,argotunnel.com` / `cftunnel.com`, `IP-CIDR,198.41.192.0/24` / `198.41.200.0/24`,
  `IP-CIDR6,2606:4700:a0::/44` / `2606:4700:a8::/44` 送 `CF-Tunnel`; 代理连接器的 TCP 与 QUIC 的 UDP (进程名为空) 都按 IP-CIDR 命中它
- 直连连接器的连接一条都不在 Verge 的连接表里: sing-tun 非严格路由只把源地址为 `0.0.0.0` 或 TUN 地址的本机包送进 TUN
  (`tun_linux.go` 的 `iif lo` 规则), 绑网卡地址的套接字走 main 表; hx-pxy 用同一个 sing-tun, `strict-route` 固定为 false, 行为相同
- 绑网卡地址直连探测: Cloudflare 443 (aioa, botark) TLS 约 0.4 s; TCP 7844 能连上, 但直连连接器日志里间歇
  `dial tcp <网卡地址>:0->198.41.192.7:7844: i/o timeout`, 边缘在 lax/sjc; 经 `CF-Tunnel` 的连接器稳定在 sin

## Decision

- 只保留 `PROCESS-NAME,hxoad,DIRECT` (紧跟 hx-pxyd 规则, 在所有订阅规则之前): 换节点或节点挂掉不切断 hxoad; 直连 443 可达
- cloudflared 不加进程规则: 直连连接器靠绑网卡地址绕过 TUN, 不依赖 Mihomo; 代理连接器与 QUIC 连接器按订阅的规则出去, 与 Verge 相同
- 不在内置规则里复制 Cloudflare 边缘网段: 订阅已经把它们放在自己规则的前面 (主人订阅第 44 到 49 条), 内置规则之后只有 hx-pxy 自有入站的规则,
  复制一份只能写死订阅里的组名 `CF-Tunnel`, 换订阅就编译失败

## Alternatives considered

- **什么都不做 / 复用现有: 保留 `PROCESS-NAME,cloudflared,DIRECT`。** 最强理由: 任何节点挂掉都切不断隧道。否决: 同名的三个连接器分不开,
  代理连接器 (TCP) 被送去不稳定的直连 7844, QUIC 连接器的 UDP 却进了代理, 同一类流量按进程名查不查得到分两路; Verge 下正常的那套是按订阅走
- **按目标送 DIRECT: 内置 `IP-CIDR,198.41.192.0/24,DIRECT` 等。** 最强理由: 隧道不依赖任何节点。否决: 直连 7844 在这个网络间歇超时,
  代理连接器正是为此而设; 直连已经由绑网卡地址的连接器承担
- **内置边缘规则送 `CF-Tunnel`。** 最强理由: 订阅改了顺序也不怕。否决: 写死订阅的组名, 订阅没有这个组时整份文档被 Mihomo 拒绝
- **按源地址 `SRC-IP-CIDR,<网卡地址>/32,DIRECT`。** 最强理由: 只认直连连接器。否决: 这些套接字根本不进 TUN, 规则不会被用到, 网卡地址还会变

## Consequences

- 代理连接器的可用性随订阅里 `CF-Tunnel` 选中的节点; 节点挂掉时由直连连接器撑住 hxoa
- 别的程序若也绑网卡地址, 同样不进 TUN (与 Verge 相同)

## Testing

`internal/dataplane/mihomo/compiler_client_test.go`: `TestClientRulesLeaveTheTunnelEdgeToTheProfile` (订阅的 `CF-Tunnel` 规则前没有 cloudflared 规则,
hxoad DIRECT 在订阅规则前, `mihomo -t` 通过), `TestCompileMergesClientDocument` 与 `TestMergeClientRulesKeepsOnlyInboundScopedRules` 的规则顺序

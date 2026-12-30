# Agent Note: 泄露检测与严格模式

Status: implemented

Decision-ID: client-leak-check-strict-mode

## Code

- `internal/clientprofile/leak_check.go`
- `internal/dataplane/mihomo/compiler_client_strict.go`
- `internal/api/client_leak.go`
- `client/qt/src/core/leak_check.cpp`

## Problem

Issue #165。Claude 一类服务会对照出口 IP, DNS 解析器, WebRTC/STUN 看到的地址, IPv6 与时区。#158 的 TUN (对齐 Clash Verge)
有几条静默直连: Mihomo 对 UDP 在节点不支持 UDP 时跳过规则, 循环结束落到内置 DIRECT (tunnel.go `match`), QUIC/STUN 直连,
WebRTC 露出真实 IP; TUN 不带 inet6 地址时主机的 IPv6 走 main 表; DNS 上游从网卡直连, TCP 53 不劫持。用户看不到这些,
也没有一键堵住的办法。机主 12-29 23:18 补充: hx-pxy 与 Clash Verge 并存不碰它, 严格模式只在 hx-pxy 当桌面代理时生效,
泄露检测在 Clash 占着 TUN 时也要能只读地跑。

## Decision

- 设置: `Settings.StrictMode {enabled, ipv6: block|proxy}` (`strict_mode.go`), `PUT /api/v1/client/strict-mode`,
  `/status.strictMode` 回显。`StrictMode.Active(tun)`: 只有开关打开且这次编译 hx-pxy 自己的 TUN 打开时才生效;
  别的 TUN 在时编译器本来就让出 TUN (`document.TUN=false`), 所以严格模式随之不生效
- 编译 (`compiler_client_strict.go`, 在客户端合并的最后一步): `tun.strict-route: true`, `dns-hijack` 加 `tcp://any:53`,
  缺 `inet6-address` 时加 sing-tun 默认的 `fdfe:dcba:9876::1/126`; `dns.respect-rules: true`, 缺
  `proxy-server-nameserver` 时依次取 `default-nameserver` / `nameserver` / 223.5.5.5, 119.29.29.29 (Mihomo 要求);
  规则表终结 MATCH 之后追加 `NETWORK,UDP,REJECT` (只有被跳过的 UDP 走得到); `ipv6: block` 时顶层与 DNS `ipv6: false`
  并在 hxoad 规则后插 `IP-CIDR6,::/0,REJECT,no-resolve`, `proxy` 时 `ipv6: true`。hx-pxyd / hxoad 两条进程规则仍在最前。
  关时不进任何分支, 单测逐字节比较 (`TestStrictModeOffKeepsTheDocument`)
- 检查 (`POST /api/v1/client/leak-check`) 完全只读: 不分配端口, 不应用文档, 不改路由, 一次一个 (`leak_check_busy`)。
  静态审计 (`leak_audit.go`) 读组合后的 profile 与开关; 实测 (`leak_probe.go`) 是守护进程自己的 TCP / IPv6 / STUN 出口
  (hx-pxy 的 TUN 下 hx-pxyd 按规则 DIRECT = 真实出口基线; Clash 的 TUN 下 = Clash 给普通程序的路径), UDP connect 只查
  内核路由, `hx-diag` 已存在时经它取 `claude.ai/cdn-cgi/trace` 得代理出口与规则链, 数据面解析器查 `whoami.akamai.net`,
  连接表里 UDP 落到 DIRECT 的程序, 系统时区 (zone1970.tab 映射国家) 对出口国家。`foldLeakCheck` 是纯函数, 给出六跳路径
  app → tun → rule → group → node → exit, 每跳取挂在它上面最坏的 finding
- 全链路 (#189, 机主 12-30 21:17: 全协议可代理, 无 WebRTC/DNS/UDP/IPv6 泄露, 可视化): `hx-diag` 改为 `udp: true`
  (机主同意的一次 apply), 检查经它做 SOCKS5 UDP ASSOCIATE 发一个 STUN (`leak_udp.go`), 连接表按本地 UDP 地址找到这条流的
  规则与链: 经节点 / 落直连 (节点不支持 UDP, Mihomo 跳过后内置 DIRECT) / 被拒 (严格模式) 三种结论, 节点的 `udp` 标志取自
  `/groups` 成员。`leak_protocols.go` 加 `protocols`: TCP, UDP (WebRTC), QUIC, DNS, DoH/DoT, IPv6 每行 规则 → 组链 → 出口
  与最坏 finding; 新 finding `proxy_udp` `dns_system` (resolv.conf, resolved 存根时读它的上游) `doh_route` (dns.google,
  mozilla.cloudflare-dns.com, 1.1.1.1:853 静态匹配规则) `fingerprint` (提示: 经代理时 TCP 指纹是节点的)。没有 TUN 时
  代理出口与 STUN 出口不同即 `udp_exit` leak (系统代理只管 TCP, WebRTC 直连)。检查本身仍不分配端口; 入口没开时页面给
  「打开诊断入口并检测」(跑一次诊断, 用户点击才 apply)
- Qt: `LeakCheck` (C++, QML 里 `LeakCheck { backend: backend }` 创建, 不改 Backend) 与 `LeakPage.qml` (侧栏 高级 · 泄露检测,
  页 15): 链路图红点, 检查项 (泄露在前), 严格模式开关与 IPv6 拒绝/代理, 每进程路径。只调 hx-pxyd API
- 可视化 (#205): `leak_view.cpp` 把答复折成页面要画的三样, 纯函数可单测: 七张检查卡 (出口 IP, DNS, WebRTC, IPv6,
  QUIC/UDP, 时区, DoH; 取各自 finding 中最坏的定色, 附代理与直连的地址对照), 总览加每个协议一条链 (程序 → 入口 → 规则
  → 代理组 → 节点/出站 → 出口; UDP 漏在 DIRECT 那一跳, IPv6 漏在入口, 其余标在出口), 一个修复建议 (hx-pxy 的 TUN 有泄露
  且严格模式关 → 打开严格模式; 没有 TUN → 打开 TUN; 代理出口未测 → 打开诊断入口; 只剩时区 → 文字建议)。链路图与卡片
  是 HX-UI-Qt 0.10.0 的通用组件 `ChainFlow` 与 `CheckCard`。mock 的 `/leak-check` 按严格模式给出泄露或通过的结果,
  CI 截图 `leak` `leak-udp` `leak-fixed`

## Alternatives considered

- 什么都不做: 最强理由是 #158 刚和 Clash Verge 对齐, 改 TUN 有回归风险。否决: 静默直连是真实泄露, 用户无从察觉; 严格模式默认关且关时字节不变, 风险只落在主动打开的人身上
- 复用现有诊断 (`POST /diagnose`) 加几个阶段: 最强理由是已有 hx-diag 入口与连接表查找。否决: 诊断回答"慢在哪", 泄露回答"哪条路没走代理", 输入 (无 URL) 与判定完全不同, 合在一起两边的 verdict 都变含糊; 仍复用 `findDiagnoseConnection` 与入口
- 检查时自动分配诊断端口: 最强理由是第一次检查就能测代理出口。否决: 要应用一次新文档, 违背"检查只读"; 改为页面上用户点一下跑诊断。hx-diag 的 UDP 本身在 #189 打开 (机主同意): 只用连接表里真实程序的 UDP 当证据时, 没有程序正在发 UDP 就看不到节点带不带得了 UDP
- 用真 QUIC 握手测 HTTP/3: 最强理由是最直接。否决: 要引入 quic-go; QUIC 就是 UDP 443, 走的规则与 STUN 那一路相同, 由 UDP 结论推出
- 在 strict-route 之外逐规则判断节点是否支持 UDP 再改写: 最强理由是更精确。否决: 订阅提供者里的节点编译期看不到, 终结规则之后的 REJECT 用 Mihomo 自己的跳过语义, 一条规则覆盖全部情况

## Consequences

- 严格模式下节点不支持 UDP 的 QUIC 被拒, 浏览器退回 TCP; 走 MATCH,DIRECT 的 UDP 仍是用户自己的规则, 只报 warn
- strict-route 打开后 sing-tun 不让未匹配的流量回落 main 表; TUN 绕过 (8990 优先级规则), `route-exclude-address` 与 exclude-uid 仍由 sing-tun 自己处理, 需在机主机器上实测确认 (PR 记为未验证)
- 代理出口实测依赖已有的 hx-diag 入口; 没跑过诊断时该项 `skipped`
- hx-diag 带 UDP 后 Mihomo 在同一环回端口多绑一个 UDP 套接字; 升级后第一次编译的文档因此变一次 (一次 apply)
- 节点不支持 UDP 时不自动换到支持 UDP 的节点 (要动选择逻辑), 只报出并建议严格模式或换节点

# Agent Note: 客户端 TUN 按域名 / 网段 / UID 真正绕过

Status: implemented

Decision-ID: client-tun-bypass

## Code

- `internal/clientprofile/tun_bypass.go`
- `internal/dataplane/mihomo/tun_bypass_routes.go`
- `internal/api/client.go`
- `cmd/hx-pxyd/main.go`

## Problem

Issue #41「按进程/按域名真正绕过 TUN」。微信输入法语音 (`wxv-ime-voice`) 连 `wetype.weixin.qq.com`, 开着客户端 TUN 时
即便规则写 DIRECT, 连接也先进 TUN, 源地址是 198.18.0.1, 由 Mihomo 代拨; hx-pxy 每次热更新或重启都会断掉这些连接。
腾讯的 IP 经常轮换, 写死 IP 段不可行。要的是: 用户配置的列表真正不进 TUN (源地址是物理网卡地址), 并且绕过的连接
扛得住 hx-pxy 的热更新与重启。

## Implementation

- `internal/clientprofile/tun_bypass.go` (`TUNBypass`, `ParseTUNBypass`, `SetTUNBypass`); `model.go` 的 `Settings.TUNBypass`
  与 `Document.TUNBypass`, `compose.go` 透传; `service.go` 的 `Status.TUNBypass` 与 `TUNStatus.BypassReason`;
  `dataplane.go` 的 `TUNAvailability.BypassReason`
- `internal/api/client_routes.go` (`PUT /api/v1/client/tun-bypass`), `internal/api/client.go` (`ClientService.SetTUNBypass`)
- `internal/dataplane/mihomo/compiler_client_tun_bypass.go` (`prependTUNBypassRules`, `applyTUNBypass`, `bypassFakeIPFilter`);
  `compiler_client.go` 在 TUN 打开时调用; `compiler.go` 的 `Compiled.TUNBypassDomains`
- `internal/dataplane/mihomo/tun_bypass_routes.go` (路由守护: 状态, 对账, 状态文件), `tun_bypass_learn.go`
  (从活动连接学地址: `/connections` 匹配 + `/proc/net/tcp{,6}` 解析), `tun_bypass_routes_linux.go`
  (原始 rtnetlink RTM_GETRULE / RTM_NEWRULE / RTM_DELRULE), `tun_bypass_routes_other.go` (非 Linux 不运行);
  `manager.go` 的 `Manager.bypass` 与 `Apply` 成功后 `publish`; `tun_availability.go` 带出 `BypassReason`
- `cmd/hx-pxyd/main.go` 后台任务 `tun_bypass_routes` (所有者是进程的根 ctx, 退出即停)
- `client/qt/src/daemon/daemon_launcher.cpp` 一次 `pkexec setcap` 同时给 mihomo 与数据目录的 hx-pxyd 加能力
- `docs/CLIENT.md` §12, `docs/CLIENT_API.md` §3.1

## Decision

- 数据: 客户端设置 `tunBypass {domains, cidrs, uids}`, 在 API 边界规范化 (域名小写, 去掉 `+.` / `*.` / `.` 前缀,
  逐段校验; 网段 `netip.ParsePrefix` 后取掩码; UID 0..2^32-2; 各自去重排序; 上限 64 / 256 / 64)。域名是后缀匹配
- 编译 (只在 TUN 打开时): 域名进 `dns.fake-ip-filter` (`+.<域名>`; `fake-ip-filter-mode: rule` 时前插
  `DOMAIN-SUFFIX,<域名>,real-ip`; `whitelist` 时不加, 未列出的域名本来就拿真实 IP), 应用拿到真实 IP;
  规则表最前插 `DOMAIN-SUFFIX,<域名>,DIRECT` (来源 `client`), 兜住还进 TUN 的那部分; 网段追加进 `route-exclude-address`;
  UID 追加进 `exclude-uid` (65534 之后, 去重)
- 路由守护: Manager 拥有的后台任务, 每 15 秒及每次应用成功后, 经控制 socket 调 Mihomo 自己的 `GET /dns/query`
  查每个域名的 A / AAAA, 每个公网地址写 `to <ip>/32|/128 lookup main priority 8990 protocol 161`。8990 排在 Mihomo
  auto-route 的 9000+ 之前, 连接建立时内核就按 main 表选物理网卡与源地址, 之后与 Mihomo 无关, 所以热更新与重启都不断。
  protocol 161 (0xa1, iproute2 `rt_protos` 未分配) 加 priority 8990 是"自己的规则"的唯一标识, 别的规则一律不碰
- 自带 HTTPDNS 的应用 (实测 `wxv-ime-voice` 直连 101.91.29.17, Mihomo 的 `/dns/query` 只回 113.96.19.181): 每一拍还经控制
  socket 读 `GET /connections`, 对 `metadata.host` 或 `sniffHost` 落在绕过域名下 (后缀匹配, 同编译) 的连接, 用
  `sourceIP:sourcePort` 在 `/proc/net/tcp` 与 `/proc/net/tcp6` 里找本端地址相同的内核 socket, 它的对端就是应用真正拨的地址
  (嗅探器 override-destination 后 `destinationIP` 为空); `destinationIP` 非空且不在 198.18.0.0/15 时也直接用。
  学到的地址与 DNS 应答同样记 lastSeen, 同样过滤与保留。只有存在缺 `destinationIP` 的匹配连接时才读 `/proc`, 文件缺失即跳过
- 地址保留到最后一次出现在应答里 (或活动连接里) 后 24 小时; 状态 `{domain, addr, lastSeen}` 存 `<runtimeDir>/tun-bypass-routes.json`,
  重启后先读回。启动后第一次应用成功前不对账, 停止和重载时不清空, 所以 hx-pxyd 重启期间规则一直在
- 跳过 198.18.0.0/15 (fake-ip) 与私有地址 (TUN 本来就把私有网段留给系统路由), 避免把 fake-ip 钉到 main 表变成黑洞
- 没有 CAP_NET_ADMIN 时内核返回 EPERM, 记 `no_capability`, 经 `/status` 的 `tun.bypassReason` 报出, 下一拍再试, 不空转。
  Qt 客户端"开启 TUN"那一次 pkexec 授权同时给 hx-pxyd 加 `cap_net_admin=+ep` (`setcap` 一次接受多对 `caps file`)
- netlink 用 `golang.org/x/sys/unix` 手写三种消息, 在小接口 `ruleTable {List, Add, Del}` 后面, 测试用假实现;
  不引入 `vishvananda/netlink`

## Alternatives considered

- **什么都不做: 让用户写 `DOMAIN-SUFFIX,...,DIRECT`。** 最强理由: 现有规则已经能直连。否决: DIRECT 仍由 Mihomo 代拨,
  连接先进 TUN, 源地址是 198.18.0.1, 热更新与重启照样断, 正是 issue 抱怨的
- **复用现有: 只用 `route-exclude-address` 写网段。** 最强理由: Mihomo 自己维护, 零新代码。否决: 腾讯 IP 轮换,
  写死网段不是漏就是过宽; 改网段还要重载 Mihomo。网段仍保留为 `cidrs` 给 IP 固定的场景
- **按进程 (cgroup) 打 fwmark 走策略路由。** 最强理由: issue 标题就是按进程。否决: 包标记发生在 `connect()` 选定源地址之后,
  标记后改道只换出口不换源地址, 回包对不上; 要在建 socket 时就决定, 需要 cgroup BPF `sock_create` 钩子, 权限与复杂度
  都高一档, 暂缓, 在 `docs/CLIENT.md` §12 写明
- **用 Mihomo 的 `exclude-uid` / `include-package` 之类按进程排除。** 最强理由: 数据面原生支持。否决: Linux 上只有按 UID,
  输入法与用户其他程序同一个 UID; UID 级别照样作为 `uids` 提供
- **引入 `vishvananda/netlink`。** 最强理由: 现成, 字段齐全。否决: 只需要三种规则消息, 手写一百多行, 不多一个依赖
  (AGENTS.md「新依赖需说明必要性」)
- **由特权助手 `hx-pxy-netd` 写规则。** 最强理由: 守护进程不提权 (`docs/CLIENT.md` §3 的原设想)。否决: 助手还不存在,
  只为几条 ip rule 先造一个进程与协议; 给 hx-pxyd 一个 CAP_NET_ADMIN 文件能力与现有 mihomo 的授权同一次完成

## Consequences

- 自带 HTTPDNS 的应用连新地址时, 第一条连接仍进 TUN (按规则 DIRECT), 守护进程从它学到地址后, 之后的连接才绕过
- 域名的应答在缓存过期时可能换成新 IP: 应用抢先连上新 IP 时那一条连接仍进 TUN (按规则 DIRECT), 下一次查询后新连接才绕过
- 删掉一个绕过域名或关掉 TUN 时, 守护进程下一拍删掉对应的规则
- 内核低于 4.17 不支持 FRA_PROTOCOL: 列表里看不出自己的规则, 只会重复添加 (EEXIST 视为成功) 而不会删除
- hx-pxyd 带 CAP_NET_ADMIN 文件能力; AppImage 自更新换了 hx-pxyd 内容后能力丢失, `bypassReason` 变成 `no_capability`,
  需要再点一次"开启 TUN"授权

## Testing

- `go test ./internal/clientprofile -run 'TUNBypass|BypassReason'`
- `go test ./internal/api -run TUNBypass`
- `go test ./internal/dataplane/mihomo -run 'TUNBypass|FIBRule|NetlinkRule|ProcNetTCP|BypassConnection|NeedsSocketTable'` (假 DNS + 假规则表: 添加, 从连接学到的地址, 跨重启保留,
  24 小时过期, 不碰别人的规则, 无能力上报, 首次应用前不对账; 编码往返; 真实内核的规则 dump; `/proc/net/tcp{,6}` 夹具含实测的 198.18.0.1:59612 -> 101.91.29.17:443, `/connections` 夹具含嗅探清空 `destinationIP` 的连接)
- 在 `unshare -rn` 的网络命名空间里用真实 netlink 添加 v4 / v6 规则, 重复添加, 删除, 重复删除, 都按预期

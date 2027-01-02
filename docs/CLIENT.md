# HX-Pxy 双形态: 服务端版与客户端版

本文是 hx-pxy 从"服务器上的控制面"扩成"服务端 + 桌面客户端"两种形态的总规划。目标是用一个 hx-pxy 取代本机的 Clash Verge,
同时保留给其他服务接入的统一入口, 并让 Web 控制台与 Qt6 桌面客户端看到同一份状态。

## 1. 要解决的问题

1. **回环**: 本机同时跑 Clash Verge (verge-mihomo, 开 TUN) 和 hx-pxy 受管 Mihomo。受管 Mihomo 的上游拨号被 Verge 的 TUN 捕获,
   经 Verge 节点双跳; 开机顺序不同还会反过来。2026-12-18 实测 verge-mihomo 1679% CPU。#10 让出口网卡跟随宿主机, 只是止血。
   根因是**一台机器上有两个都想接管路由的代理**。
2. **两套界面**: 日常切节点用 Verge, 给服务配出口用 hx-pxy 的 Web 控制台, 远程改服务器配置要 SSH 上去。
3. **Linux 体验**: 系统代理, TUN, 退出后恢复网络, 托盘网速, 都要比 Verge 更可靠。

## 2. 结论

- **一个守护进程, 两种 profile**: 同一个 `hx-pxyd`, `HX_PXY_PROFILE=server` (现状, systemd 系统服务, 公网可选) 或 `client`
  (桌面, systemd 用户服务, 只听本机)。领域模型, 订阅, 规则, 入口, 槽位, 数据面编译全部共用, 不分叉代码。
- **一台机器只有一个 TUN**: 客户端形态下 hx-pxy 的受管 Mihomo 接管 TUN, Clash Verge 退役。回环从结构上消失, 而不是靠探测绕开。
- **状态只在守护进程里**: Web 控制台和 Qt6 客户端都只是 hx-pxyd 的前端, 走同一套 REST + SSE; 任一端改动, 另一端经 SSE 立刻看到。
- **其他服务照旧接入**: 共享入口 `127.0.0.1:7890` 与统一入口 (见 `ENTRY.md`) 在两种形态下都在, 接入方不改配置。

## 3. 进程模型

```text
                 ┌──────────── Qt6 客户端 (托盘, 主窗口) ───────────┐
                 │        REST + SSE, Unix Socket + 本机令牌          │
Web 控制台 ──────┤                                                    │
(React+HX-UI)    └──────────────────────┬─────────────────────────────┘
                                        ▼
                               hx-pxyd (控制面, Go)
                 profile=client │ profile=server
                                ▼
                     受管 Mihomo (数据面, 唯一 TUN)
                                │
           ┌────────────────────┼────────────────────┐
           ▼                    ▼                    ▼
   系统代理 / TUN 流量    共享入口 7890 / 统一入口    远程 hx-pxyd (服务器)
```

- 客户端形态下 `hx-pxyd` 以当前用户运行; 需要特权的只有 TUN 与路由, 交给一个极小的特权助手
  (`hx-pxy-netd`, polkit 授权一次, 只接受"开/关 TUN, 写/删 ip rule"几条命令), 守护进程本身不提权。
- 控制面自己的外连 (订阅抓取, 探测, 远程服务器 API) 打 `SO_MARK`, Mihomo 用 `routing-mark` 与 `auto-detect-interface`,
  策略路由让带标记的包不进 TUN。这是第二道保险, 第一道是只有一个 TUN。
- 启动时检测接管默认路由的外来 TUN (Verge, 全量 VPN, Tailscale exit node): 有就拒绝开自己的 TUN 并在两个前端提示, 而不是两个 TUN 抢路由; 只路由部分网段的 TUN (Tailscale, 分流 VPN) 共存, 其网段留在系统路由。
- 本机虚拟机独立出网: 客户端 TUN 配置带 `exclude-interface: virbr0-3` 与 `exclude-uid: 65534`。libvirt NAT 网桥转发的
  客户机流量不进 TUN, 直接经物理网卡出去; libvirt 的 dnsmasq (以 nobody 运行) 替客户机解析时也不被 DNS 劫持,
  客户机拿到真实 IP 而不是它到不了的 fake-ip。没有这两条时, 客户机流量被 `iif != lo -> table 2022` 吸进 TUN,
  访问按规则分流的域名会在宿主里绕圈出不了网关。
- 私有网段: TUN 默认把 10/8, 172.16/12, 192.168/16 等留给系统路由 (局域网, Docker, 本机虚拟机), 但规则用 `IP-CIDR` 把某段
  送去代理时 (如 `IP-CIDR,10.0.0.0/8,IOA-VM`), 该段从排除列表里减掉, 否则包不进 TUN, 规则永远不生效。
- 嗅探: 和 Clash Verge 一样, 客户端不加 `sniffer`, 订阅写了才有。浏览器自带 DoH (火狐 TRR) 时按 IP 连接, 不经 fake-ip,
  这类连接只按 IP 规则分流; 要按域名分流就在订阅里写 `sniffer`, 或关掉浏览器的 DoH。
- 协议栈默认 `system`, 与 Verge 相同。经 TUN 的 UDP 连接查不到进程 (Verge 下 QUIC 的 UDP 7844 也是), 不要靠 `PROCESS-NAME` 分流 UDP。
- 绑了网卡地址的套接字不进 TUN: sing-tun 的 ip 规则只把源地址为 `0.0.0.0` 或 TUN 地址的本机包送进 TUN,
  `cloudflared --edge-bind-address <网卡地址>` 这类直连连接器直接走 main 表, 与 Verge 下相同。

## 4. 客户端功能 (对标 Clash Verge)

| 范围 | 功能 |
|---|---|
| 模式 | 规则 / 全局 / 直连; 系统代理开关; TUN 开关; 允许局域网 |
| 节点 | 代理组列表, 选择, 延迟测试 (单个与整组), 收藏, 地区筛选 |
| 测试 | 网站连通性磁贴 (品牌图标, 默认 16 项可自定义), 经本机代理端口或直连, 计到响应头, 并发 6, 超时可调 |
| 订阅 | 复用服务端的订阅, 快照, 刷新失败不清空 (已有) |
| 连接 | 实时连接表 (进程, 规则, 链路, 速率), 关闭单条与全部 |
| 流量 | 上下行速率, 今日与本月用量, 按代理组与进程 |
| 日志 | Mihomo 日志与控制面事件, 级别过滤 (已有 SSE) |
| 规则 | 查看与编辑规则, 规则集更新 |
| DNS | fake-ip / redir-host, 上游, hosts |
| 接入 | 共享入口与统一入口的地址, 一键复制 `export http_proxy=...` 与 Clash 订阅链接 |
| 托盘 | 图标上画实时上下行速率; 菜单切模式, 切系统代理, 切 TUN, 切常用组的节点, 退出 |
| 远程 | 添加多个远程 hx-pxyd (URL + 令牌), 同一界面管理服务器: 监听器, 转发, 入口, 住宅, 终端 |

## 5. Linux 代理体验

- **系统代理**: 写入本机存在的全部代理后端并在关闭时全部还原 (#181): KDE `kioslaverc` + DBus 通知 (有 `kwriteconfig6`),
  GSettings `org.gnome.system.proxy` (有 `gsettings` 和该 schema; KDE 会话里 Firefox, Chromium, GTK 应用也读它),
  `~/.config/environment.d/90-hx-pxy.conf` (恒写)。不按 `XDG_CURRENT_DESKTOP` 只挑一个, 也不改浏览器配置文件。
  写入前逐后端记下原值, 恢复时写回原值而不是清空; 原值是指向本机的代理 (Verge 或 hx-pxy 自己的旧端口) 时记成未设。
  `/status` 的 `systemProxy.backends` 逐后端报当前值。
- **退出与崩溃恢复**: 每次改系统代理或路由前写恢复记录 (`$XDG_STATE_HOME/hx-pxy/restore.json`), 连数据面一起停的正常退出 (有停止标记)
  按记录还原, 普通重启不动它 (Mihomo 还在服务); 进程被杀或断电后, 下次启动先按记录还原再继续, 网络不会停在"代理已关但系统仍指向它"的状态。
- **退出方式**: 托盘「退出」是唯一的退出: 还原系统代理与 TUN, 写停止标记 `dataplane.stop-on-exit` 后停守护进程,
  它连数据面一起停。关窗口只是藏到托盘, 守护进程与其他服务的接入不断; 注销 / 关机等同「退出」。见 §14。
- **更新不断线**: 客户端 (AppImage) 更新只重启 hx-pxyd (单元 `KillMode=process`, `Type=notify`: hx-pxyd 的 API 可用后
  才发 `READY=1`, `systemctl --user restart` 返回即可用), 新 hx-pxyd 接管在跑的 Mihomo,
  TUN 与连接都在; Mihomo 二进制变了则等连接排空 (默认最多 10 分钟) 再换。见 `docs/RELIABILITY.md` §14.3。
- **开机自启**: 客户端默认登录时启动 (XDG autostart, 只进托盘), 由它拉起自己的 systemd 用户服务; 网络未就绪时延迟启动数据面,
  而不是启动失败。见 §14。

## 6. 两个前端

### 6.1 Web 控制台 (React + HX-UI)

- 从 shadcn/ui 迁到 `@hx/ui` 发布版, 只用 HX-UI 令牌; 缺的组件先进 HX-UI「业务特化」并发版 (HX-Home `.agents/rules.md`「前端」)
- 服务端形态的主界面; 客户端形态下也可在浏览器打开 `http://127.0.0.1:<port>`, 与 Qt 客户端同步

### 6.2 Qt6 桌面客户端 (C++)

- 目录 `client/qt/`, CMake, Qt 6.8+ (本机 Arch 为 6.12), Qt Quick + C++ 模型; 列表 (节点, 连接, 日志) 用 C++ `QAbstractListModel`
  增量更新, 不在 QML 里拼 JSON, 保证上千条连接时滚动不卡
- 样式沿用 HXLoLi-Studio (`blog/HXLoLi-DeskLyrics`) 已有的 QML 组件写法, 颜色与圆角取自 HX-UI 令牌导出的 JSON, 与 Web 控制台一致
- 只依赖 hx-pxyd 的公开 API, 不直接碰 Mihomo External Controller (AGENTS.md 模块边界)
- 托盘: `QSystemTrayIcon` (KDE 走 StatusNotifierItem), 每秒重绘一次图标上的速率; GNOME 需要 AppIndicator 扩展, 没有时速率放在 tooltip

### 6.3 同步

- hx-pxyd 维护一个单调递增的状态版本号, 每次变更经 SSE `/api/v1/events` 推送 `{revision, kind, id}`; 前端按 kind 失效本地缓存
- 写操作带 `If-Match: <revision>`, 冲突返回 409, 前端重新拉取再提示, 两端同时改不会互相覆盖

## 7. 迁移 SSH 上的操作

现在要 SSH 到服务器才能做的事, 都变成远程 hx-pxyd 的 API 与界面:

- 监听器, 共享入口, 统一入口与槽位, 住宅渠道 (已有 API, 客户端加远程视图)
- 域名转发与出口指向 (如 `*.woa.qzz.io` 上各子域转发到哪个服务, 走哪个出口): 收进"转发"页, 由控制面生成配置并校验后应用
- 服务器终端与文件 (已有, 走 Web 控制台; 客户端内嵌远程会话)
- 备份与导出 (已有 `BACKUP_EXPORT.md`)

具体清单需要和用户逐条确认 (见 §10)。桌面端同时具备服务端全部能力与远程管理的设计见 `docs/CLIENT_UNIFY.md`。

## 8. 分期

| 期 | 内容 | 完成标准 |
|---|---|---|
| P0 | 出口跟随 (#10, 已合入); `client` profile 骨架; hx-pxy 接管本机 TUN 并让 Verge 退役; 系统代理开关与崩溃恢复 | 本机只剩一个 TUN; 关掉 Verge 后浏览器与其他服务全部经 hx-pxy 出网; 拔网线/重启后网络自动恢复 |
| P1 | Qt6 客户端 MVP: 托盘速率, 模式切换, TUN/系统代理开关, 代理组与延迟, 连接表 | 日常不再打开 Verge; 1000 条连接滚动 60 fps |
| P2 | 状态版本号与 SSE 同步; Web 控制台迁 HX-UI | 两端同时打开, 任一端切节点另一端 1 秒内更新 |
| P3 | 远程服务器管理, SSH 操作迁移 (§7) | 清单里的操作都不再需要 SSH |
| P4 | 打包: AUR PKGBUILD, AppImage, deb; 自动更新 | 新机器一条命令装好 |

## 9. 不做的事

- 不自己实现代理协议 (AGENTS.md §1), TUN 仍由 Mihomo 实现
- 不保留 Verge 共存模式: 两个 TUN 共存正是回环的来源
- Windows / macOS 客户端不在本轮; Qt 代码不写死 Linux 以外的假设, 但系统代理与特权助手只做 Linux

## 10. 待确认

1. 现在 SSH 上去手工做的操作有哪些 (尤其 WOA 域名转发), 逐条列出来才好定 P3 范围
2. 桌面环境 (KDE / GNOME / Hyprland), 决定托盘与系统代理先适配哪个
3. Verge 里的订阅与自定义规则是否要一键导入

## 11. 后端实现状态 (2026-12-19)

`HX_PXY_PROFILE=client` 的后端已按 `docs/CLIENT_API.md` 落地, 决策见
`.agents/notes/implemented/architecture/2026-12-19-client-profile-backend.md`:

- `internal/clientprofile`: Clash profile (远程 / 本地), Verge Rev 语义的增强层 (merge 特殊键, rules / proxies / groups 序列,
  goja 脚本 2 秒超时), Verge 目录导入, 每 profile 记住已选节点, 远程订阅按间隔自动更新; 数据存 SQLite 迁移 44
- `internal/dataplane/mihomo/compiler_client.go`: profile 合并进 hx-pxy 自己的文档 (同一个 Mihomo), 名字冲突 `name_conflict`;
  `PROCESS-NAME,hx-pxyd,DIRECT` 在最前, hx-pxy 只保留带入站作用域的规则
- `internal/sysproxy`: KDE / GNOME / `environment.d`, 先写 `$XDG_STATE_HOME/hx-pxy/restore.json`, 带停止标记的退出与崩溃后启动都还原, 普通重启不还原
- TUN 可用性: Mihomo 可执行文件的 CAP_NET_ADMIN (xattr) 与外来 UP TUN
- 未做: 特权助手 `hx-pxy-netd`, SO_MARK 策略路由, Qt 客户端 (另行开发)

## 12. TUN 绕过 (`tunBypass`, #41)

客户端设置里的 `tunBypass` (`PUT /api/v1/client/tun-bypass`, 见 `CLIENT_API.md` §3.1) 让列出的流量开着 TUN 也从物理网卡直接出去,
源地址是网卡地址而不是 TUN 的 198.18.0.1。典型场景: 微信输入法语音 (`wxv-ime-voice`) 连 `wetype.weixin.qq.com`, 腾讯的 IP 经常轮换。

```json
{"domains": ["wetype.weixin.qq.com"], "cidrs": ["203.0.113.0/24"], "uids": [1001]}
```

- `domains`: 后缀匹配 (含子域)。编译时加进 `dns.fake-ip-filter` (`+.<域名>`, 规则模式下前插 `DOMAIN-SUFFIX,<域名>,real-ip`,
  白名单模式不加), 所以应用拿到真实 IP; 规则表最前加 `DOMAIN-SUFFIX,<域名>,DIRECT`。守护进程每 15 秒 (以及每次应用后)
  向 Mihomo 自己的 DNS (`/dns/query`) 查 A / AAAA, 每个地址写一条 `ip rule to <ip> lookup main priority 8990 protocol 161`,
  排在 Mihomo auto-route 的 9000+ 之前。连接建立时内核就按 main 表选了物理网卡和源地址, 之后与 Mihomo 无关:
  热更新, 重启数据面或 hx-pxyd 都不会断已绕过的连接。地址最后一次出现在 DNS 应答 (或活动连接) 里 24 小时后才删除; 状态存在
  `<runtimeDir>/tun-bypass-routes.json`, 重启后接着用。守护进程只碰 protocol 161 + priority 8990 的规则, 停止和重载时不清空
  自带 HTTPDNS 的应用 (不问 Mihomo 的 DNS, 如微信输入法) 的地址从它们经 TUN 的连接学: 守护进程同时读 Mihomo 的 `/connections`,
  嗅探出的域名命中绕过列表时, 按连接的源地址端口在 `/proc/net/tcp{,6}` 找到应用真正拨的地址并加规则。所以这类应用连一个新地址时,
  第一条连接仍走 TUN (规则 DIRECT), 之后的连接才绕过
- `cidrs`: 加进 TUN 的 `route-exclude-address`
- `uids`: 加进 TUN 的 `exclude-uid` (在 65534 之后)
- TUN 的 DNS (#174): Mihomo 以空 PATH 运行, sing-tun 不跑 resolvectl; TUN 就绪后 hx-pxyd 经 `setpriv --no-new-privs`
  跑自己的 `tun-dns` 子命令, 用 D-Bus 给 resolved 设 `~.`, default-route 与 TUN 的 DNS (TUN 地址的下一个); 子进程沿用
  hx-pxyd 的 CAP_NET_ADMIN, resolved 对它直接放行, 不经 polkit, 不再每次三张卡 (按 VM 里 0 次授权请求推断, 未直接确认)。没有 setpriv 时照旧。
- 写 ip rule 需要 CAP_NET_ADMIN: Qt 客户端"开启 TUN"的一次性 pkexec 授权同时给 Mihomo 和数据目录里的 hx-pxyd 加能力。
  没有能力时 `/status` 的 `tun.bypassReason` 为 `no_capability`, 每 15 秒重试一次, 不空转
  (AppImage 自更新换掉 `dataDir/bin/hx-pxyd` 后能力会丢): 客户端在概览页显示「TUN 权限缺失」横幅 (「重新授权」走同一个
  pkexec 授权并重启守护进程), 托盘出现「启用 TUN 权限…」, 并对每个新的 hx-pxyd 文件 (大小+修改时间) 提醒一次。
  授权时 `bin/mihomo` 已有 CAP_NET_ADMIN (只是 hx-pxyd 丢了) 就只给 hx-pxyd 授权, 只重启 hx-pxyd, Mihomo 与连接不断 (#109);
  Mihomo 自己缺能力时才两个文件一起授权并让 Mihomo 重新启动

限制:

- DNS 竞争: 腾讯的应答在缓存过期时可能换成新 IP, 应用先连上新 IP 而守护进程还没查到时, 那一条连接仍进 TUN
  (规则走 DIRECT, 源地址是 198.18.0.1); 下一次查询后新连接就绕过了
- 按进程 (cgroup) 绕过没有做: 连接建立后再打包标记 (SO_MARK / cgroup 匹配加 fwmark) 改不了 `connect()` 时已经选定的源地址,
  需要 cgroup BPF `sock_create` 钩子在建 socket 时就绑到物理网卡, 复杂度和权限都更高, 先不做

### 12.1 与别的 TUN 共存 (Clash Verge 开着 TUN)

2026-12-28 机主改用 Clash Verge (TUN 开) 后的实测: hx-pxy 的 TUN 已因 `foreign_tun` 让出, 但它的 Mihomo 仍
`interface-name: wlo1`, `/dns/query` 和 DIRECT 测速都超时; Clash 占着 12333/2333/2334, hx-pxy 挪到 12334/2335/2336,
`/status` 却仍报 `ports.mixed=12333`; 两边的 fake-ip 都是 198.18.0.1/16。原因: Clash 的 TUN 劫持任意 :53, 应答是它的 fake-ip;
绑在物理网卡上的拨号把这些地址直接发到局域网, 没人应答; 两个 fake-ip 池重叠时, 经我们端口去往 Clash fake-ip 的连接被当成我们池里的地址查不到。

现在: 客户端 TUN 没开 (开关关着, 或因外来 TUN 让出) 且有接管默认路由的外来 TUN 时, 编译出的文档

- 不写 `interface-name`: 出站跟系统路由走, Clash 的 fake-ip 经它自己的 TUN 映射回去, DIRECT 与节点都能连;
- DNS `enhanced-mode` 改 `redir-host` (原本是 `normal` 的保留), 去掉所有 `fake-ip-*`: 没有我们的 TUN 时 fake-ip 池没人用, 只会和对方重叠;
- `/status` 的 `dataplane.coexist` 为 `foreign_tun`, 数据面状态 `coexist` 写明跳过的网卡, DNS 模式与去掉的 fake-ip 范围;
  进入与退出共存各打一条日志 (`Another TUN owns the default route; Mihomo coexists with it ...`)。
- 外来 TUN 之后才出现或消失时, 看护者下一轮 (默认 15 秒) 重新应用一次, 计入 TUN 重试窗口。

代价: 共存时 DIRECT 与节点连接实际再经过对方的 TUN (对方的规则决定它们怎么出去); GEOIP 类规则拿到的是对方的 fake-ip。
没有外来 TUN 时文档与以前逐字节相同。端口挪动后系统代理只在下一次写入 (开关, 启动, 数据面恢复服务) 时跟上实际端口,
`systemProxy.applied` 在此之前如实为 false。

## 13. 排查: 切换后断不开, 网页慢在哪 (#53)

**切换节点后旧连接** (#53, #254): 组换了出口, 还挂在原成员上的连接按设置 `switchClose` (设置页「切换后断开旧连接」) 处理:

- `smart` (默认): 原成员已经不通 (Mihomo 标了死, 或一次 1.5 秒的延迟测试没有应答, 或原成员已被配置删掉) 就全部关闭, 程序立刻重连到新出口;
  原成员还通就只关普通连接, 长连接留在原成员上继续用: 目的端口 22 (SSH), 以及建立超过 5 分钟且仍在走流量的连接
  (WebSocket, 长时间的 QUIC, 推流; 连接表没有逐连接速率, 所以隔 1 秒再读一次表, 字节数在涨才算仍在走)。原成员死活判断不出时按还通处理
- `all`: 原成员上的连接全部关闭 (#254 第一刀的行为)
- `off`: 什么都不关, 旧连接留到程序自己断开, 与 Clash Verge 默认行为一致

只关经原成员的连接 (连接链里紧挨组的那一项是原成员), 切换后已经走新成员建立的连接不动; 原成员为空时退回按组名。
走这条关闭路径的换出口: 代理 页选择 (`PUT /groups/{name}`), 服务器形态的组选择 (`PUT /api/v1/proxy-groups/{id}/selection`), 开箱自动选节点,
应用配置后恢复记住的选择 (恢复到组当前所在的成员不关, 恢复到不同成员才关), 住宅通道轮换, url-test / fallback 组自己换节点
(守护进程每 30 秒读一次自动组的 `now`, 变了就按上面规则关, 一次最多处理 8 个组), 以及应用配置删掉节点 (应用后读一次 `/proxies`,
链路里有已不存在的名字的连接全部关闭, `off` 时不关)。真延迟 / 网速测试用的隐藏组 `hx-probe` 和 IP 审计槽不走这条路。
每次关闭只读一次 (smart 有长连接候选时两次) 连接表, 并发 8 个, 总时限 5 秒, 失败只记日志, 不让切换失败。
旧设置只有布尔 `closeOnSwitch`: `true` (原默认) 读作 `smart`, `false` 读作 `off`; 写入时两个字段一起写, 老版本守护进程读回仍是开 / 关。
服务器形态 (没有客户端层) 固定用默认 `smart`。

**一键诊断 (#162)**: 概览页「诊断」按钮, 或命令行 `hx-pxyd diagnose` (不带 URL), 从守护进程一路查到远程隧道:
Mihomo, 配置, 订阅 (含因节点缺失被扣下的监听器), 冲突 (Clash Verge, 别的 TUN / Mihomo, 端口), 系统代理读回, TUN 与路由,
DNS, 直连, 规则选的出口。只有第一处断点标红, 后面依赖它的标「跳过」; 每处红灯有原因与建议, 能一键修复时有「修复」 (重新应用配置, 刷新失败的订阅);
系统层的问题 (系统代理指向旧端口, 别的 Mihomo, 直连不通) 的按钮是「打开修复环境」, 打开 §17 的预览, 不直接改系统;
系统代理一层逐个列出每个后端 (KDE kioslaverc, GSettings, environment.d 里带代理变量的文件) 的实际值和端口有没有人在听 (#182):
任一后端指向本机没人听的端口就标红, 系统代理开关关着也红 (Firefox 读 GSettings, 照样断网); 开关开着而某个后端指向别的端口标黄;
「导出报告」复制脱敏后的文本 (没有订阅链接, 令牌, 家目录)。接口见 `CLIENT_API.md` §3.10。

**诊断单个网址**: 连接 页右上「诊断」(或某条连接右键「诊断这个主机」), 或命令行:

```sh
hx-pxyd diagnose https://www.google.com          # 依次找 127.0.0.1:19390, 127.0.0.1:19090; 令牌按 system/info 公布的文件
hx-pxyd diagnose --api http://127.0.0.1:19090 --json example.com
```

守护进程对这个网址逐段测一次 (总时限 20 秒, `POST /api/v1/client/diagnose`, 见 `CLIENT_API.md` §3.7):

| 阶段 | 测什么 |
|---|---|
| 控制器 | Mihomo 控制器一次往返 (`/version`), 顺带连接数与是否正在应用配置 |
| DNS 解析 | Mihomo 自己的解析器 (`/dns/query`) 查这个域名; 198.18/15 的答案标 fake-ip |
| 本机端口 | TCP 连本机混合端口: hx-pxy / Mihomo 接入本身的耗时 |
| CONNECT / TLS 握手 / 首字节 / 整个请求 | 一次真实 GET (最多读 64 KiB), 按用户规则走; Mihomo 先应答 CONNECT 再拨号, 所以 CONNECT 仍是本机, TLS 握手里含规则匹配, 连节点, 节点连目标 |
| 节点 → 204, 节点 → 目标 | 实际出口节点 (连接表里这条请求的 `chains[0]`) 的 URL 测试, 分别测 generate_204 与目标 |
| 直连 → 目标 | DIRECT 的 URL 测试: 不经任何代理访问目标要多久 |

请求经一个隐藏的环回监听器 `hx-diag` 进 Mihomo (第一次诊断时分配端口并应用一次配置): 它没有 `proxy`, 照常过规则,
而 `PROCESS-NAME,hx-pxyd,DIRECT` 在它存在时改为 `AND,((PROCESS-NAME,hx-pxyd),(NOT,((IN-NAME,hx-diag)))),DIRECT`,
否则守护进程自己发的诊断请求会被这条规则送去直连。

结论 (从近到远, 先命中的为准):

| verdict | 含义 | 阈值 |
|---|---|---|
| `blocked_by_rule` | 出口是 REJECT, 规则把它拒绝了, 不是网络问题 | — |
| `local_slow` | hx-pxy / Mihomo 本机慢: 控制器无应答或 > 300 ms, 混合端口连不上或 > 50 ms, CONNECT > 100 ms | 50 / 100 / 300 ms |
| `dns_slow` | Mihomo 解析失败或 > 400 ms | 400 ms |
| `node_down` | 节点连 generate_204 都超时; 或请求失败且 Mihomo 日志里出口 (非 DIRECT) 拨号失败 (这一条排在 DNS 之前, 摘要带拨号错误) | — |
| `node_slow` | 节点测 204 > 1000 ms, 或经节点访问目标比直连慢 2 倍且多 500 ms 以上 | 1000 ms, 2×, +500 ms |
| `target_slow` | 节点正常, 但经节点与直连访问目标都慢 (> 1500 ms) 或失败; 走直连的地址直连就慢; 请求失败或首字节 > 3000 ms | 1500 / 3000 ms |
| `ok` | 各段都没有明显变慢 | — |

拨号失败的连接不进 `/connections`, 所以诊断在发请求前订阅 Mihomo 日志 (`/logs?level=info`), 按本次请求的源端口找出 `match ... using` 或 `dial ... error:` 行, 补上规则, 出口与拨号错误; 出口是 DIRECT 时拨号失败判 `target_slow` (目标不可达)。

国内访问被墙的目标时「直连 → 目标」失败是正常的, 结论不会因此判成节点或目标慢。阈值写在
`internal/clientprofile/diagnose_verdict.go`。

## 14. 客户端托管守护进程 (#87)

桌面上 Qt 客户端是唯一入口, 它拥有本机的 hx-pxyd: 启动, 停止, 端口与生命周期都由它管, 用户不再需要另外装服务或在别处开关。

```text
登录 ──XDG autostart (--hidden)──▶ Qt 客户端 (托盘) ──systemctl --user──▶ hx-pxy-client-daemon.service
                                     │  关窗口 = 藏到托盘                     │  hx-pxyd :19090 (KillMode=process)
                                     │  托盘「退出」= 还原网络 + 停单元        ▼
                                     └────────── REST + SSE ──────────▶   Mihomo (数据面, 唯一 TUN)
注销 / 关机 ──用户管理器 stopping──▶ 单元 ExecStop 写停止标记 ──▶ hx-pxyd 退出时还原系统代理并停 Mihomo
```

- **19090 归客户端的单元**: 内置守护进程 (`hx-pxy-client-daemon.service`, 数据在 `~/.local/share/hx-pxy-client`) 在
  `127.0.0.1:19090` 空闲时监听在那里, 本机其他服务 (HX-BCP 等) 照旧连 19090。只有 19090 被别的程序或不含客户端层的
  服务端形态 hx-pxyd 占着时, 才退到 `127.0.0.1:19390`; 19090 空出后下次启动改写单元并无损重启回 19090。
  19090 上的 hx-pxyd 是不是自己的, 看 `system/info` 公布的 `client_token_file` 是否在上述数据目录里。
- **不再由 HX-WebX 管理**: 桌面的 hx-pxyd 不再作为 HX-WebX 托管的服务运行; 端口 19090 由客户端的单元持有。旧的由别处启动的
  含客户端层的 hx-pxyd 仍可连 (见下), 但客户端不会启动, 停止或重启它。
- **托管与外部实例**: 设置页连接行与未连接横幅写明「由客户端托管」或「外部实例 (不受客户端管理)」。外部实例有三种:
  `HX_PXY_URL`, 设置页填的非默认地址, 以及 19090 上别人的含客户端层 hx-pxyd。托管时横幅的「启动并重试」在单元没跑时
  `reset-failed` + `restart` 它再重连; 外部实例只重连。
- **关窗口 = 藏到托盘**: 主窗口的 X, Alt+F4, Ctrl+W 都只藏窗口, 第一次弹一次通知
  「HX-Pxy 仍在托盘运行, 右键「退出」可停止代理并恢复网络」(记在 `~/.config/HX/hx-pxy-client.conf` 的 `ui/trayHintShown`)。
  没有系统托盘时窗口藏起来就回不来, 所以关窗口直接等于「退出」。
- **退出 / 注销 / 关机 = 停代理并恢复网络**:
  - 托盘「退出」: 先藏窗口与托盘图标, 把系统代理与 TUN 开关置关 (`PUT /system-proxy`, `PUT /tun`, 等两个都应答, 上限 10 秒;
    关 TUN 是一次完整 Apply, 不能在它中途停单元, #174), 写停止标记,
    `systemctl --user stop` 单元, 再退出界面。下次启动这两个开关保持关闭。
  - 注销 / 关机: 用户的 systemd 管理器进入 `stopping`, 单元的 `ExecStop` 只在这时写停止标记
    (`systemctl --user is-system-running` 为 `stopping`), 随后 `KillMode=process` 给 hx-pxyd 发 SIGTERM。hx-pxyd 退出时有标记才
    按恢复记录还原系统代理 (`clientProfile.stop` → `Service.Shutdown`), 并停 Mihomo (TUN 随 Mihomo 退出而撤掉)。
    存储的开关不变, 下次登录按开关重新接管。
  - 普通的 `systemctl --user restart` (客户端自更新, 启用 TUN 权限以外的重启) 时管理器是 `running`, 不写标记, Mihomo 与连接都保留,
    系统代理也不关不开 (#108), 因为它指向的 mixed 端口一直有 Mihomo 在服务 (`docs/RELIABILITY.md` §14.3, §14.4)。
- **换版本不退出 (#109)**: 启动新版 (新 AppImage, 源码构建) 时, 新进程经单实例 socket 发 hello (版本, build = 可执行文件
  大小+修改时间)。正在运行的客户端看到不同 build 且不更旧 (或新进程带 `--replace`) 就把页面, 窗口, 是否藏在托盘, 正在管理的
  远程服务器写进 `$XDG_RUNTIME_DIR/hx-pxy-handover.json`, 回复 `handover`, 只退出界面: 不还原网络, 不停单元, 守护进程,
  系统代理, TUN 与全部连接原样保留。相同 build 或更旧的只把旧窗口拉到前台。正在运行的是没有这套协议的旧版时, 新进程核对
  对端确是 hx-pxy-client 后给它 SIGTERM (旧版没有处理器, 不跑「退出」) 再接管。自更新重启同样写交接文件, 并带上原参数
  (`--hidden` 等)。新进程读一次交接文件 (2 分钟内有效) 恢复界面; 用户主动启动而接管时照常显示窗口。
- **版本不降级 (#111)**: 托管的守护进程比客户端自带的新 (`system/info.version` 更大), 或它的数据库来自更新的版本
  (`schema_newer`), 客户端不复制, 不重启它, 顶部提示「后台是更新的 vX」或只读横幅; 同版本不同 build (开发构建) 照旧按内容替换。
  设置页显示守护进程自己的版本。守护进程重启时 (更新, 授权) 页面保留最后的数值并置灰, 横幅显示「后台正在重启 / 切换到 vX…」,
  每 250 ms 重连, 20 次后才回到指数退避, 8 秒仍未连上才算断线。
- **换二进制无损 (暂存, 授权, 看门狗)**: 自带的 hx-pxyd / mihomo 与 `bin/` 里的副本内容不同时, 启动器只把内容变了的复制成
  `bin/<名>.new`, 现有副本硬链成 `<名>.old` (同 inode, 权限还在), 再把 `.new` rename 到正式名; 正在跑的进程仍用旧 inode,
  授权核实前什么都不重启。现有副本带 CAP_NET_ADMIN (TUN 在用) 时用一次 pkexec 给新文件授权, 命令行正是 HX-ArchGuard
  `trust.toml` 放行的两条之一 (mihomo 变了用前者, 只有 hx-pxyd 变了用后者):
  `/usr/bin/pkexec /usr/bin/setcap cap_net_admin,cap_net_bind_service=+ep <bin>/mihomo cap_net_admin=+ep <bin>/hx-pxyd`,
  `/usr/bin/pkexec /usr/bin/setcap cap_net_admin=+ep <bin>/hx-pxyd` (`<bin>` 取规范路径)。拒绝, 失败或授权后读不到权限,
  就把 `.old` rename 回去, 不重启, 旧版照跑, 设置页 `updateNote` 说明。换前记一次快照: `/health/ready`,
  `client/status` 的 `dataplane.running` / `dataplane.version` / `tun.active` / `ports.mixed`, `runtime/mihomo.pid`, 经 mixed 端口
  请求 `generate_204`。hx-pxyd 重启后 30 秒内要恢复到快照的水平并连续保持 (只比之前好的项: 之前就失败的代理请求不算);
  mihomo 也换了时, 等 hx-pxyd 排空后换成新进程 (pid 变了) 再比一次。变差就把 `.old` rename 回去并重启 (mihomo 已换才写停止标记),
  把这个包记进 `bin/update-rejected`, 之后不再换它。配置变更一直走 `PUT /configs?force=true` 原地重载, 只有换 mihomo 二进制才重启它;
  容器实测 (上游 v1.19.29 arm64, 无 TUN): 原地重载新连接最多 5 到 19 ms 失败, 已有连接不断; 重启 68 到 83 ms 无法建连, 已有连接全断。
- **隧道进程直连**: 生成的客户端配置在 hx-pxyd 规则后紧跟 `PROCESS-NAME,hxoad,DIRECT`, 换节点或节点挂掉都不会切断 hxoad。
  cloudflared 没有进程规则: 直连连接器绑网卡地址, 不进 TUN; 代理连接器按订阅的规则 (如 `argotunnel.com` / `198.41.192.0/24` 送 `CF-Tunnel`) 出去, 与 Verge 相同。
- **登录时启动默认开启**: 第一次运行 (配置里没有 `autostart/decided`) 写 `~/.config/autostart/hx-pxy-client.desktop`
  并记下; 设置页「登录时启动」的开或关都记为用户的决定, 关掉后不会再被默认打开。

未自动验证 (需在真机上手动确认): 托盘通知的显示, 无托盘桌面上关窗口即退出, 注销 / 关机时 `ExecStop` 能连上正在停止的用户管理器
并写出标记, 以及会话结束时桌面环境的代理设置 (KDE / GNOME) 仍可写回。

## 15. 界面: 页面清单与术语 (#99)

第一次打开的人要能看懂每页干什么, 先做哪一步 (#204)。侧栏一行是一个**板块**, 板块里有几页时在页面上方用标签切换,
板块记住上次停留的标签。板块分两组: **常用** 一直展开, **高级** 默认收起 (点「高级」展开, 记在
`~/.config/HX/hx-pxy-client.ini` 的 `ui2/navAdvancedOpen` (客户端的 QSettings 是 IniFormat, 落在 `.ini`); 打开高级里的页面时自动展开; 管理远程服务器时总是展开)。
「设置」固定在侧栏底部。每页标题下第一行是「这是什么 / 什么时候用」, 第二行才是计数; 较长的解释在页头的「了解更多」提示里。

| 组 | 板块 · 标签 (`--page n`) | 这是什么 / 什么时候用 |
|---|---|---|
| 常用 | 概览 (0) | 代理开没开, 走哪个节点, 网站看到的 IP; 切 规则 / 全局 / 直连 模式, 开系统代理或 TUN。每天打开看这里 |
| 常用 | 代理 · 代理组 (1) | 订阅里的代理组, 给每组选节点, 测延迟。想换节点时来 |
| 常用 | 代理 · 节点看板 (16) | 每个节点一行: 协议, 地区, 延迟, 所在组, IP 等级与标签, 谁在用 (桌面程序 / Agent / 代理服务 / 局域网设备的图标); 组: 存活率, p50/p90, 使用者, 订阅上次与下次更新; 使用者: 走了哪些组和节点; 批量加标签, 停用 / 启用, 加入组 (`CLIENT_API.md` §3.13) |
| 常用 | 代理 · 智能选配 (18) | 按「用途 × 地区」槽给节点打分 (延迟, 网速, 纯净档), 打开的槽让该用途的选择组停在分最高的节点, 同一用途只开一个地区; 每槽显示当前节点与分项, 最高分, 挑战者, 上次换节点; 手选即钉住, 「取消钉住」交回 (`CLIENT_API.md` §3.15) |
| 常用 | 订阅 (2) | 节点和规则的来源: 导入 Clash 订阅链接或本地 YAML, 选用哪份, 编辑增强。第一次用先来这里 |
| 常用 | 连接 · 连接 (3) | 此刻每条连接访问哪个网站, 命中哪条规则, 走哪个节点。某个网站打不开时来查 |
| 常用 | 连接 · 流量拓扑 (7) | 入口 → 规则 → 代理组 → 出口 的流向图。看流量都去了哪 |
| 常用 | 连接 · 日志 (5) | 代理内核 (Mihomo) 的实时日志。连不上, 规则不生效, 订阅更新失败时看原因 |
| 常用 | 规则 · 规则 (4) | 当前订阅的分流规则表, 从上到下第一条命中生效。想知道某类网站为什么直连 / 走代理时来 |
| 常用 | 规则 · 规则拓扑 (17) | 每条规则按匹配顺序去哪 (代理组及其当前节点, 节点, 直连, 拦截) 与实时命中; 点去向在浮层里就地改 (搜索组 / 节点 / DIRECT / REJECT), select 组在同一浮层切节点; 建 / 改 / 删自建节点组。搜索筛选分页都在守护进程 (`CLIENT_API.md` §3.4.3–3.4.4) |
| 常用 | 检测 · 网站测试 (8) | 一键测常用网站经代理或直连能否打开与耗时。怀疑代理坏了时先点 |
| 常用 | 检测 · 泄露检测 (15) | 只读检查 UDP (WebRTC/QUIC), IPv6, DNS 与时区是否绕开代理, 链路图标出泄露; 严格模式开关只在 hx-pxy 当桌面代理时生效; Clash Verge 占着 TUN 时照样能检测 (`CLIENT_API.md` §3.11) |
| 高级 | 端口映射 (14) | 把别的机器的端口经 SSH 映射到本机 (`ssh -L`), 守护进程看护, 断了自动重连; 可一键接管手写的 systemd 单元 |
| 高级 | 自建服务 · 节点池 (9) | hx-pxyd 自己的节点池与住宅渠道 (和订阅分开)。给中转, 出口用; 「清理」标签生成失效节点清理计划, 逐条勾选 (源头删除只给能在源头删的), 确认后逐条给结果, 已删除的可恢复 (`CLIENT_API.md` §3.3.2) |
| 高级 | 自建服务 · 出口组 (10) | hx-pxyd 自己的代理组, 出站网卡, 站点别名。给别的设备做中转出口时用; 只在本机上网用不到 |
| 高级 | 自建服务 · 中转 (11) | 把代理开放给局域网 / 别的设备: 代理服务, 共享入口, 统一入口 |
| 高级 | 远程 · 服务器 (12) | 登记自己 VPS 上的服务器版 hx-pxyd, 切过去管理它的节点, 出口, 中转 |
| 高级 | 远程 · 终端 (13) | 管理远程服务器时才出现: 那台服务器的命令行 |
| 底部 | 设置 (6) | 客户端自己的偏好: 守护进程地址, 测速参数, TUN 授权, 外观与托盘 |

测速省流量 (#253): 机主的订阅按月计流量 (100 GB/月), 测速不能把流量吃掉。多目的地网速默认 `light` (两个 CDN, 合计 ≤ 2 MB, 速率稳了就停),
含视频目的地的 `full` 只在用户明确要时跑; 自动抽样默认关, 打开后按月预算 (订阅总额的 1%, 不知道总额 500 MB, 可改), 每次一个目的地 ≤ 2 MB,
同一节点 6 h 内不重抽。测速花掉的流量 (含被取消的) 在 `GET /speed/sampler` 的 `traffic` 里按日/月/订阅给出, 界面应显示。接口见 `CLIENT_API.md` §3.5, §3.14。

自建服务的三个标签按目标 hx-pxyd 的 feature 显示, 一个都没有时整个板块不出现; 管理远程时本机的板块 (常用, 端口映射) 隐藏。

**首次使用清单** (`OverviewGuideCard.qml`): 概览顶部三步 导入订阅 → 打开系统代理或 TUN → 看出口 IP, 每步按实时状态自己打勾
(有启用的订阅; 系统代理或 TUN 已开; 出口 IP 卡经代理查到了地址), 三步都完成就不显示; 右上角 × 是「不再显示」
(`ui2/guideDismissed`)。连上守护进程后等 1.5 秒再判断, 首次加载慢时不闪现。

**术语对照**: 界面上用左列, 原词留在提示里。

| 界面上 | 原词 | 一句话 |
|---|---|---|
| 订阅 | 配置, profile | 一份 Clash / Mihomo 配置 (节点 + 代理组 + 规则), 远程链接或本地文件 |
| 增强 | 增强层, merge / script | 叠加在订阅上的自定义改动, 订阅更新后保留; 「全局增强」作用于所有订阅 |
| 代理开关 | 接管 | 决定哪些流量交给代理: 系统代理或 TUN |
| TUN 全局接管 | TUN | 虚拟网卡, 接管所有程序, 含不认系统代理的终端与游戏; 第一次要授权 (CAP_NET_ADMIN) |
| 代理内核 | 数据面, Mihomo | 真正转发流量的进程, hx-pxyd 启动与看护 |
| 守护进程地址 | 控制面地址 | 客户端只是界面, 代理由 hx-pxyd 管; 这里填它的 API 地址 |
| 本机代理端口 · 混合 (HTTP+SOCKS5) | mixed-port | HTTP 与 SOCKS5 共用的端口, 系统代理也指向它 |
| 共享入口 | shared inbound | 给别的设备用的一个端口, 按用户名分到不同代理组 (`docs/SHARED_INBOUND.md`) |
| 统一入口 | entry, 槽位 | 一个端口聚合住宅, 订阅节点与直连, 按用户名里的参数挑出口 (`docs/ENTRY.md`) |
| 规则集 | rule-provider | 订阅引用的一组域名 / IP 清单, 规则里按名字使用 |

节点 / 代理 / 中转页 (含住宅渠道, 槽位) 的文案由各自的页面负责。

**加一页**: `client/qt/qml/NavTable.qml` 的 `entries` 加一行 `{ p: <页序号>, s: "<板块>", t: "标签名", i: "<lucide 图标>" }`
(本机代理的页加 `local: true`, 服务端功能的页加 `feature: "<system/info 的 feature>"`, 只在管理远程时存在的加 `remoteOnly: true`);
新板块在 `sections` 加一行 `{ s, t, i, g: "common" | "advanced" }`, 图标不和别的板块重复。再在 `Main.qml` 加一个 `PageHost`;
计数徽标在 `countOf(p)` 里加一个 `case` (板块行显示它第一个可见页的计数, 任一页 `badgeOf(p)` 有值就显示红色 `!`)。
页序号只追加, 不改已有的 (`--page`, Ctrl+N, 托盘, 概览跳转与截图都按序号; 截图名到序号的表在 `Main.qml` 的 `prepareShot`)。

截图: `--screenshot-pages overview-guide` 拍首次使用清单 (只勾第一步的样子); `overview` 是收起高级组的侧栏,
任何高级页 (如 `forwards`, `exit`) 是展开的侧栏; 多页板块的页 (如 `board`, `logs`) 带上方标签。

## 16. 接管 Clash Verge (#146, #171)

只在 **桌面代理** 角色、且是用户自己切过来的时候 (§18) 接管; 服务角色和默认得来的桌面代理都不碰 Verge。
接管在守护进程启动时 (第一次 Apply 之前) 和确认切到桌面代理时各跑一次, 每做成一件事记一条 WARN:

1. 先单独停同一用户的 `clash-verge` GUI: SIGTERM 后等 15 秒。Linux 上 Verge 收到 SIGTERM 走自己的退出流程,
   用它的所有者会话让 clash-verge-service 停内核, 并还原它的系统代理; 提前 SIGKILL 会让内核和 TUN 留下。仍在才 SIGKILL。
2. 再停剩下的 `verge-mihomo` 侧车内核 (SIGTERM, 3 秒后 SIGKILL)。
3. 还有 `verge-mihomo` 活着 (如 root 服务的内核) 才经 `/run/clash-verge-service/service.sock` 发 `DELETE /clash/stop`。
   clash-verge-service 2.7+ 只认启动内核的那个会话, 回 401/403/422 时记一条 WARN: 请从 Verge 托盘退出或关掉它的服务模式。
4. `$XDG_CONFIG_HOME/autostart` (默认 `~/.config/autostart`) 里文件名或 `Exec=` 提到 Clash Verge 的项
   (包括 `*.desktop.disabled-*` 这类改名的, systemd 的 xdg-autostart 生成器照样会启动它们) 写 `Hidden=true`, 幂等。

`clash-verge-service.service` 本身不动。`HX_PXY_VERGE_TAKEOVER=off` 在桌面代理角色里也关掉接管, 只保留告警和 `foreignProxy`。

## 17. 修复环境 (#163)

`hx-pxyd envfix` (或 `GET /api/v1/client/envfix`) 先列出预览, 什么都不改; 确认后 `--apply <ID>` / `--apply-all` 执行,
`--undo <备份 ID>` 撤销, `--backups` 列备份。契约见 CLIENT_API §3.9。
Qt 客户端: 设置 → 网络 →「修复环境」检测, 预览里只有可执行项带开关, 需 root 与只报告的项灰显并可复制手动命令;
「修复所选」只执行勾上的项, 之后列结果与备份, 每份备份可撤销。

- 只清 hx-pxy 自己的残留: 指向自己已不在听的端口的桌面代理与 environment.d 变量, 表 2468 已空且自己的 TUN 不在时的
  9100-9110 与 8990 ip rule, 服务本数据目录却不是当前托管的 Mihomo
- 与 Clash Verge 并存: Verge 的端口, ip rule (9000/2022), TUN, 进程, 自启项都不算残留, 最多只报告
- 需要 root 的 (`/etc/resolv.conf` 假 IP, nft, resolved) 只给手动命令; 不新增 sudo / pkexec
- 从不结束不属于 hx-pxy 的进程; 端口被外来进程占用只报告
- 每项改动前先写备份 (数据目录 `envfix/`), 撤销逆序写回; 结束的进程不能撤销
- 系统代理按后端查 (#182): KDE 会话里 GSettings 也查, 反之亦然。值指向本机没人听的端口, 且端口是 hx-pxy 的 (当前配置或实际端口,
  历史默认 7897 / 12334-12336 / 17897 起 64 个, 或 hx-pxyd 自己写的 environment.d 文件里的) 时可修复:
  hx-pxy 桌面代理开着就改成当前混合端口, 关着就改为不用代理; `verge.yaml` 里的端口算 Clash Verge 的, 其余端口不知归属, 都只报告。
  桌面代理开着且值就是当前端口 (Mihomo 没起) 不算残留; gsettings 由 hx-pxyd 补上会话总线地址后运行

注: 机主 2026-12-30 的 KDE 机器 GSettings 留着 0.3.17 共存端口 `manual 127.0.0.1:12334`, kioslaverc 是对的 17897,
Firefox 断网而诊断显示正常; 现在诊断的系统代理一层会标红, 修复环境把 GSettings 改回当前端口 (或关掉), 可撤销。

## 18. 服务与桌面代理两种角色 (#171)

客户端形态的 hx-pxyd 有两种角色, 存在客户端设置里 (`role`), 概览卡与托盘菜单可切, API 是 `PUT /role` (`CLIENT_API.md` §3.1):

| | 服务 (`service`) | 桌面代理 (`desktop`) |
|---|---|---|
| hx-pxy 自己的监听器, 代理服务, Agent/MCP, 客户端 API, 订阅, 测速 | 跑 | 跑 |
| TUN | 不开 (开关保留, 切回桌面代理时恢复) | 按开关 |
| 桌面系统代理 | 不写, 只还原自己以前写过的 | 按开关 |
| DNS | 不监听, 不劫持, 不用 fake-ip | 按配置 |
| 出站 / unified entry | 不绑网卡, 走系统路由 | 绑出口网卡 (别的 TUN 在时不绑) |
| Clash Verge | 一概不碰 | 确认切过来后接管 (§16) |
| 端口 | 避开 Clash 默认 (7890-7899, 9090, 9097) 与 Verge `verge.yaml` 里的, 改用 17897 起的空闲端口 | 按设置 |

- 默认: 没有角色的安装 (新装, 或从 0.3.18 及以前升级) 启动时定一次: 发现 Clash Verge (unit 或进程) 或别的接管默认路由的 TUN
  就是服务, 否则桌面代理; 之后不再自动改。
- 切到桌面代理时, 若 `status.role.takeover` 非空 (Verge GUI / 内核 / 自启项, 外来 TUN, 将打开的 TUN 或系统代理),
  客户端先列出这些让用户确认, 再带 `confirm: true` 提交。切回服务不用确认, 也不碰 Verge。
- 状态: `/status.role.summary` 与诊断结果的 `role` 用一句话说明当前角色。

## 19. 屏蔽 PCDN (#201)

B 站等视频站会把播放请求调度到 PCDN (用户家里的盒子) 与 MCDN 边缘。TUN 下这些连接先在本机完成握手, 再 DIRECT 拨号到边缘;
边缘失效时 (机主 2026-12-30: `ali-edge-v2.solseed.cn:8444` i/o timeout, `*.mountaintoys.cn` 的奇怪端口) 播放器以为连上了,
要等约 5 秒才回退正常 CDN。设置页「屏蔽 PCDN」(默认开, `blockPCDN`, `CLIENT_API.md` §3.1) 让这些连接被立刻 REJECT
(实测 45 ms 失败, 原来 5.06 s), 播放器马上改用正常 CDN。

- 名单随客户端发布 (`internal/dataplane/mihomo/pcdn.list`, 不联网更新), 编译成 inline 规则集 `hx-pcdn`, 排在订阅与增强层的规则之前
- 只收确定只用于 PCDN / P2P / STUN 的域名: B 站 `mcdn.bilivideo.*`, `szbdyd.com`, `solseed.cn`, `mountaintoys.cn`, 302 调度,
  `*pcdn*.biliapi.net`, `bilivideo.com|cn` 的 PCDN 端口 4480-4483/8082/9102; 迅雷 / 网心云 / 派欧云 / 云帆等 PCDN 厂商; 虎牙, 斗鱼,
  爱奇艺, 优酷, 快手, 腾讯, 搜狐, 喜马拉雅, 芒果 TV 的 P2P 域名。主 CDN (`upos-*`, `hdslb.com`, 各家主站) 不收, 单测逐个核对
- 升级说明: 内置版本发布前机主在全局 merge 里手加过同样的 `prepend-rules` (`# ===== hx-pcdn` 一段), 装上内置版本后删掉那一段

## 20. Google AI 分流 (#235)

Google 的 Code Assist / Gemini 按出口地区拒绝服务。订阅常用一条 `DOMAIN-KEYWORD,google` 把所有 Google 流量交给通用组,
机场出口即使在新加坡也可能被 Google 定位到 CN (机主 2027-01-01: Antigravity 报 `not currently available in your location`,
日志 `Detected location: CN`)。「Google AI 分流」(默认开, `routeGoogleAI`, `CLIENT_API.md` §3.1) 让这类流量只走 `Gemini 可用` 组里的出口

- 验货判 Gemini 时看 Gemini 自己报出的地区: 中国大陆, 香港, 澳门, 朝鲜, 伊朗, 古巴, 叙利亚, 俄罗斯, 白俄罗斯算不可用
- 名单随客户端发布 (`internal/dataplane/mihomo/google-ai.list`), 收 Google AI 专用的域名, 外加 Google 登录 `accounts.google.com` / `oauth2.googleapis.com` (Antigravity 登录与 Code Assist 同一地区, #237); 搜索, YouTube 仍听订阅
- 组 `hx-google-ai` 隐藏, url-test 选最快的可用出口; `Gemini 可用` 为空 (还没验到) 时不加规则
- 升级说明: 机主全局 merge 里手加的 `# ===== hx-google-ai` 一段 (#235 止血), 装上内置版本且 `Gemini 可用` 有成员后删掉

## 21. 智能选配 (#254)

机主问「能不能智能选配?」: 每个「用途 × 地区」槽自动停在分最高的节点上, 只用已有数据: 延迟测试, 网速结果 (#253), 纯净档 (#258)。接口与打分见 `CLIENT_API.md` §3.17

- 用途就是已有的组: 入口组和 IP 验货的分类组; 不新建组, 不改规则, 打开的槽只替用户在这个组上选成员。一个组只有一个当前成员, 所以同一用途只开一个地区
- 不抢用户: 手选过的组钉住, 只有取消钉住才会再动; 换节点要同一个候选连续两轮好 20%, 当前节点不通才立即换
- 有界: 与自动抽样同节奏, 每轮最多 4 个槽; 默认全关
- 这一版只有后端; Qt 界面另做


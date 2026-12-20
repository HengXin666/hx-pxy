# Agent Note: 客户端形态后端: Clash profile 合并进 hx-pxy 自己的数据面文档

Status: implemented

Decision-ID: client-profile-backend

## Code

- `cmd/hx-pxyd/client.go`
- `internal/api/client.go`
- `internal/clientprofile/model.go`
- `internal/dataplane/mihomo/client_controller.go`
- `internal/store/client_profiles.go`
- `internal/sysproxy/sysproxy.go`

## Problem

`HX_PXY_PROFILE=client` 要让 hx-pxyd 取代本机 Clash Verge Rev (规划与分期见 `docs/CLIENT.md`, 契约见 `docs/CLIENT_API.md`):
用户的 Clash 订阅与 Verge 增强层要原样生效, 同时 hx-pxy 自己的监听器, 共享入口, 统一入口 hub 不能被订阅覆盖或打断,
而且一台机器只能有一个数据面, 一个 TUN.

## Decision

- **一个 Mihomo, 一份文档.** `internal/clientprofile` 把 active profile 依次跑过本 profile 的 merge → rules → proxies →
  groups → script, 再跑全局 merge → script (Verge Rev 语义, 2 秒超时), 得到 `clientprofile.Document`.
  `internal/dataplane/mihomo` 的编译器 (`compiler_client.go`) 在自己的文档编完之后把它合并进去: hx-pxy 的 proxies /
  groups / listeners / sub-rules 在前, profile 的在后; profile 与 hx-pxy 自有名字冲突时报 `name_conflict`, 不静默覆盖.
  校验, 发布, 回滚全部沿用现有 `Manager.Apply`; 客户端写操作先 `ValidateClient` (同一编译 + 端口检查 + `mihomo -t`), 通过才落库.
- **规则顺序**: `PROCESS-NAME,hx-pxyd,DIRECT` → hx-pxy 中只匹配自己入站的规则 (`IN-NAME,` / `AND,((IN-NAME,` /
  `SUB-RULE,(IN-NAME,`) → profile 规则 → profile 没有 MATCH 时补 `MATCH,DIRECT`. hx-pxy 不带入站作用域的规则
  (服务端站点规则, `IN-TYPE,TUN`, reject 兜底, `MATCH,DIRECT`) 在客户端形态下丢弃: 它们只服务于服务端 TUN, 而客户端形态的 TUN
  与系统代理流量归 profile 管; 留着会让 reject 兜底吞掉全部桌面流量.
  有诊断监听器 `hx-diag` (`2026-12-20-client-diagnose.md`) 时第一条改为
  `AND,((PROCESS-NAME,hx-pxyd),(NOT,((IN-NAME,hx-diag)))),DIRECT`, 让守护进程的诊断请求照常过规则.
- **merge 的 `append-rules` 与 rules 层的 `append` 一样插在最后一条 MATCH 之前**: 追加在 MATCH 之后永远不会命中, 用户真实的全局
  Merge.yaml 就有 104 条 append-rules.
- **控制面独占的键**: `external-controller*`, `secret`, `external-ui*`, `tun`, `mode`, 各入站端口, `allow-lan`, `bind-address`,
  `interface-name` 等由控制面决定, profile 的值丢弃; profile 有 `dns` 时整体替换 hx-pxy 的 dns, TUN 开时强制 `dns.enable`.
  TUN 沿用 `hx-pxy-tun` 设备名与托管 TUN 的私网排除列表.
- **TUN 可用性**在数据面层判断 (`tun_availability.go`): 读 Mihomo 可执行文件的 `security.capability` xattr 看 CAP_NET_ADMIN
  (root 运行或 systemd 托管数据面视为可用), 用 `tunDevicePresent` 同一 sysfs 判据列出 hx-pxy-tun 以外的 UP TUN.
- **状态**: profile, 增强层, 每组已选节点存 SQLite (迁移 44); 订阅 URL 用主密钥 AEAD 封存, 对外只给 `scheme://host/…`;
  模式 / TUN / 系统代理 / 端口 / active 存 metadata `client_settings`. revision 只在内存, 写操作串行并支持 `If-Match`.
- **远程 profile 下载**复用订阅加载器; 直连失败后经 `hx-fastest` 抓取监听再试, 自动更新失败短退避
  (`.agents/notes/implemented/bug-fix/2026-12-20-client-profile-fetch-fallback.md`).
- **事件流**每个 SSE 请求一个处理 goroutine, 变更信号是容量 1 的合并信号通道, 流量与连接快照全局 900ms 复用一次
  (多个前端也只打一次控制器).
- **系统代理** (`internal/sysproxy`) 先写 `$XDG_STATE_HOME/hx-pxy/restore.json` 再改 KDE / GNOME / environment.d,
  关闭或正常退出按记录写回原值; 启动时记录还在而开关为关, 视为上次崩溃并还原. 记录时指向本机的代理视为 "未设置"
  (`.agents/notes/implemented/bug-fix/2026-12-20-sysproxy-restore-skips-local-proxy.md`), 守护进程 logger 经 `Config.WithLogger` 传入.
- **脚本引擎用 `github.com/dop251/goja`**: 纯 Go, 无 CGO, 不起外部进程, `Interrupt` 能硬性打断死循环; 只在编译与保存时运行.
- Verge 导入先把 Verge 目录里的 geo 数据库 (Country.mmdb, geoip.dat, geosite.dat, ASN.mmdb) 补进 Mihomo 主目录, 不覆盖已有文件; 否则 `mihomo -t` 会在校验时下载它们, 而下载本身要经过还没配好的代理

## Alternatives considered

- **另起一个独立客户端仓库.** 最强理由: 服务端与客户端发布节奏可以分开. 否决: 订阅, 规则, 入口与数据面编译会分叉成两份,
  正是刚收口的问题.
- **什么都不做 / 继续用 Verge.** 最强理由: 现成, 订阅与增强层都在 Verge 里. 否决: 两个 Mihomo 两个 TUN 正是回环根因 (docs/CLIENT.md §1).
- **客户端形态起第二个 Mihomo 只跑 profile.** 最强理由: 订阅与 hx-pxy 文档互不影响, 名字不会冲突. 否决: 又回到一台机器两个数据面,
  TUN 与出口互相捕获; AGENTS.md §8 也要求生产只有一个数据面.
- **把 profile 的节点导入 hx-pxy 自己的订阅 / 代理组模型.** 最强理由: 只有一套领域模型. 否决: Clash profile 的规则, 规则集,
  provider, 脚本无法无损映射进 hx-pxy 的组模型, Verge 增强层也就无法保持原语义.
- **用 otto 或外部 node 跑脚本.** otto 只支持 ES5 且没有可靠打断; 外部 node 多一个运行时依赖与进程. goja 两者都避免.
- **profile 名字冲突时自动改名.** 最强理由: 编译永不因冲突失败. 否决: 规则里引用的名字会悄悄指向别处, 契约要求 `name_conflict`.

## Consequences

- 服务端形态行为不变: 没有 ClientSource 时编译路径与以前相同, `/api/v1/client/*` 不注册.
- profile 编译失败 (例如脚本在刷新后抛错) 会让任何一次 Apply 失败, 数据面保持上一版.
- 特权助手 `hx-pxy-netd`, SO_MARK 策略路由, Qt 客户端不在本次范围, 提案保持 proposed.

## Testing

internal/clientprofile/compose_test.go (golden: 层顺序, append 在 MATCH 前, delete, merge 特殊键, 脚本超时);
internal/clientprofile/verge_test.go (合成 fixture; `HX_PXY_VERGE_SAMPLE` 指向真实目录时跑样本);
internal/dataplane/mihomo/compiler_client_test.go; internal/api/client_test.go; internal/sysproxy/sysproxy_test.go

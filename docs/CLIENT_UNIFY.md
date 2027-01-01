# 客户端与服务端合一: 桌面上的完整 hx-pxy

状态: U1 / U2 已实现 (`feat/client-unify-u1`), U3 已实现 (#35), U3b / U4 已实现 (#38 / #39), U5 已实现 (远程服务器:
`/api/v1/remotes` 登记, 透传与 SSH 隧道, Qt 服务器页与目标切换, 见 `docs/CLIENT_API.md` §7), U6 已实现 (远程终端经远程 2FA 打开与断线重连, 远程一键系统更新, 见 `docs/CLIENT_API.md` §7.4;
文件页未做; 验收只对 mock 与 Go 测试里的远程替身跑过, 未对真实远程跑) · 2026-12-20 · 前置: `docs/CLIENT.md`, `docs/CLIENT_API.md` · 决策记录:
`.agents/notes/proposed/architecture/2026-12-19-client-unify.md`, 已实现部分
`.agents/notes/implemented/architecture/2026-12-19-client-layer-on-server.md` · 架构图: `docs/img/client-unify.svg`

> **2026-12-19 决策更新**: 桌面守护进程就是现有的 **server 形态 hx-pxyd, 127.0.0.1:19090 不变**, 用
> `HX_PXY_CLIENT_LAYER=1` 挂上客户端层。HX-BCP 等下游已经在用 19090; BotArk 抢占 19090 的问题已在 BotArk 侧修复。
> 下文 §3.1, §4, §5, §8 已按此改写; 架构图中的 17390 以本文为准。

## 1. 问题

Qt 客户端 (`client/qt`) 目前只覆盖 Verge 式的订阅代理 (`/api/v1/client/*`: profile, 增强层, 代理组, 连接, 规则)。
用户要桌面端**同时拥有服务端形态的全部能力**:

- 自己添加节点: 协议节点 (分享链接 / YAML), 住宅渠道, 可 SSH 到达的服务器 (Mihomo `type: ssh` 节点)
- 当中转: 入站监听器, 共享入口, 统一入口与槽位, 出口路由与出口跟随
- 节点池与 Web 控制台的全部功能
- 远程管理服务器上的 hx-pxyd, 取代 SSH 上去手工操作

### 1.1 关键事实 (读代码得出)

1. **后端已经是超集.** `cmd/hx-pxyd/main.go` 在 client 形态下照常装配订阅, 节点, 代理组, 监听器, 共享入口, 统一入口,
   住宅, fleet, 告警, 终端等全部服务; `cmd/hx-pxyd/client.go` 只是**额外**挂上 `clientprofile`。
   `internal/api/server.go` 的 `routes()` 按服务是否为 nil 注册, 不看 profile。也就是说 client 形态的 hx-pxyd 已经能做中转。
2. **缺口在鉴权**: 本机令牌只放行 `/api/v1/client/*` (`internal/api/client.go`); 其余 `/api/v1/*` 走管理员 Session / API Key
   (`internal/api/auth.go requireAuth`)。管理员未初始化前这些路由在环回上是敞开的, 初始化后 Qt 拿着本机令牌访问会 401。
3. **缺口在同步**: `revision` 与 `state` 事件只覆盖 client 资源; 改监听器, 节点, 组不会让 Qt 收到失效通知。
4. **规则归属**: client 形态编译时丢弃 hx-pxy 不带入站作用域的规则 (站点规则, `IN-TYPE,TUN`, reject 兜底),
   只保留 `IN-NAME` 作用域的规则 (`compiler_client.go`)。所以中转 (监听器 → 组) 在桌面上正常工作, 而 TUN / 系统代理流量归 profile 管。
5. **端口**: 服务端管理口 `19090`, Qt 内置守护进程 `19390`, 统一入口 hub `27890` 都落在 18800–30000。曾与 BotArk 的 Mihomo
   (从 18800 起顺序分配) 冲突, 已在 BotArk 侧修复; 19090 有下游在用, 保留。
6. **远程**: Qt 只能连一个 base URL; 服务端形态没有 `/api/v1/client/*`, Qt 连上去会被判成"不是客户端"。

## 2. 服务端能力清单

"桌面" 列: ✅ 直接可用 · ◐ 可用但语义有变 · ✗ 只在服务器上有意义 (桌面隐藏, 走远程)

| 功能 | API | Web 页面 | 桌面 |
|---|---|---|---|
| 订阅源 (remote / inline / file) | `/api/v1/subscriptions[/{id}[/refresh]]` | 订阅与节点 | ✅ 与 Verge profile 并存, 两套模型不合并 |
| 节点池, 质量检测, 去重 | `/api/v1/nodes[/{id}]`, `/api/v1/node-settings` | 订阅与节点 | ✅ |
| 手动节点 (分享链接, YAML, ssh 节点) | inline 订阅源 (`nodeparse` 支持 ssh 等 17 种) | 订阅与节点 | ✅ Qt 加表单, 生成 inline 源 |
| 代理组 (select / url-test / fallback / 串联 / 并联) | `/api/v1/proxy-groups[/{id}]` | 代理服务 | ◐ 名字不能与 active profile 冲突 (`name_conflict`) |
| 代理服务 (组 + 监听器一体) | `/api/v1/proxy-services[/{id}]`, `/api/v1/quickstart` | 代理服务 | ✅ |
| 监听器 (http / socks / mixed / vless / vmess / trojan …) | `/api/v1/listeners[/{id}]` | 代理服务 | ◐ 默认环回; 开局域网需显式; 用户服务不能绑 <1024 |
| 共享入口 (7890 / 7891, 用户名区分) | `/api/v1/settings` `shared_inbound` | 全局配置 | ◐ ws 家族 (7891) 需要反代, 桌面一般只用 7890 |
| Docker 访问链接 | `/api/v1/listeners/{id}/docker-access`, `/api/v1/docker-access` | 代理服务 | ✅ 本机有 Docker 时 |
| 订阅分享 / 节点 JSON | `/sub/{token}`, `/nodes/{token}` | 代理服务 | ✅ 环回 / 局域网消费者 |
| Edge Relay (公网 ws 路径) | `/__hx-proxy__/…` | — | ✗ 需公网反代 |
| 统一入口, 租户, 槽位 | `/api/v1/entry[/nodes|/tenants|/slots]`, Clash 订阅 | 统一入口 | ✅ |
| 住宅代理供应商与渠道, 轮换 | `/api/v1/residential/*`, `/rot/`, `/ctl/` | 住宅代理 | ✅ |
| CF Worker fleet | `/api/v1/fleet/*` | 住宅代理 | ◐ 能跑, 但长驻部署任务默认关, 建议放服务器 |
| 配置中心 provision | `/provision/{token}` | 住宅代理 | ✗ 公开配置中心 |
| 站点别名 / 路由规则, MCP | `/api/v1/routing-rules[/apply]`, `/api/v1/mcp` | 站点别名 | ◐ 只有带入站作用域的规则生效 (§1.1-4) |
| 全局配置 (检测, DNS, 性能, TUN 出口组) | `/api/v1/settings` | 全局配置 | ◐ DNS / TUN / mode 归 client 覆盖层, 页面只显示检测与性能 |
| 出口网卡跟随宿主机 | `hostnetwork`, `/api/v1/system/network[/inspect|/operations]` | 全局配置 → 运行 | ✅ |
| 流量统计, 总览 | `/api/v1/traffic`, `/api/v1/overview/stream` | 总览 | ✅ |
| 日志 / 连接 | `/api/v1/logs/stream`, `/api/v1/connections` | 总览 | ✅ (client 已有同类) |
| 告警与邮件 | `/api/v1/alerts[/{id}]` | 告警 | ✅ 价值低, 放设置 |
| 备份 / 导出 | `/api/v1/backups`, `/api/v1/exports` | 备份 | ✅ |
| 数据面状态 / 应用 | `/api/v1/dataplane/{status,apply}` | 关于 | ✅ |
| 系统更新 (install.sh) | `/api/v1/system/update` | 关于 | ✗ 桌面走 AppImage 自更新 |
| 终端, 文件, 磁盘, Docker 容器 | `/api/v1/terminal/*`, `/api/v1/system/{resources,disk}`, `/api/v1/docker/containers` | 终端 | ✗ 本机不需要; 远程时使用 |
| 管理员, 2FA, API Key | `/api/v1/auth/*` | 登录 | ◐ 本机用本机令牌; API Key 用于远程 |
| 能力目录 | `/api/v1/capabilities` | — | ✅ |

## 3. 目标架构

### 3.1 结论: 桌面上只有一个 hx-pxyd, 同时带两套能力

```text
Qt 客户端 ─┐  REST + SSE + 本机令牌 (环回)
Web 控制台 ─┤
            ▼
   hx-pxyd (server 形态 + HX_PXY_CLIENT_LAYER=1, 127.0.0.1:19090)
   ├─ clientprofile: 订阅 profile + 增强层, TUN, 系统代理      (已有)
   ├─ 服务端能力: 节点池, 代理组, 监听器, 共享入口, 统一入口, 住宅 (已有, 只补鉴权与事件)
   └─ remotes: 远程服务器登记 + API 透传                       (新增)
            ▼                                   ▼ HTTPS + API Key / SSH 隧道
   受管 Mihomo (唯一数据面, 唯一 TUN)          远程 hx-pxyd (server, 19090)
```

- 桌面守护进程 = **server 形态 + 客户端层** (`HX_PXY_CLIENT_LAYER=1`): 只听环回, 有 TUN / 系统代理 / profile 覆盖层;
  能力集 = server 全部 + client 覆盖层。不新增 profile 名字, 不改 `HX_PXY_PROFILE` 取值; client 形态保留给 AppImage 内置守护进程 (后备)。
- server 形态上客户端层是**可选**的: 合并失败 (`name_conflict`, 客户端端口被占) 时数据面退回纯服务端文档, 下游监听器不断,
  原因见 `dataplane/status.client_layer_error` 与 `client/status.dataplane.lastApplyError`。
- Qt 的新页面 (节点, 中转/入口, 出口) **直接用服务端路由**, 不复制一套 `/api/v1/client/nodes`。这样同一页面代码连本机和连远程都能用。
- 远程管理由**本机守护进程**登记并透传: Qt 和 Web 控制台都只连本机, 换一个路径前缀就是在管远程。远程 API Key 用主密钥 AEAD 存在本机库里,
  不落 Qt 设置文件。透传的是管理请求, 不是用户流量, 不违反 AGENTS.md §1 / §8。

理由:

1. 后端已经是超集 (§1.1-1), 合一的成本只剩鉴权, 事件, 端口和 UI。
2. 一台机器一个数据面一个 TUN (AGENTS.md §8, CLIENT.md §2) — 任何"再起一个 server 守护进程"的方案都会把回环带回来。
3. 一个库, 一套 revision: 中转与订阅代理的名字冲突, 端口冲突能在同一次编译里校验, 而不是两个进程各自成功、运行时打架。

### 3.2 备选 (都否决)

| 方案 | 最强理由 | 否决原因 |
|---|---|---|
| **什么都不做**: client 守护进程已注册服务端路由也带 Web 控制台, 让用户在浏览器 `127.0.0.1:<port>` 里做中转 | 零代码, 今天就能用 | 回到"两套界面" (CLIENT.md §1-2); 管理员初始化后本机令牌无权访问; 无远程管理; Qt 收不到中转变更 |
| **桌面同时跑 server 形态系统服务 + client 形态用户服务**, Qt 两头连 | 中转在系统服务里, 注销也不断; root 助手 (终端) 现成 | 两个 Mihomo 两个数据面, 正是回环根因; 两个库两套端口, 名字与端口冲突只能运行时发现 |
| **桌面不做中转, 节点与中转只在远程服务器上**, Qt 只加远程页 | 桌面最轻, 无局域网暴露面 | 不满足"桌面自己加节点, 当中转" 的需求; 断网或服务器挂时本机服务失去出口 |
| **Qt 直接连远程** (远程 URL + Key 存 Qt 设置) | 不改后端, 不经本机中转 | Web 控制台用不了同一份登记; Key 存在明文设置; SSH 隧道要 Qt 自己管理进程; 两个前端各写一遍 |
| **QtWebEngine 内嵌 Web 控制台** | 页面一次到齐 | 违反 AGENTS.md §2 (Qt Quick + C++); AppImage 多百 MB Chromium; 两套交互风格 |
| **为桌面复制一套 `/api/v1/client/nodes` 等路由** | Qt 只认一个前缀, 鉴权不用动 | 两套 DTO 与校验分叉; 远程 (server 形态) 没有这些路由, 页面无法复用 |

## 4. 端口规划

决策 (2026-12-19): **桌面管理口保留 127.0.0.1:19090。** 下游 (HX-BCP 等) 已经用它; 与 BotArk 的冲突已在 BotArk 侧修复。
其余端口只有真的撞了才搬。

| 用途 | 桌面 (server 形态 + 客户端层) | 服务器 (server 形态) |
|---|---|---|
| 管理 API + Web 控制台 | **127.0.0.1:19090 不变** | 127.0.0.1:19090 不变 |
| Qt 内置守护进程 (client 形态, 后备) | 127.0.0.1:19390, 仅当 19090 不可用时启动 | — |
| 统一入口 hub (Mihomo 环回) | 27890 (`HX_PXY_ENTRY_HUB_PORT`, 撞了再改) | 27890 不变 |
| 统一入口 | `HX_PXY_ENTRY_LISTEN` (常用 7880) | 不变 |
| 共享入口 standard / websocket | 7890 / 7891 | 不变 |
| client mixed (系统代理) | `client_settings.ports.mixed` (默认 7897; 用户机器 12333) | — |
| 住宅内部监听器 | 32000–41999 (见 §9 风险) | 不变 |
| Mihomo External Controller | Unix Socket | 不变 |

- 端口默认值一个都不改; 环境变量照旧可覆盖。
- Qt 发现顺序: `HX_PXY_URL` / 设置页 → **19090**: `GET /api/v1/system/info` (本机免鉴权) 的 `features` 含 `client` 且
  `client_token_file` 可读 (或设了 `HX_PXY_CLIENT_TOKEN_FILE`) 就直接用 → 否则 19390 上已在跑的内置守护进程 → 否则启动内置守护进程于 19390。
  老守护进程的 `system/info` 没有 `features` 时退回 `/api/v1/client/status` 探测 (404 = 无客户端层)。

## 5. 数据迁移

现状: server 形态守护进程 (19090, 中转, 节点, 分享令牌都在它的数据目录) 和 AppImage 内置 client 守护进程
(`~/.local/share/hx-pxy-client`, 19390, profile 与增强层)。两边 schema 同源 (44 号迁移起含 client 表)。
**以 server 数据目录为基底**, 只把客户端层搬进去, 所以中转, 分享令牌, 住宅渠道, 主密钥都原地不动, `/sub/` `/rot/` 令牌天然有效。

离线命令 `hx-pxyd adopt --from <内置客户端数据目录> [--data-dir <server 数据目录>] [--dry-run] [--json]` (已实现, `internal/adopt`):

1. 源目录只读: 实例锁用只读共享锁探测 (源守护进程在跑则拒绝), 库与 WAL 复制到临时目录再打开, 主密钥只读不创建。
2. 目标守护进程必须停: adopt 持有目标实例锁直到结束。目标默认取 `HX_PXY_DATA_DIR` / `HX_PXY_DATABASE` / `HX_PXY_MASTER_KEY`。
3. 搬入: `client_profiles` (订阅 URL 用源主密钥解开, 目标主密钥重新封存, 不落明文), `client_enhancements` (全局与各 profile),
   `client_selections`, metadata `client_settings` (active profile 没搬成时置空); 缺的 geo 数据库补进目标 `runtime/` (不覆盖)。
   不搬 `client-token` (目标有自己的), 不碰任何服务端表。
4. 一个事务写入, 全成或全不成。按主键比较, 内容相同的行不写; 第二次运行零写入 (幂等)。
   Verge uid 已被目标里另一个 profile 占用时跳过该 profile 并在报告里标 `conflict`。
5. `--dry-run` 在目标库的临时副本上真跑一遍事务并报告, 目标与源都不变 (目标守护进程运行中也可以 dry-run)。
6. 之后以 `HX_PXY_CLIENT_LAYER=1` 启动 server 守护进程; 停用 AppImage 内置守护进程 (`systemctl --user disable --now hx-pxy-client-daemon`)。

## 6. Qt 客户端需要的 API

### 6.1 复用 (不改路由, 只改鉴权)

节点, 订阅源, 代理组, 代理服务, 监听器, Docker 访问, 共享入口设置, 统一入口, 住宅, 路由规则, 流量, 日志, 连接, 备份, 数据面, 能力目录 —
全部按 §2 的现有服务端路由调用, DTO 以能力目录 `/api/v1/capabilities` 与 `internal/api` 为准。Qt 侧按资源加 C++ 客户端与 `QAbstractListModel`。

### 6.2 改动

| 项 | 内容 |
|---|---|
| 本机令牌 = 本机管理员 (已实现) | 有客户端层时, 直连环回 (无 `X-Forwarded-For` / `X-Real-IP` / `Forwarded` / `X-Forwarded-Host`) 且带正确本机令牌的请求对 `/api/v1/*` 视为管理员 (无 CSRF, 同 API Key, 受建组护栏约束); `/api/v1/terminal/*` 不认本机令牌, 仍要会话 + 2FA |
| `GET /api/v1/system/info` 加字段 (已实现) | `profile` (`server`/`client`), `features` (已注册服务族, 如 `nodes`,`listeners`,`entry`,`residential`,`terminal`,`events`,`client`), `revision`, 只给本机的 `client_token_file`; 本机调用免鉴权 (发现用) |
| 通用事件流 `GET /api/v1/events` (已实现) | 两种形态都有; `state` 事件 `{revision, kind, id}`; `kind` 取路由首段 (`nodes`,`listeners`,`settings` …), 命名空间 `client`/`residential`/`fleet`/`entry`/`system`/`dataplane` 取前两段 (`client/profiles`); 首个事件与慢读者补发为 `kind:"*"`。`/api/v1/client/events` 保留 |
| revision 覆盖全部写操作 (已实现) | 认证之内的中间件: `/api/v1/*` 非 GET 且 2xx 时 `revision++`; `auth/*`, `terminal/*`, `mcp` 不计。起点为启动时毫秒时间戳 |
| 后台变更也发事件 (未做) | 订阅定时刷新, 节点检测批次, 住宅轮换完成时各发一次 `state` (合并信号, 不逐节点) |

### 6.3 新增: 远程服务器

| 路由 | 说明 |
|---|---|
| `GET/POST /api/v1/remotes`, `PUT/DELETE /api/v1/remotes/{id}` | 登记: `name`, `transport` (`https` \| `ssh`), `url` (https) 或 `ssh` (`host`,`port`,`user`,`identity_file`,`remote_port`=19090), `api_key` (只写, AEAD 存储, 读出为掩码) |
| `POST /api/v1/remotes/{id}/test` | 连通性 + `system/info`: 版本, profile, features, 延迟; 错误 code: `unreachable` `unauthorized` `version_skew` `tls_error` |
| `ANY /api/v1/remotes/{id}/api/{path...}` | 透传到远程 `/api/v1/{path}`, 注入 `Authorization: Bearer <api_key>`; SSE 流式转发 (Flush, 心跳); 请求体 ≤ 4 MiB, 超时 30 s (SSE 除外); 只允许 `/api/v1/` 下路径, 拒绝 `auth/*` 写操作 |
| `ssh` 传输 | 守护进程按需起 `ssh -N -L 127.0.0.1:<随机>:127.0.0.1:<remote_port>` (OpenSSH, 用户自己的 `~/.ssh/config` 与 agent), 有界: 每个远程至多一个隧道, 空闲 10 分钟关闭, 进程随守护进程退出; 不在 hx-pxy 里实现 SSH |
| 终端 (U6) | `POST/DELETE /api/v1/remotes/{id}/terminal/session` 用 API Key + 验证码换远程 2FA 会话, 守护进程只在内存持有; `GET /api/v1/remotes/{id}/api/terminal/ws` 做 WebSocket 透传; 2FA 仍在远程完成 |

Qt 的"连接目标"抽象: `Target { local | remote(id) }`, API 客户端 base = 本机 或 本机 + `/api/v1/remotes/{id}/api`; 所有页面只依赖这个 base 与 `features`。

## 7. Qt 页面

现有: 总览, 代理 (组), 配置 (profile), 规则, 连接, 日志, 设置。新增四页, 侧栏分"本机订阅"与"节点与中转"两组; 连远程时隐藏"本机订阅"组。

| 页 | 内容 | 主要 API |
|---|---|---|
| **节点** | 订阅源列表 (刷新, 间隔, 错误); 节点池表 (协议, 地区, 延迟, 可用率, 来源, 筛选/搜索, 上千行用 C++ 模型); 手动添加: 粘贴分享链接 / Clash YAML / **SSH 服务器表单** (host, port, user, 私钥或密码) → 生成 inline 源 "手动节点"; 住宅供应商与渠道 tab | `subscriptions`, `nodes`, `node-settings`, `residential/*` |
| **中转 / 入口** | 代理服务列表 (组 → 监听器, 协议, 端口, 认证, 绑定环回/局域网开关并显示风险提示); 共享入口 (用户名 → 组, 一条 URL); 统一入口租户与槽位; 每项: 复制 `export http_proxy=…`, Clash 订阅链接, Docker 访问地址, 分享令牌重置 | `proxy-services`, `listeners`, `settings.shared_inbound`, `entry/*`, `docker-access` |
| **出口** | 代理组 (成员, 类型, 当前选择, 串联/并联, 检测策略, 谁在用: 经哪个代理服务入口的哪些程序, 本机守护进程启动以来); 出口网卡与跟随状态; 站点别名 (仅入站作用域规则, 页面写明); 与 active profile 名字冲突即时提示 | `proxy-groups`, `listeners`, `client/listeners/usage` (`consumers`), `system/network*`, `routing-rules` |
| **端口映射** (#100, 只在本机) | SSH 本地转发 (`ssh -N -L`) 列表: 名称, 本机地址 (复制), 远端地址, 经过的 SSH 主机; 状态灯与失败时 ssh 的最后一行错误; 开关, 重启, 新建 / 编辑, 删除; 发现手写的 systemd 用户单元时横幅一键接管 (失败回滚), 已接管的可交还; SSE `forwards` 实时更新 | `/api/v1/client/forwards*` (`docs/CLIENT_API.md` §3.8) |
| **服务器** | 远程列表 (状态灯, 版本, 数据面, 今日流量); 添加 (HTTPS + API Key / SSH 隧道); "切换到此服务器" 把整个窗口的目标换成远程; 远程专属: 告警, 备份, 系统更新 (U6), 终端 (U6, 独立的终端页), 文件 (后期) | `remotes/*`, 透传后的全部服务端路由 |

约束沿用: 单文件 ≤ 500 行, QML 不拼 JSON, 列表走 `QAbstractListModel` 增量更新, 截图入 `docs/screenshots/`。

## 8. 分期与验收

| 期 | 内容 | 验收标准 |
|---|---|---|
| U0 端口 | 桌面守护进程 = 19090 上的 server 形态 (不搬); hub / 入口端口只在撞车时用环境变量改; BotArk 冲突已在 BotArk 侧修复 | 19090 与下游照旧可用; 现有测试全过 |
| U1 鉴权与事件 (已实现) | `HX_PXY_CLIENT_LAYER=1` 让 server 形态挂客户端层 (可选合并, 冲突降级); 本机令牌覆盖 `/api/v1/*`; `system/info` 加 `profile/features/revision/client_token_file`; `/api/v1/events` + revision 中间件; Qt 先探 19090 (§4)。后台变更事件留待后续 | 管理员已初始化时本机令牌 `GET /api/v1/nodes` 200, 带转发头或非环回 401, 终端路由 401; 写后事件流收到 `state`; 冲突时服务端文档照常应用 |
| U2 迁移 (已实现) | `hx-pxyd adopt --from <client 数据目录>` (§5); Qt 引导未做 | fixture: client 库 (profile, 增强层, 已选节点, 设置) → server 数据目录: URL 用目标主密钥重新封存, 服务端数据不动, 再跑零写入, dry-run 与真跑后源目录逐字节不变 |
| U3 节点 + 出口页 | Qt 节点页 (含 SSH 表单), 出口页 | E2E: Qt 粘贴 vless 链接与添加 SSH 节点 → 节点池出现并检测 → 建组 → 建环回监听器 → `curl -x` 真实请求成功 → 流量统计有数; 与 profile 同名组提示 `name_conflict` 且数据面保持上一版 |
| U4 中转/入口页 | 代理服务, 共享入口, 统一入口, Docker 访问 | 局域网另一台机器经桌面共享入口 (用户名选组) 出网; 统一入口槽位切换后出口 IP 变化; 关掉局域网开关后外部连接被拒 |
| U5 远程服务器 | `remotes` 登记 + 透传 + SSH 隧道; Qt 服务器页与目标切换 | 对一台 server 形态 hx-pxyd (19090) 经 HTTPS+API Key 与经 SSH 隧道各完成: 加节点, 建监听器, 改统一入口槽位, 查日志; CLIENT.md §7 清单中除终端外全部不再需要 SSH shell; API Key 不出现在日志与 Qt 设置文件 |
| U6 远程终端与更新 (已实现, 文件页除外) | WS 透传; Qt 终端/文件页; 远程系统更新 | 远程终端经 2FA 打开, 断网重连恢复; 远程一键更新后版本号变化 |

每期独立合入, 每期带 Agent Note 更新与 `docs/CLIENT_API.md` 同步; U1 之前 Qt 不做新页面。

## 9. 风险

| 风险 | 缓解 |
|---|---|
| 中转随用户会话退出而断 (用户服务) | 设置页提供"注销后保持运行" (`loginctl enable-linger`, 需用户确认一次); 文档写明 |
| profile 组的 `include-all` 在合并文档里收进服务端约 8000 个 `hx-node-*`, 用户流量被均衡到服务端节点 (2026-12-20 实测) | 合并时 include-all 只看 profile 自己的节点与 provider, 按 Mihomo 的排序与 filter 语义显式展开; `hx-fastest` 同样 (`.agents/notes/implemented/bug-fix/2026-12-20-client-include-all-sees-profile-only.md`) |
| hx-pxy 组名与 Clash profile 名字冲突 | 客户端改动预校验报 `name_conflict` 不落库; server 形态上已落库的冲突让数据面退回纯服务端文档 (下游不断) 并在状态里报出; Qt 出口页即时校验 |
| 桌面监听器暴露在局域网 | 默认环回; 局域网需逐项开关, 必须带认证 (共享入口用户名+密码); 页面显示暴露地址 |
| 本机令牌权限扩大到全部管理 API | 只认环回来源; 文件 0600; 终端类路由仍要 2FA; 令牌可在设置页轮换 |
| 透传让本机守护进程进入远程管理路径 | 只透传 `/api/v1/` 管理请求, 体积/超时有界, 不透传用户代理流量; 禁止透传 `auth/*` 写; 日志脱敏 Authorization |
| 远程版本落后 (缺路由或字段) | `test` 读 `features` 与版本, 页面按 features 隐藏; 版本过旧返回 `version_skew` 并提示更新 |
| SSH 隧道进程泄漏 | 每远程至多一个, 有所有者与空闲关闭, 守护进程退出时回收; 测试覆盖 kill 场景 |
| adopt 需要 root 读系统服务目录 | 只复制不改源; pkexec 单次授权; 失败回滚到"什么都没发生" |
| TUN / 系统代理流量不走 hx-pxy 站点规则 (§1.1-4), 用户误以为生效 | 出口页与站点别名页写明作用域; 后续若要让站点规则作用于桌面流量, 另立决策 |
| 住宅内部端口 32000–41999 与临时端口段重叠 | 既有问题, 本期不改; 记录, 后续单独评估移出 |
| Qt 页面量翻倍, 文件膨胀 | 每资源一个 C++ 客户端 + 模型, QML 页拆子组件, 守 500 行 |
| revision 中间件误报 (写失败也加) | 只在 2xx 时加; 单测覆盖 4xx/5xx 不变 |

## 10. 不做

- 不新增第三种 profile, 不另起仓库
- 不在 hx-pxy 内实现 SSH 协议 (远程隧道用系统 OpenSSH; SSH 节点由 Mihomo 实现)
- 不把 Clash profile 的节点导入 hx-pxy 节点池 (见 client-profile-backend note 的否决理由)
- 桌面不启用 Edge Relay 公网路径, provision 配置中心, install.sh 系统更新

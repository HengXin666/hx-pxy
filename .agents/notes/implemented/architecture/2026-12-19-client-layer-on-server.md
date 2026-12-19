# Agent Note: 桌面守护进程 = 19090 上的 server 形态 hx-pxyd 加客户端层

Status: implemented

Decision-ID: client-layer-on-server

## Code

- `cmd/hx-pxyd/client.go`
- `internal/adopt/adopt.go`
- `internal/api/events.go`
- `internal/config/config.go`
- `internal/dataplane/mihomo/compiler_client.go`
- `internal/instance/running.go`

## Problem

`docs/CLIENT_UNIFY.md` (提案 `.agents/notes/proposed/architecture/2026-12-19-client-unify.md`) 要桌面上只有一个 hx-pxyd,
同时带服务端全部能力和 Verge 式客户端层. 用户机器上已经跑着 server 形态的 hx-pxyd (HX-webx 托管, 127.0.0.1:19090),
HX-BCP 等下游服务直接用这个管理口; AppImage 另带一个 client 形态守护进程 (19390). 原设计把桌面守护进程改成 client 形态并换到 17390,
等于让所有下游改地址; BotArk 抢占 19090 的问题用户已在 BotArk 侧修掉, 换端口的理由不复存在. 用户决定: 越简单越好, 保留 19090.

## Decision

- **合一的守护进程就是现有的 server 形态 hx-pxyd**, 用 `HX_PXY_CLIENT_LAYER=1` (`config.ClientLayer`, `HasClientLayer()`) 挂上客户端层
  (`cmd/hx-pxyd/client.go`): `/api/v1/client/*`, Clash profile, TUN, 系统代理, 与服务端监听器共用同一个 Mihomo, 同一份编译文档.
  `HX_PXY_PROFILE` 取值与端口都不变; client 形态照旧可用 (AppImage 内置守护进程, 19390 只作后备).
- **在 server 形态上客户端层是可选的** (`compiler_client.go compileServing`, `Compiler.SetClientOptional`): 合并失败 (`name_conflict`,
  客户端端口被占, profile 读不出) 时编译退回纯服务端文档, 原因写进 `Compiled.ClientLayerError` → `dataplane/status.client_layer_error`
  → `/api/v1/client/status.dataplane.lastApplyError`, 并记 ERROR 日志. 下游消费者的监听器不能因为桌面 profile 的名字撞车而断.
  客户端改动的预校验 (`ValidateClient`, 带 override 的 `compileWith`) 仍然直接报 `name_conflict`; 纯 client 形态仍然整次失败.
- **本机令牌 = 本机管理员** (`internal/api/local_auth.go`): `client-token` 对全部 `/api/v1/*` 有效, 终端族 `/api/v1/terminal/*` 除外
  (它们走原会话 + 2FA). 只认"直连环回": `RemoteAddr` 是环回且没有 `X-Forwarded-For` / `X-Real-IP` / `Forwarded` / `X-Forwarded-Host`
  —— 同机反代 (nginx, Caddy, SSH 隧道) 也从环回连进来, 只看地址会把远程请求当成本机. 令牌会话标为 `MachineCredential`,
  所以"API 不得新建组"护栏 (`guard.go`) 对它同样生效: 令牌文件桌面用户的任何进程都能读.
- **发现**: `GET /api/v1/system/info` 对本机调用者免鉴权, 新增 `profile`, `features` (已注册服务族, 含 `client`, `events`),
  `revision`, 以及只给本机调用者的 `client_token_file` 绝对路径. Qt 先探 19090: features 含 `client` 且令牌文件可读 → 直接用;
  令牌不可读且没有 `HX_PXY_CLIENT_TOKEN_FILE` → 启动内置守护进程 (19390); 老守护进程没有 features → 只在内置端口 19390 上退回 `/api/v1/client/status` 探测 (401/404); 其它端口没有 features 一律当 Server —
  老的 server 形态 (HX-webx 托管的 19090) 的全局鉴权在路由前对 `/api/v1/client/*` 也回 401, 曾被误认成客户端 (2026-12-19, 0.2.1).
- **全局事件** (`internal/api/events.go`): `GET /api/v1/events` 推 `state {revision, kind, id}`; 中间件 `trackWrites` 在认证之内,
  `/api/v1/*` 非 GET 且 2xx 时 `revision+1`. revision 起点是启动时的毫秒时间戳 (重启不回退, 在 JS 安全整数内); 每个流有界缓冲 64,
  慢读者丢积压改发一次 `kind:"*"` (全量重载); 最多 32 个流. `auth/*`, `terminal/*`, `mcp` 不计.
- **adopt 方向**: `hx-pxyd adopt --from <内置客户端数据目录>` 把 profile, 增强层, 已选节点, `client_settings` 搬进 server 数据目录
  (`internal/adopt`). 源目录只读 (库先复制到临时目录再打开, 锁用只读共享锁探测); 目标守护进程必须停 (持有实例锁); URL 用源主密钥解开,
  目标主密钥重新封存; 一个事务写入; 按主键比较, 第二次运行零写入; `--dry-run` 在目标的临时副本上真跑一遍再报告. 不复制 `client-token`
  (服务端有自己的), geo 数据库只补缺不覆盖.

## Alternatives considered

- **什么都不做: 继续两个守护进程 (19090 server + 19390 client).** 最强理由: 零改动, 今天两个都在跑. 否决: 两个 Mihomo 两套数据面
  (回环根因, AGENTS.md §8); Qt 只看得到 19390, 中转与节点仍要开浏览器; 名字与端口冲突只能运行时发现.
- **按原设计把桌面守护进程改成 client 形态并搬到 17390.** 最强理由: 远离 18800–30000. 否决: BotArk 冲突已修, 换端口只换来所有下游
  (HX-BCP 等) 改地址和一次迁移; 用户明确要最简单.
- **客户端层在 server 形态上也是必选 (冲突即整次编译失败).** 最强理由: 与 client 形态一致, 冲突不会被"降级"掩盖.
  否决: 一个桌面 profile 的组名就能让所有下游的监听器停掉; 降级 + 状态字段 + ERROR 日志既不静默也不连坐.
- **本机令牌只看 `RemoteAddr`.** 最强理由: 简单, 与原 `/api/v1/client/*` 一致. 否决: 同机反代后面的公网请求也是环回地址.
- **`system/info` 继续要求鉴权, Qt 用 `/api/v1/client/status` 的 401/404 区分.** 最强理由: 不新增免鉴权面. 否决: Qt 拿不到令牌路径,
  只能猜数据目录; 暴露给本机的只是版本, 特性列表和一个路径, 令牌文件本身仍是 0600.
- **revision 中间件放在认证之外.** 否决: 被拒的写也会经过它; 放在里面只有被接纳且 2xx 的写才计数.

## Consequences

- 一个 server 形态守护进程开了客户端层后, 服务端 TUN 设置与非入站作用域的站点规则不再进文档 (客户端层接管 TUN / 系统代理流量,
  见 `2026-12-19-client-profile-backend.md`); 降级时它们回来.
- 后台变更 (订阅定时刷新, 节点检测, 住宅轮换) 还不发全局事件; 客户端层自己的 `/api/v1/client/events` 不变.
- 端口不动, 所以 `docs/CLIENT_UNIFY.md` U0 只剩"hub / 入口端口撞了才搬".

## Testing

internal/api/unify_test.go (本机令牌: 环回/转发头/非环回/终端/护栏; system/info 发现; revision 只在成功写时前进; 事件流; 有界);
internal/dataplane/mihomo/compiler_client_layer_test.go (合并, 冲突降级, 源失败降级, 预校验仍报冲突);
internal/adopt/adopt_test.go (dry-run 不写, 重新封存, 幂等, 源目录逐字节不变, 拒绝运行中的守护进程, Verge uid 冲突);
internal/instance/running_test.go; internal/config/config_test.go; cmd/hx-pxyd/adopt_test.go;
client/qt/tests/test_daemon_launcher.cpp (19090 优先, 令牌不可读回退 19390, system/info 解析,
`defaultProberOldServerIsNotClient`: 假的老 server 守护进程对一切 /api/v1/* 回 401, 断言判成 Server 且不探 client/status).

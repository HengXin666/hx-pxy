# Agent Note: 远程服务器 (U5): 本机守护进程登记远程 hx-pxyd 并透传管理 API

Status: implemented

Decision-ID: remote-servers

## Code

- `internal/remote/service.go`
- `internal/api/remotes.go`
- `internal/store/remotes.go`
- `client/qt/src/core/server_remotes.cpp`
- `client/qt/src/models/remote_rows.cpp`

## Problem

`docs/CLIENT_UNIFY.md` §6.3 与 §8 U5: 桌面要管理服务器上的 hx-pxyd, 不再 SSH 上去手工操作 (`docs/CLIENT.md` §7)。
Qt 与 Web 控制台都只连本机守护进程, 远程的地址, API Key 与 SSH 隧道不能散落在前端, API Key 不能进日志, 事件,
错误体与 Qt 设置文件。

## Implementation

- `internal/remote`: 登记 (`Input` → 规范化 → `store.RemoteRecord`), API Key 用主密钥 AEAD 封存 (附加数据
  `remote-api-key:<id>`), 读出只给 `api_key_masked`; `Dial` 给出一次请求的去处 (`Endpoint{Base, APIKey}`);
  `Test` 读远程 `system/info`, 再在要鉴权的路由 (`dataplane/status`, 没有数据面时 `backups`) 上证明 Key, 有 `traffic`
  时汇总今日 (本机零点起) 监听器流量; 结果留在内存给列表的状态灯
- `internal/remote/tunnel.go`: ssh 传输用系统 OpenSSH `ssh -N -L 127.0.0.1:<空闲>:127.0.0.1:<remote_port>`,
  `BatchMode`, `ExitOnForwardFailure`, 主机放在 `--` 之后; 每个远程至多一个进程, 引用计数, 最后一个请求结束后
  10 分钟关闭, 远程改动或删除时关闭, 守护进程退出时 `Close` 回收, Linux 上另有 `Pdeathsig`
- `internal/api/remotes.go`, `remote_proxy.go`: `GET/POST /remotes`, `GET/PUT/DELETE /remotes/{id}`,
  `POST /remotes/{id}/test`, `ANY /remotes/{id}/api/{path...}` (`httputil.ReverseProxy`)
- 迁移 45 `remotes`; 能力目录 `remote.*`; `system/info.features` 加 `remotes`

## Decision

- 透传只到远程 `/api/v1/`: 编码的点段与 `%2F` 拒绝; `auth/*` 写拒绝 (403); WebSocket 升级回 501 (U6); 请求体 ≤ 4 MiB;
  普通应答 30 s, `text/event-stream` 应答在响应头到达后取消计时, 逐事件 Flush, 每次写前延长写截止时间以越过
  服务器的 `WriteTimeout`。心跳由远程自己的流发, 透传不插入
- 出站去掉本机凭据与转发头 (`Authorization`, `Cookie`, `X-API-Key`, `X-CSRF-Token`, `Forwarded`, `X-Forwarded-*`,
  `X-Real-IP`), 只放远程 Key; 回来的 `Set-Cookie` 丢掉
- 远程回 401 改写为 502 `remote_unauthorized`: 本机的 401 表示调用者自己的本机凭据错了, 客户端不能因为远程 Key 被拒就丢掉本机令牌。
  透传与登记的错误体里连接类 code 都带 `remote_` 前缀 (`remote_unreachable`, `remote_tls_error`, `remote_timeout`),
  `test` 结果里的 `code` 用 §6.3 的原名 (它是结果字段, 不是错误体)
- 透传写不改本机 revision, 也不经本机 gzip: 远程有自己的 revision 与事件流 (经透传读 `events`), 编码原样透过
- 连接失败分类为 `unreachable` (含 ssh 的 stderr 尾部), `tls_error`, `unauthorized`, `version_skew` (`system/info`
  没有 `features`, 即 U1 之前的守护进程, 或不是 hx-pxyd); 错误消息去掉 `*url.Error` 的方法与 URL
- `https` 传输允许明文 http 只到环回主机 (本机或用户自己的转发); 其他一律 https
- `test` 对已知远程总是 200, 失败也是结果 (`ok:false` + `code`), 列表据此画状态灯; 未知远程 404

## Alternatives considered

- **什么都不做, 继续 SSH 上去操作或开远程 Web 控制台。** 最强理由: 零代码, 远程 Web 控制台已有全部功能。否决: 这正是
  U5 要取代的流程; Qt 页面无法复用, 每台服务器一套登录
- **Qt 直接连远程 (URL 与 Key 存在 Qt 设置里)。** 最强理由: 不改后端, 不多一跳。否决: Key 落明文设置文件; SSH 隧道
  要 Qt 自己管进程; Web 控制台用不了同一份登记 (`CLIENT_UNIFY.md` §3.2 已否决)
- **在 Go 里实现 SSH 客户端 (`x/crypto/ssh`)。** 最强理由: 不依赖外部程序, 能精确控制生命周期。否决: 要重做用户的
  `~/.ssh/config`, known_hosts, agent 与跳板; `CLIENT_UNIFY.md` §10 明确不做
- **透传保留远程 401。** 最强理由: 原样转发最透明。否决: 客户端把 401 当作本机令牌失效, 会误清凭据

## Consequences

- 本机守护进程进入远程管理路径, 但只转管理请求, 不转用户流量 (AGENTS.md §1, §8)
- ssh 传输依赖守护进程环境里的 `SSH_AUTH_SOCK` 或免口令私钥; 系统服务没有 agent 时用 `identity_file`
- 未知主机密钥由用户的 `~/.ssh/config` 决定, `BatchMode` 下会失败并把 ssh 的原话报成 `unreachable`
- 远程终端 (WebSocket 透传) 留给 U6

## Testing

`go test ./internal/remote`: 输入校验 (ssh 字段不能以 `-` 开头, 明文 http 只到环回), 参数向量, 掩码, 封存与 PUT 保留 /
清空 Key, `test` 的成功 (版本, 数据面, 今日流量) 与 `unauthorized` / `version_skew` / `unreachable` / `tls_error`,
测试二进制自己扮演 `ssh` 做端口转发: 两次 `Dial` 共用一个隧道, 空闲关闭后端口不再接受, `Close` 杀掉活隧道, ssh 认证失败报
`unreachable` 并带 stderr。`go test ./internal/api -run Remote`: 掩码与 test, 远程 Key 被拒为 502 `remote_unauthorized`,
透传 GET (查询串原样) / POST, 本机 Cookie / CSRF / 转发头不到远程, `auth/*` 写 403, 编码点段 400, 超过 4 MiB 413,
透传写不改本机 revision, SSE 在远程未关流时逐事件到达且不被 gzip, 日志里没有 Key。
`client/qt/tests/test_remotes_page.cpp` (`remotes_page`): 行与文案, 表单, 目标切换只挪服务端页且本机令牌不发给远程,
对 mock 与对真实 hx-pxyd 各跑一遍切换。

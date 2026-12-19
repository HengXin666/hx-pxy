# Agent Note: 远程终端与远程系统更新 (U6): 本机守护进程持有远程 2FA 会话并透传终端 WebSocket

Status: implemented

Decision-ID: remote-terminal

## Code

- `internal/api/remote_terminal.go`
- `internal/auth/two_factor_session.go`

## Problem

`docs/CLIENT_UNIFY.md` §8 U6: 桌面管理远程 hx-pxyd (U5, `2026-12-20-remote-servers.md`) 后, 只剩终端和系统更新还要
SSH 上去。远程的终端路由只认通过了 2FA 的管理员 cookie 会话, 不认 API Key; 本机守护进程只有远程的 API Key, 不能也不该
登录远程 (没有远程的密码)。2FA 必须仍由远程自己校验, 会话凭据与 API Key 一样不能到达 Qt, 日志与设置文件。终端是双向流,
桌面网络会断, 断线后要自己回来, 且 2FA 会话过期时不能无限重试。

## Implementation

- 远程 (`internal/auth/two_factor_session.go`, `internal/api/auth_two_factor_session.go`): `POST /api/v1/auth/2fa/session`
  只收 API Key 调用者, 用 API Key + 当前 TOTP 码换一个 2FA 窗口已打开的管理员会话 (`token`, `csrf_token`, `expires_at`,
  绝对上限 12 h; 2FA 窗口仍按 `twoFactorVerificationTTL` 过期, 打开的终端续期)。错码计入同一个限流器 (按 API Key 哈希 +
  客户端地址), 浏览器会话回 403 `two_factor_session_requires_api_key`
- 本机 (`internal/api/remote_terminal.go`): `POST /api/v1/remotes/{id}/terminal/session {"code"}` 把码交给远程, 把会话留在
  内存 (`remoteTerminalSessions`, 按远程 id, 不落盘, 不回给调用者), 回 `{"status":"verified","expires_at"}`; 重复验证时
  注销旧会话。`DELETE` 忘掉会话并尽力在远程 `auth/logout`。远程改动或删除时丢弃会话
- 透传 (`internal/api/remote_proxy.go`): `terminal/*` 带持有的会话 (Cookie, 写请求加 `X-CSRF-Token`) 而不是 API Key; 没有会话
  回 403 `remote_terminal_requires_two_factor_verification`; 远程在终端路由回 401 (会话过期) 时丢弃会话并改写成同一个 403。
  只有 `GET terminal/ws` 允许 WebSocket 升级, `Origin` 必须是本机守护进程或缺省 (桌面客户端), 出站去掉 `Origin`;
  101 之后 `ReverseProxy` 双向拷贝, 不受 30 s 应答计时
- 系统更新: 不加新路由, 客户端经透传 `POST remotes/{id}/api/system/update` (远程用 API Key 鉴权, 不要 2FA step-up, 202)
- Qt: `client/qt/src/core/remote_terminal.cpp` 的状态机 idle → checking (`terminal/status`) → code → verifying →
  connecting → connected; 断线进 reconnecting, 退避 1 s 翻倍到 15 s, 每次重试先查状态, 所以过期的 2FA 落到 code
  而不是循环; 2FA 未开, 终端关闭, 远程过旧, Key 被拒落到 failed。10 s 发 ping, 25 s 没有任何帧视为断路并重连;
  远程回报的 `cwd` 原样回送, 重连回到原目录。`client/qt/src/models/terminal_buffer.cpp` 是行式渲染: `\r`, `\b`, Tab (只移
  光标), CSI C D G K P @ 与 2J/3J 作用在末行, 其余转义 (颜色, OSC, 光标寻址) 丢弃, 跨块的 UTF-8 与转义序列续接, 最多
  3000 行。`ServerRemotes::update` 发更新后每 3 s 测一次远程, 版本变化即成功, 5 分钟超时
- 界面: `qml/TerminalPage.qml` (第 13 页, 侧栏只在目标是远程且远程有 `terminal` 时出现), 服务器页每行加「系统更新」
  (先确认) 与「打开终端」(不是当前目标时先切换); mock (`client/qt/mock/terminal.go`) 用最小 RFC 6455 实现假 shell,
  固定验证码 123456, `/mock/terminal/drop` 断开所有终端连接, `system/update` 一秒后把版本加一个补丁号

## Decision

- 2FA 在远程校验, 本机只转交一次性码并持有会话: 远程的终端授权模型不变, 本机不需要远程密码, Qt 只用本机令牌
- 会话只在内存: 守护进程重启后要求重新输入验证码, 不新增需要加密存储的秘密
- 终端路由不带 API Key: 远程的终端仍只接受过了 2FA 的会话, API Key 泄露不等于拿到 shell
- 过期统一成本机 403 `remote_terminal_requires_two_factor_verification`, 不透出远程 401, 与 U5 「本机 401 只表示本机凭据错」一致
- 客户端是行式终端而不是终端仿真器: 覆盖 shell 的行编辑与命令输出, 不引入 Qt 里没有的 VT 仿真依赖; 全屏程序
  (vim, top, less) 不显示, 页面写明
- WebSocket 只开 `terminal/ws` 一条: AGENTS.md §2 「只有真正双向场景才使用 WebSocket」

## Alternatives considered

- **什么都不做, 终端与更新继续 SSH 上去或开远程 Web 控制台。** 最强理由: 零代码, 远程 Web 控制台已有终端与更新。否决:
  U6 的验收就是不再为这两件事离开桌面; U5 之后只剩它们需要第二套登录
- **复用现有: 让终端路由接受 API Key。** 最强理由: 透传已带 Key, 不需要会话交换。否决: Key 是长期机器凭据, 存在桌面上;
  接受它等于把远程 shell 的门槛从 2FA 降到一个 Key
- **本机存远程的管理员密码, 走正常登录 + 2FA。** 最强理由: 与浏览器流程完全相同。否决: 多一个需要恢复的高价值秘密,
  密码改了桌面就坏; 用户也不愿把服务器密码交给桌面
- **Qt 直连远程的 `terminal/ws`。** 最强理由: 少一跳, 不改透传。否决: SSH 隧道传输只有守护进程能用, 会话与 Key 都要进 Qt
  (`CLIENT_UNIFY.md` §3.2 已否决前端直连)
- **在 Qt 里做完整终端仿真 (或嵌入 xterm.js / QTermWidget)。** 最强理由: vim, top 能用。否决: Qt Quick 没有现成控件,
  QTermWidget 是 Widgets 且 GPL, WebEngine 体积大; 远程管理的常见操作是 systemctl / journalctl / 编辑小文件, 行式足够,
  全屏程序留给 SSH

## Consequences

- 远程需要升级到有 `POST /auth/2fa/session` 的版本, 旧版本回 `remote_terminal_unsupported`, 服务器页先「系统更新」
- 远程没开 2FA 时终端不开 (`two_factor_not_enabled`), 与远程自己的 Web 控制台规则一致
- 本机守护进程重启或远程改动后要重新输入验证码; 一个远程同时只有一个持有的会话
- 远程系统更新会重启远程 hx-pxyd, 管理与终端连接断开片刻, 终端自动重连; 更新失败或超时时提示查看 `journalctl -u hx-pxy-update`
- U6 的「文件页」未做, 留在 `docs/CLIENT_UNIFY.md` §8

## Testing

`go test ./internal/auth -run TwoFactorSession`: 2FA 未配置 / 未开启, 未知与吊销的 Key, 错码; 换到的会话 2FA 已验证, 绝对过期 12 h,
2FA 窗口到期后变回未验证。`go test ./internal/api -run 'Remote|TwoFactorSession'`: 远程路由无凭据 401, 浏览器会话 403, 错码 422;
本机经远程替身: 终端路由在验证前 403 且不到远程, 错码透过, 会话不回给客户端, 终端路由只带会话 (写带会话的 CSRF) 不带 Key 与本机凭据,
远程结束会话后要求重新验证, `DELETE` 在远程注销; WebSocket 经透传双向且活过缩短的应答计时, 非 `terminal/ws` 升级 501, 跨站 Origin 403,
会话过期时 WebSocket 要求新码; 经透传的系统更新; 日志里没有会话与 Key。
`ctest -R remote_terminal` (`client/qt/tests/test_remote_terminal.cpp`): 行式渲染 (行编辑, Tab, 颜色与 OSC 丢弃, 分块输入,
清屏, 通知行, 行数上限), WebSocket 地址, 状态与验证应答的去向; 设了 `HXPXY_MOCK_URL` / `HXPXY_MOCK_TOKEN_FILE` 时对 mock 跑 错码 → 正确码,
命令与目录回报, 断线自动重连回到原目录, 忘记会话后要求重新验证, 系统更新后版本 1.9.0 → 1.9.1。终端页的键盘处理 (Tab, Ctrl+C, ↑ ↓) 没有自动化测试。
截图: mock 守护进程上 `--screenshot-pages servers,servers-remote,terminal-code,terminal`, 深浅两套 (`docs/screenshots/client-terminal-*.png`,
`client-servers-*.png`)。

# Agent Note: 客户端形态发现 Clash Verge 时接管, 不再只告警

Status: implemented

Decision-ID: verge-takeover

## Code

- `internal/clientprofile/verge_takeover.go`

## Problem

#146: 2026-12-28 开机, systemd 的 xdg-autostart 生成器照样拉起改名为 `Clash Verge.desktop.disabled-by-hark` 的自启项
(改名不算禁用). Verge GUI 经 root 的 clash-verge-service (unix 套接字 `/run/clash-verge-service/service.sock`
上的 HTTP, `POST /clash/start`) 起了 verge-mihomo, 开 TUN (fake-ip 198.18.0.1/16, auto-redirect, 不排除 virbr0),
21:10:30 到 21:13:58; 中间 GUI 退出一次又被拉起, 内核也跟着停了再起. hx-pxyd 0.3.15 只打一条
"Clash Verge is still installed/running" 的 WARN, 端口和 TUN 都让给了 Verge, KVM 客户机拿到 fake-ip, 断网.
日志里两次 `DELETE /clash/stop` 都和 Verge GUI 的 app 单元结束同一时刻 (相差不到 0.1 秒), 是 GUI 退出时自己发的;
hx-pxy 里没有任何代码发它, 也没有接管路径.

## Decision

- `VergeTakeover` 在守护进程启动 (`Service.Startup` -> `warnForeignProxy`, 在第一次 Apply 之前) 发现 Verge 的
  unit 或进程时跑一次, 按顺序:
  1. 给同一 UID 的 `clash-verge` / `verge-mihomo` / `verge-mihomo-alpha` 发 SIGTERM (不碰自己, 不碰 root 进程,
     僵尸不算活), 最多等 3 秒, 还在的 SIGKILL. 先停 GUI, 否则它会再起内核.
  2. 向 clash-verge-service 的套接字发 `DELETE /clash/stop` (GUI 退出时也是这样), 3 秒超时;
     套接字不存在, 没权限, 非 2xx 都只记 WARN, 继续往下.
  3. `$XDG_CONFIG_HOME/autostart` (默认 `~/.config/autostart`) 里文件名或 `[Desktop Entry]` 的 `Exec=` 提到
     Clash Verge 的项 (包括 `*.disabled-*` 这类改名的), 在 `[Desktop Entry]` 写 `Hidden=true`
     (XDG autostart 规范, systemd-xdg-autostart-generator 和 Plasma 都认). 已是 true 不写; 原子替换, 保留权限.
  4. 清掉检测缓存, 照常 Apply 自己的 TUN 和端口.
- 每做成一件事记一条 WARN; 失败的步骤各记一条 WARN. `HX_PXY_VERGE_TAKEOVER=0|off|false|no` 关掉接管, 回到只告警 (2026-12-29 起只在桌面代理角色有意义).
- 逻辑全在新文件里, `verge_detect.go` 只多一个 `Takeover` 字段和一行调用, 不动 `service*.go` / `dataplane.go`.

## Update 2026-12-29 (#171)

- 接管只在桌面代理角色且是用户切过来的时候跑 (`Role=desktop`, `RoleReason=user`), 见 `2026-12-29-service-role.md`; 服务角色和默认得来的桌面代理都不碰 Verge。
- GUI 单独先停, SIGTERM 后等 15 秒: Linux 上 Verge 收到 SIGTERM 走退出流程 (clash-verge-signal), 用自己的所有者会话让服务停内核并还原它的系统代理;
  3 秒就 SIGKILL 会打断它, 内核按 desired state 继续开着 TUN。之后才停剩下的侧车内核 (3 秒)。
- 只有还有 `verge-mihomo` 活着 (任何 UID) 才发 `DELETE /clash/stop`。clash-verge-service 2.7+ 回 401/403/422 记为 `CoreNeedsOwner`,
  打一条 WARN 让用户从 Verge 托盘退出或关它的服务模式, 不再当作失败重试。

## Alternatives considered

- **什么都不做 (保持 #51 R3 的只读告警).** 最强理由: 不替用户停别家的程序, 没有误杀风险. 否决: 告警没人看,
  开机就是 Verge 抢 TUN, 虚拟机被 fake-ip 污染; 文档 §2 早已定了客户端形态下一台机器只有 hx-pxy 一个 TUN.
- **复用现有: 和外来 TUN 共存 (让路, redir-host, 不开 fake-ip).** 最强理由: 不碰 Verge, 另有改动在做.
  否决: 让路只保证 hx-pxy 自己不出错, Verge 的 TUN 仍在, 客户机照样拿到 198.18/16; 两者互补, 不互相替代.
- **`pkexec systemctl disable --now clash-verge-service`.** 最强理由: 从根上去掉 root 服务. 否决: 开机守护进程
  不能弹授权框; 服务本身没有 owner 时不起内核, 停 GUI + 停内核 + 隐藏自启就够了.
- **删除或移走自启项.** 最强理由: 最彻底. 否决: 改的是用户的文件, `Hidden=true` 是规范里的禁用方式, 可还原, 幂等.
- **周期性重复接管.** 最强理由: 盖住开机时 GUI 晚于 hx-pxyd 启动的竞态. 否决: 要一个常驻 goroutine 去杀进程;
  自启项隐藏后下次开机就没有 GUI 了, 这次的竞态只剩第一次.

## Consequences

- 客户端形态的 hx-pxyd 启动时会结束用户的 Clash Verge GUI 并停它的内核; 想并用 Verge 须设 `HX_PXY_VERGE_TAKEOVER=off`.
- 同一次开机里, 晚于 hx-pxyd 才启动的 Verge GUI 不会被停 (下次开机起自启项已隐藏).
- clash-verge-service 的 unit 不改, 仍会开机启动, 但没有 GUI 请求就不起内核.

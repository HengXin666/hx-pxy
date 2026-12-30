# Agent Note: 一键诊断: 逐层查链路, 红灯给原因与修复建议

Status: implemented

Decision-ID: checkup-chain

## Code

- `internal/checkup/service.go`
- `internal/api/client_checkup.go`
- `cmd/hx-pxyd/checkup.go`

## Problem

Issue #162。#53 的分阶段诊断只量一个网址, 默认数据面, 配置, 订阅, TUN 和系统代理都没问题。故障在更前面时
(订阅回 HTTP 403 导致 41 个监听器因 `pinned_node_unavailable` 被扣下, Clash Verge 或别的 TUN 占着路由,
系统代理读回不对, DNS 没被劫持), 主人只能翻日志。要一键在 10 秒内说清哪一层断了。

## Implementation

- 数据形状: `internal/checkup/facts.go` 的 `Facts`, 每层一个 `Probe[T]` (`Ran` 没接这个来源, `Err` 读失败或 `timeout`)
- 取事实: `service.go` 各层同时读, 每层自己的时限 (状态 3 s, 列表 2 s, /proc 与路由 1 s, DNS 3 s, 直连 5 s, 出口 7 s),
  总时限 9 s; `probe` 在时限到时放弃那一层 (读它的 goroutine 由自己的 ctx 结束); 一次只跑一个 (`ErrBusy`)
- 来源: 客户端 `Status` + `ListProfiles`, `ExplainRoute` (不探测) 再对出口 `ProxyDelay`, DIRECT 测 generate_204,
  服务端订阅 `List`, `mihomo.Manager.Status` 与新加的 `WithheldByReason` (按原因数被扣下的监听器),
  `host.go` 读 /proc/*/comm, `ip route get 1.1.1.1`, 系统解析 www.google.com;
  `Sources.Proxies` 读每个系统代理后端与其端口是否有人听 (系统代理层的判定见 proxy-stale-check, #182)
- 判定: `verdict.go` 有序表 `chain`, 每项写明依赖; 依赖失败则 `skip` 并指向根因, 只有第一处断点是红的;
  各层判定在 `verdict_layers.go`, `verdict_network.go`, 纯函数, `verdict_test.go` 表驱动
- 修复: `repair.go` 的 `Registry`; 检查只写 `action`, 登记了才 `repairable`; `POST /checkup/repair` 跑修复后再查一遍。
  `cmd/hx-pxyd/checkup.go` 登记 `apply_config` (重新激活当前 profile) 与 `refresh_sources` (只刷新上次失败的远程 profile
  和启用的服务端订阅); 挂了 `/envfix` 时 `Offer` 客户端动作 `open_envfix`, 守护进程对它回 400 `client_action`
- 系统层的红灯 (系统代理读回不对, 别的 Mihomo, 直连不通时可能的 ip rule 残留) 的动作是 `open_envfix`: Qt 的
  `Checkup::repair` 不发请求, 发 `envFixRequested`, `CheckupDialog` 在上面打开修复环境的预览
- 脱敏: `redact.go` 对所有输出文字: URL 只留 scheme 与主机, `token=` 等值与长十六进制串打码, 家目录换 `~`
- 接口: `internal/api/client_checkup.go` (`WithCheckup`, 409 `checkup_busy`, 404 `unknown_action`); 接线
  `cmd/hx-pxyd/checkup.go`, 只在有客户端层时挂
- 命令行: `hx-pxyd diagnose` 不带 URL 跑体检 (`diagnose_checkup.go`), 带 URL 仍是 #53
- Qt: `client/qt/src/core/checkup.cpp` (请求, 解析, 导出文本, `tests/test_checkup.cpp`), `qml/CheckupDialog.qml`,
  概览页标题栏「诊断」; mock `client/qt/mock/checkup.go` 用同一个 `checkup.Evaluate`; 截图 `overview-checkup`
- 文档: `docs/CLIENT_API.md` §3.10, `docs/CLIENT.md` §13
- #190 加了代理模式, 系统时间两层, 订阅额度, 同组抽测, resolv.conf 假 DNS, 远程隧道单元, `manual` 复制命令和 `rule_mode` `best_node`
  两个修复, 见 quick-triage; 体检框里 `open_envfix` 改为就地展开修复环境预览

## Decision

- 判定与取事实分开: 取事实可能慢, 可能超时, 判定是纯函数, 可以对任意组合的事实做表驱动测试, mock 也直接复用
- 一层超时算 `warn` 不算 `fail`: 读不到不等于坏了, 不让一个慢的 systemctl 把整条链判红
- 依赖链让一个原因只亮一盏红灯: Mihomo 不在时配置, 直连, 出口都标「先修好「数据面 Mihomo」」
- 订阅失败本身是 `warn` (用的还是上次成功的快照); 有监听器被扣下才是 `fail`, 那时走它们的程序确实连不上
- 别的 TUN 在且数据面已让路共存 (`coexist`) 时冲突与路由都算通过, 不再要求公网走 hx-pxy-tun
- 体检自己只做不碰系统的修复 (应用配置, 刷新订阅); 改桌面与系统状态的一律经修复环境的预览, 由人勾选, 带备份可撤销 (#163)
- Clash Verge 的发现没有动作 (删掉了 `stop_verge`): 与 Verge 并存时 hx-pxy 只报告; `reapply_system_proxy` 也删掉, 改由预览清理

## Alternatives considered

- **什么都不做, 继续用 #53 的单网址诊断加日志。** 最强理由: 不加代码。否决: 故障在订阅, 冲突, 系统代理这几层时单网址诊断看不出, #162 就是为此开的
- **复用 #53 的分阶段诊断, 往里加层。** 最强理由: 已有接口与对话框。否决: 它按一个请求的阶段计时, 体检按层取事实再判定, 两者数据形状不同; 只复用了它的出口测速与解释路由
- **体检直接修系统层 (重写系统代理, 删 ip rule, 结束进程)。** 最强理由: 一步到位。否决: 改系统状态要预览, 备份与撤销, 且不能碰 Clash Verge; 交给修复环境 (#163), 体检只打开它的预览

## Consequences

- 系统层红灯的修复要守护进程挂了 `/envfix` (Linux); 别的平台这些检查没有按钮, 只给文字建议
- ip rule 残留在体检里没有单独的事实, 只在直连不通时提示打开修复环境; 由修复环境的检测器负责
- 新的修复动作要先在 `report.go` 定 id, 再在 `cmd/hx-pxyd/checkup.go` 登记或 `Offer`

## Testing

`go test ./internal/checkup ./internal/api -run Checkup ./cmd/hx-pxyd -run 'Checkup|Diagnose'`: 判定表, 时限, 修复登记与客户端动作;
Qt `ctest -R 'checkup|env_fix'`: 失败链显示修复按钮, `open_envfix` 不发请求而打开修复环境预览

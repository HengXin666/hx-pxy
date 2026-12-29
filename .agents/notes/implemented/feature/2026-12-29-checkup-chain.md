# Agent Note: 一键诊断: 逐层查链路, 红灯给原因与修复建议

Status: implemented

Decision-ID: checkup-chain

## Code

- `internal/checkup/service.go`
- `internal/checkup/verdict.go`
- `internal/api/client_checkup.go`
- `cmd/hx-pxyd/checkup.go`
- `cmd/hx-pxyd/diagnose_checkup.go`
- `client/qt/src/core/checkup.cpp`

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
  `host.go` 读 /proc/*/comm, `ip route get 1.1.1.1`, 系统解析 www.google.com
- 判定: `verdict.go` 有序表 `chain`, 每项写明依赖; 依赖失败则 `skip` 并指向根因, 只有第一处断点是红的;
  各层判定在 `verdict_layers.go`, `verdict_network.go`, 纯函数, `verdict_test.go` 表驱动
- 修复: `repair.go` 的 `Registry` 起始为空; 检查只写 `action`, 有登记的修复者才 `repairable`; `POST /checkup/repair`
  跑修复后再查一遍。环境修复 (#163) 往 `Service.Repairs()` 登记
- 脱敏: `redact.go` 对所有输出文字: URL 只留 scheme 与主机, `token=` 等值与长十六进制串打码, 家目录换 `~`
- 接口: `internal/api/client_checkup.go` (`WithCheckup`, 409 `checkup_busy`, 404 `unknown_action`); 接线
  `cmd/hx-pxyd/checkup.go`, 只在有客户端层时挂
- 命令行: `hx-pxyd diagnose` 不带 URL 跑体检 (`diagnose_checkup.go`), 带 URL 仍是 #53
- Qt: `client/qt/src/core/checkup.cpp` (请求, 解析, 导出文本, `tests/test_checkup.cpp`), `qml/CheckupDialog.qml`,
  概览页标题栏「诊断」; mock `client/qt/mock/checkup.go` 用同一个 `checkup.Evaluate`; 截图 `overview-checkup`
- 文档: `docs/CLIENT_API.md` §3.10, `docs/CLIENT.md` §13

## Decision

- 判定与取事实分开: 取事实可能慢, 可能超时, 判定是纯函数, 可以对任意组合的事实做表驱动测试, mock 也直接复用
- 一层超时算 `warn` 不算 `fail`: 读不到不等于坏了, 不让一个慢的 systemctl 把整条链判红
- 依赖链让一个原因只亮一盏红灯: Mihomo 不在时配置, 直连, 出口都标「先修好「数据面 Mihomo」」
- 订阅失败本身是 `warn` (用的还是上次成功的快照); 有监听器被扣下才是 `fail`, 那时走它们的程序确实连不上
- 别的 TUN 在且数据面已让路共存 (`coexist`) 时冲突与路由都算通过, 不再要求公网走 hx-pxy-tun
- 本版不登记任何修复者: 修复动作要改桌面与系统状态, 归 #163 带预览与撤销去做, 这里只留挂钩

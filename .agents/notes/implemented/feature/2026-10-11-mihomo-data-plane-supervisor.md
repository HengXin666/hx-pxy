# Agent Note: Mihomo 数据面由控制面自己看护 (进程退出自动拉起)

Status: implemented

Decision-ID: mihomo-data-plane-supervisor

## Code

- `internal/dataplane/mihomo/supervisor.go`

## Problem

Manager 只在被调用 (Apply/Status) 时顺带检查 mihomo 进程是否还活着
(refreshProcessLocked), 进程退出后 status.State 变成 "failed" 就**没人再拉起**。

实测后果 (2026-10-11): mihomo 退出后 **7890 端口无人监听**, 而控制面 hx-pxyd
仍然健康 —— 表现为"代理看起来在跑", 但所有走 7890 的请求全部 000 失败。
故障被静默吞掉, 且没有任何组件负责恢复。

## Decision

新增 `internal/dataplane/mihomo/supervisor.go`: 控制面自己起一个看护 goroutine,
周期性检查数据面, 不可用就用**当前 active 配置**拉起。在 `cmd/hx-pxyd/main.go`
构造 Manager 后挂接 `StartSupervisor`, `Close` 里 `StopSupervisor`。

## Evidence (实机验证, 2026-10-11 13:48)

```
杀前  PID=41974  7890=1
kill -9 后       7890=0        <- 端口真的没了
等 42s 后 PID=42383 7890=1     <- 自动拉起, 端口恢复
```

日志 (`.tmp/run/logs/backend.log`):

```
13:41:04  Mihomo supervisor started      (interval 15s)
13:41:19  Mihomo restarted by supervisor
13:42:34  Mihomo restarted by supervisor
```

## 三条设计约束 (都踩过才定下来)

1. **判据是"端口真的在听", 不是"进程句柄非空"**
   进程在但端口没起 (配置错误/端口占用) 同样是故障 —— `listenersReadyLocked`
   逐个拨 active 监听端口。只判句柄会漏掉这类半死状态。

2. **没有被 Apply 接受过的配置时不拉起, 而是重做 Apply**
   判据是 `lastCompiled.YAML == nil` (原来的 `status.ActiveConfig == ""` 恒为假,
   NewManager 就填了路径)。此时磁盘上的 active.yaml 是上一次运行留下的,
   拉起它等于跑旧配置。上次 Apply 失败 (`State == "failed"`) 就由看护重做完整
   Apply (重新编译, 客户端层, entry, 成员记录都走一遍), 计入熔断窗口。

4. **在跑且端口在听就记为 running**
   拉起后 `waitReadyLocked` 通过, 或某次检查发现进程在且端口在听而
   `status.Running` 为假, 就置 `Running=true, State="running"`, 清 `LastError`。
   控制器调用 (`controllerCall`, `TrafficSnapshot`, `ReadGroup` ...) 都先看
   `status.Running`, 不置它数据面就永远被当成没运行。

5. **数据面空闲时不拉起** (#48)
   被接受的文档没有监听, 代理和 TUN (`Compiled.idle`) 时 Manager 有意停了 mihomo,
   磁盘上的 active.yaml 还是上一版; 看护直接返回, 不然删掉的监听又回来。

6. **外来 TUN 消失后让客户端 TUN 回来** (#48)
   编译时外来 TUN 在, 客户端 TUN 被让出, 记 `Compiled.TUNWithheld`。看护在数据面
   在跑且外来 TUN 已无时重做一次 Apply; 重试计入独立的 `tunRetries` 窗口 (10 分钟 5 次),
   用尽只是不再试, 不熔断在跑的数据面。Apply 失败会回滚到在跑的文档。

3. **熔断: 10 分钟内 5 次放弃**
   崩溃循环必须停 —— 达上限后写 `status.LastError` 交给人看, 不做无界重试
   (AGENTS.md §5 禁止无界重试/无界 goroutine)。

## 踩过的坑 (别再犯)

- **`startLocked` 里不要顺手置 `Running=true`**: 我为了让日志显示 PID 而加了
  `m.status.Running = true`, 结果看护误以为已恢复、不再处理, 而 mihomo 实际
  **配置没加载完、端口根本没起** —— 7890 变 0。
  修法: 只记 `status.PID`, 运行状态一律以端口拨号为准。

- **看护拉起后忘了置 `Running=true`** (2026-12-20, #48 修): `startLocked` 不置 Running
  是对的, 但看护随后只在 "进程在且端口在听" 时 return, 没有任何地方再置它。
  实机: hx-pxyd 启动时 Clash 占着 12333, 首次 Apply 失败; 15s 后看护用旧
  active.yaml 拉起 mihomo, 端口全起, 但 `dataplane.running=false` 永不自愈,
  每分钟 "collect Mihomo traffic snapshot: mihomo is not running"。
  回归测试: `supervisor_test.go`。
- **熔断覆盖原因**: 熔断时的 LastError 保留最后一次失败原因, 只在刚熔断时写一次。

## Consequences

- 数据面进程退出/端口消失后最长 15s 自动恢复, 不再需要人工发现与重启。
- 外部托管的 mihomo (`WithExternalProcess`) 不归本进程管, 看护直接跳过。
- 已有被接受的配置时, 看护只复用 active 配置, 不自行改配置; 还没有时它重做的是
  Apply 本身, 配置正确性仍由 Apply 负责。
- 端口冲突一直不消失时, 10 分钟内最多重做 5 次 Apply, 之后等窗口滑出再试。
- 接管的 Mihomo 跑的是旧二进制时 (`pending_restart`), 看护在它连接数为 0 或排空超时后用当前二进制重启它,
  不计入熔断 (2026-12-20-lossless-update-adopt-dataplane.md)。

## Alternatives considered

- **什么都不做 (靠 systemd Restart=)**: 最强理由是外部进程管理器本就该干这件事,
  且本仓也支持 external 模式。但本机 hx-pxy 由 `run.sh` 起的、非 systemd 单元,
  没有 Restart 兜底; 而且即便有 systemd, 它也不知道"要重新 Apply 哪份配置"
  (它只会重放同一条命令)。故仍需要控制面内建看护 —— 否决。
- **把检查塞进 Status() 被调用时**: 最省事, 但没人调 Status 就永远不检查,
  正是本次故障的成因 —— 否决。
- **每 1s 高频检查**: 恢复更快, 但 15s 已足够 (故障窗口可接受),
  且高频拨号会对数据面造成额外负担 —— 否决。

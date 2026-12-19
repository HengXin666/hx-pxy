# Agent Note: 受管 Mihomo 出口网卡在启动后持续跟随宿主机

Status: implemented

Decision-ID: egress-follows-host-after-startup

## Code

- `cmd/hx-pxyd/main.go`
- `internal/dataplane/mihomo/egress_watch.go`

## Problem

出口网卡原来只在控制面启动时解析一次 (`cmd/hx-pxyd/main.go` 调 `ResolveEgressInterface`)。
开机时 hx-pxy 先于 Clash Verge 的 TUN 起来, `auto` 看不到 TUN 就不绑定, 之后 TUN 起来也不会重判,
受管 Mihomo 的全部上游拨号和健康检查都被宿主机 TUN 捕获, 经 Verge 机场节点双跳。

2026-12-18 本机实测: verge-mihomo 占 1679% CPU, 宿主机负载 38; 暂停 hx-pxyd 与受管 Mihomo 后
verge-mihomo 降到 9%; 重启 hx-pxy 让它绑上 `wlo1` 后 verge-mihomo 34%, 负载 13.7。
`active.yaml` 在重启前没有 `interface-name`, 重启后为 `interface-name: wlo1`。

这只是"宿主机网络在启动后变化"这一类里的一种, 同类状态一并列出:

1. `off` 类取值: 整个运行期不绑定, 无需跟随
2. `auto`, 启动后 TUN 才起来: 应绑定默认路由网卡 (本次故障)
3. `auto`, TUN 消失: 应解除绑定, 跟随系统路由
4. 默认路由换了网卡 (Wi-Fi 与有线切换): 应改绑新网卡
5. 解析失败 (无默认路由, 网卡不存在或已关闭): 保持当前绑定, 只在连续失败的第一次告警, 恢复时记一条
6. 重新 Apply 失败: 恢复记录的旧值, 下一轮重试
7. 无变化: 不 Apply

## Implementation

- `internal/dataplane/mihomo/egress_watch.go`
- `cmd/hx-pxyd/main.go` (`WithEgressSpec`, 后台任务 `egress_watch`)

## Decision

- `Manager` 记下启动时的出口取值 (`WithEgressSpec`), 后台任务 `RunEgressWatch` 每
  `EgressWatchInterval` (10 秒) 重新解析一次; 结果与当前绑定不同就改写编译器的 `interface-name` 并 `Apply`
- 解析规则仍由 `ResolveEgressInterface` 一处决定, 见
  `.agents/notes/implemented/bug-fix/2026-12-14-egress-binding-bypasses-host-tun.md`; 本条只决定何时重判
- 没有可跟随的取值时任务阻塞到退出, 因为主进程把后台任务提前返回当作停机请求
- 与 `RunDockerEntryWatch` 同形: 一个 ticker, 一个所有者 goroutine, 随主 ctx 退出

## Alternatives considered

- **什么都不做, 切换网络或 TUN 晚起时手动重启控制面。** 最强理由: 不加后台任务, 契约简单。
  否决: 开机顺序每次都可能触发, 故障表现是宿主机代理被打满而不是 hx-pxy 报错, 用户很难想到要重启它
- **把 `HX_PXY_MIHOMO_EGRESS_INTERFACE` 写死成 `wlo1`。** 最强理由: 一行配置, 立刻消除开机竞态。
  否决: 换有线时网卡名不对, 启动直接失败; 也解决不了 TUN 消失和默认路由切换
- **监听 netlink 路由与链路事件代替轮询。** 最强理由: 变化即刻生效, 没有 10 秒窗口。
  否决: 要引入 netlink 依赖或手写解析, 违背标准库优先; 10 秒窗口对这个问题足够
- **在每次 `Compile` 时解析。** 最强理由: 不需要新任务。
  否决: 只有别的变更触发 Apply 时才会重判, 宿主机变化本身不会触发任何 Apply

## Consequences

- 宿主机 TUN 晚于控制面启动, TUN 关闭, 或默认路由换网卡时, 10 秒内数据面自动改绑并重新 Apply
- 改绑会重新 Apply 一次数据面, 和其他配置变更一样走校验与回滚
- 显式网卡名在运行中被关闭时保持绑定并告警, 不回落到系统路由

## Testing

`internal/dataplane/mihomo/egress_watch_test.go`: `TestFollowEgressEnumeratedStates` 逐条覆盖上面的
状态 2 到 7, `TestEgressSpecFollowed` 覆盖状态 1 的取值, `TestRunEgressWatchBlocksUntilCancelWhenOff`
覆盖无可跟随时不提前返回。`go test -race ./internal/dataplane/mihomo/ ./cmd/...` 通过。

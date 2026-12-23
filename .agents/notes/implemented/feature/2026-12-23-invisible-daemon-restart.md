# Agent Note: hx-pxyd 重启近乎瞬时且用户无感

Status: implemented

Decision-ID: invisible-daemon-restart

## Code

- `internal/api/shutdown.go`
- `cmd/hx-pxyd/main.go`
- `internal/clientprofile/service_runtime.go`
- `client/qt/src/daemon/launch_plan.cpp`
- `internal/entry/service.go`

## Problem

#108 (#107 无损更新 2 的子项): 数据面早已比控制面活得久 (#61), 但重启 hx-pxyd 本身仍然生硬。

- `http.Server.Shutdown` 不取消请求的 context, 而 `/api/v1/events` 与 `/client/events` 只等 `request.Context()`。
  Qt 客户端始终开着一条流, 所以每次退出 `shutdownHTTP` 都等满 15 s, 之后才跑 `client.stop` 等 defer。实测 15.0 s。
- `clientProfile.stop` 每次正常退出都按恢复记录关掉系统代理, 新进程 `Startup` 再打开: 一次重启, 桌面代理闪断一次,
  而 Mihomo 根本没停, mixed 端口一直可用。
- 新进程 `net.Listen` 后要等全部初始化完成才 `Serve`, 期间的连接卡在 backlog 没有回应, 客户端 1.5 s 探测超时;
  `systemctl --user restart` 返回时 API 也还不可用。
- 统一入口: `Serve` 的 `group.Wait` 在 goroutine 里, main 不等; relay 不看 context, 只随空闲 10 分钟结束; 最后一次
  `Flush` 与 `database.Close` 赛跑, 进程退出时开着的 relay 未满一个记账块 (256 KiB) 的字节从未记入。

## Decision

- 停止信号: `api.Server` 持有一个只关闭一次的 shutdown context, `BeginShutdown` 关闭它, cmd/hx-pxyd 用
  `httpServer.RegisterOnShutdown(apiServer.BeginShutdown)` 注册。两条事件流的循环 select 它, 先发
  `event: restarting` (`{"reason":"shutdown"}`) 再返回; 其他长流 (overview, logs, terminal metrics, speedtest)
  经 `endsOnShutdown` 换成也会随关闭取消的 context, 远程透传的 SSE 在响应是事件流时挂上同一个取消。普通请求不受影响,
  照旧由 Shutdown 等它们正常结束。15 s 仍是上限, 不再是常态。实测从 15.0 s 降到约 1 ms 量级。
- 系统代理跟随 Mihomo 的去留: `clientprofile.WithStopOnExitMarker` 指向数据面的同一个停止标记, `Shutdown` 只在
  标记存在时 `Disable`。`client.stop` 的 defer 排在 `mihomoManager.Close` 之前执行, 所以读到标记时它还没被删。
  崩溃与 kill 的兜底 (`Startup`, `FollowDataPlane`) 不变。
- 启动期间先回答: `managementServer` 在 Listen 之后立即 Serve, handler 是一个 `atomic.Pointer`, 先指向最小 mux
  (`/health/live` 200, `/health/ready` 503 `starting`, 其他 503 `starting` 加 `Retry-After: 1`), 初始化完成后换成
  `apiServer.Handler()`。Serve goroutine 归 `managementServer`, 正常退出走 `shutdown`, 初始化失败的提前返回走 defer
  的 `close` (2 s 上限)。换完 handler 后若有 `NOTIFY_SOCKET` 就发 `READY=1` (`notify.go`, unixgram, 支持 `@` 抽象
  socket, 无新依赖); 变量在启动时取走, Mihomo, ssh, 终端不继承。Qt 写的客户端单元改为 `Type=notify`: 单元只运行同一
  AppImage 复制进来的 hx-pxyd (先复制, 复制失败不写单元), 它在 API 可用后总会通知, 初始化失败则退出。
- 入口退出有序: `Server.handle` 与 `relay` 用 `context.AfterFunc` 在 Start 的 context 结束时关闭客户端与上游, pump
  返回时记下最后一段; `Service.Start` 记下 Serve 何时返回, loop 退出时 `finish` 等它与出口探测 (共 5 s), 再 Flush
  (5 s); `Service.Wait(timeout)` 等这一切完成。main 在 `database.Close` 之后注册 `stop(); entryService.Wait(15s)` 的
  defer, LIFO 保证它先于关库。

## Alternatives considered

- **`http.Server.BaseContext` 返回一个关闭时取消的 context。** 最强理由: 一行覆盖全部请求, 包括以后新增的长流。
  否决: 它同时取消所有在途的普通请求 (Apply, 导入, 写库), Shutdown 本来要让它们正常结束; 只对长流取消才不丢写。
- **什么都不做, 把 15 s 改小。** 最强理由: 改一个常数。否决: 只是把等待换成截断, 在途写请求也会被截断, 客户端也
  分不清重启与断线。
- **系统代理在重启时也关, 只是更快地重新打开。** 最强理由: 退出总是还原, 状态最保守。否决: 仍然闪断, 而且关掉的
  那一刻 Mihomo 明明还在服务; 真正需要还原的场景 (托盘退出, 注销, 关机) 都会写停止标记。

- **入口退出时给 relay 一个排空宽限 (比如 30 s) 再关。** 最强理由: 短请求能自然结束。否决为这一步: 重启要的是
  快, 而宽限期内新进程拿不到入口端口; 真正不断连接的做法是 1.5 的监听交接加旧进程排空。
- **systemd socket activation (`.socket` 单元, `LISTEN_FDS`)。** 最强理由: 重启间隙连接在内核排队, 连拒绝都没有。
  否决为这一步: 多一个单元要写与升级, detached 模式与 run.sh 用不上; 最小 mux 已经让间隙只剩进程替换的毫秒级。

## Consequences

客户端看到 `restarting` 就能进入「重连中」(CLIENT_API §4), 不认识它的旧客户端照旧当作断线。新增长流要么走
`endsOnShutdown`, 要么自己 select `shuttingDown()`, 否则会重新拖住 Shutdown。WebSocket 被 hijack 后不计入 Shutdown,
由各自服务的关闭收尾。

没有停止标记的 `systemctl --user stop` 会把系统代理留给仍在运行的 Mihomo; 若之后 Mihomo 也没了, 下次启动的
`Startup` 或 `FollowDataPlane` 还原。

`Type=notify` 下 `systemctl --user restart` 要等初始化完成才返回, Qt 给它 30 s; 初始化 (启动 context 30 s) 很少接近,
超时时 Qt 报错但守护进程照常起来。启动期间 Qt 现有的探测在 19090 上会把 503 的 `system/info` 当作服务端形态,
与以前探测超时得到的决定相同 (退到 19390), 需要 Qt 把 `starting` 认作自己的守护进程。

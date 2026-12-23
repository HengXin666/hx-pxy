# Agent Note: hx-pxyd 重启近乎瞬时且用户无感

Status: implemented

Decision-ID: invisible-daemon-restart

## Code

- `internal/api/shutdown.go`
- `cmd/hx-pxyd/main.go`

## Problem

#108 (#107 无损更新 2 的子项): 数据面早已比控制面活得久 (#61), 但重启 hx-pxyd 本身仍然生硬。

- `http.Server.Shutdown` 不取消请求的 context, 而 `/api/v1/events` 与 `/client/events` 只等 `request.Context()`。
  Qt 客户端始终开着一条流, 所以每次退出 `shutdownHTTP` 都等满 15 s, 之后才跑 `client.stop` 等 defer。实测 15.0 s。

## Decision

- 停止信号: `api.Server` 持有一个只关闭一次的 shutdown context, `BeginShutdown` 关闭它, cmd/hx-pxyd 用
  `httpServer.RegisterOnShutdown(apiServer.BeginShutdown)` 注册。两条事件流的循环 select 它, 先发
  `event: restarting` (`{"reason":"shutdown"}`) 再返回; 其他长流 (overview, logs, terminal metrics, speedtest)
  经 `endsOnShutdown` 换成也会随关闭取消的 context, 远程透传的 SSE 在响应是事件流时挂上同一个取消。普通请求不受影响,
  照旧由 Shutdown 等它们正常结束。15 s 仍是上限, 不再是常态。实测从 15.0 s 降到约 1 ms 量级。

## Alternatives considered

- **`http.Server.BaseContext` 返回一个关闭时取消的 context。** 最强理由: 一行覆盖全部请求, 包括以后新增的长流。
  否决: 它同时取消所有在途的普通请求 (Apply, 导入, 写库), Shutdown 本来要让它们正常结束; 只对长流取消才不丢写。
- **什么都不做, 把 15 s 改小。** 最强理由: 改一个常数。否决: 只是把等待换成截断, 在途写请求也会被截断, 客户端也
  分不清重启与断线。

## Consequences

客户端看到 `restarting` 就能进入「重连中」(CLIENT_API §4), 不认识它的旧客户端照旧当作断线。新增长流要么走
`endsOnShutdown`, 要么自己 select `shuttingDown()`, 否则会重新拖住 Shutdown。WebSocket 被 hijack 后不计入 Shutdown,
由各自服务的关闭收尾。

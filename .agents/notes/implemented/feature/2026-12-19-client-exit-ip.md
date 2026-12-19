# Agent Note: 概览的出口 IP 由客户端经混合端口按需查询, 不轮询

Status: implemented

Decision-ID: client-exit-ip

## Code

- `client/qt/src/core/exit_ip.cpp`

## Problem

Clash Verge Rev 首页有 IP 信息卡 (默认遮挡 IP, 可刷新), 排错时用户靠它确认流量真的从选中的节点出去。hx-pxy 的守护进程
没有这项数据, 客户端也不直连 Mihomo。

## Implementation

- `client/qt/src/core/exit_ip.{h,cpp}` (`ExitIpProbe`)
- `client/qt/qml/OverviewExitIpCard.qml`
- `client/qt/mock/http.go` (`/mock/geoip`, 免令牌)

## Decision

- 客户端用自己的 `QNetworkAccessManager`, 以 HTTP 代理方式经混合端口 (`127.0.0.1:mixedPort`, 主机取守护进程地址的主机)
  GET `https://api.ip.sb/geoip`, 超时 8 s; ip.sb 与 ip-api.com 两种返回都认。这条流量走 Mihomo 的规则, 和浏览器看到的出口一致。
- 只在需要时查: 卡片第一次显示, 点刷新, 当前节点变化后 1.5 s (先让切换落定)。页面隐藏时节点变了只记「过期」, 下次显示再查。
- IP 默认打码 (`203.0.*.*`), 眼睛按钮显示完整值; 查询失败保留上一次的结果并在下方写原因。
- `HX_PXY_EXIT_IP_URL` 换掉服务并直连 (测试与 mock 截图用)。

## Alternatives considered

- **什么都不做, 排错时让用户自己开浏览器查 IP。** 最强理由: 不加代码, 也不多发请求.
  否决: 用户要在客户端里一眼确认流量从选中的节点出去, Verge 首页有这张卡, 迁过来缺它就是退步
- **让守护进程提供 `/exit-ip`。** 最强理由: Web 控制台也能用, 客户端不用管代理设置。
  否决: 要改 API 契约与服务端; 守护进程自己发起的请求不一定按用户的规则出站, 结果可能和浏览器不一致
- **像 CVR 那样每 300 s 自动刷新。** 最强理由: 不用手点就保持新鲜。
  否决: 空闲时不轮询是这次改版的性能约束; 出口只在换节点时变, 换节点已经触发查询

## Consequences

- 远程守护进程 (混合端口只在远端回环上) 时查询会失败并显示原因, 不影响其他卡片
- 依赖第三方查询服务; 换服务只改默认 URL, 解析已兼容两种返回

## Testing

`ctest -R exit_ip`: 本地 `QTcpServer` 充当混合端口, 断言收到绝对 URL 形式的代理请求; 两种返回的解析, HTTP 错误,
无法识别的返回, 超时, 新查询丢弃旧查询, 打码与国旗。

# Agent Note: 统一入口用用户名方言选出口, 槽位与节点分离

Status: implemented

Decision-ID: proxy-unified-entry

## Problem

接入方 (浏览器, 自动化脚本, 其他服务) 要用订阅节点, 订阅里的住宅节点, 真住宅平台和本机出口时,
每种出口一套 Listener 或渠道, N 个上游乘 M 个接入方; 钉节点的 Listener 在上游刷新删节点后失效。
这套能力最早在 HX-BCP 的 `packages/proxy` 副本里实现, 2026-12-19 并回 hx-pxy, hx-pxy 是唯一源码仓库,
HX-BCP 与 HX-Jungle 以 git 子模块引用。

## Code

- `internal/entry/server.go`
- `internal/slot/slot.go`
- `internal/dataplane/mihomo/compiler_entry_hub.go`
- `internal/residential/entry_gateways.go`
- `internal/api/entry.go`
- `internal/store/entry.go`
- `cmd/hx-pxyd/entry.go`

## Decision

1. 入口对外用同一种用户名方言 (`租户-pool-resi-cc-us-session-名-ttl-30`), 接入方只需会配代理用户名; N 个上游 x M 个接入方降为 N + 1。
2. 入口是控制面里的 HTTP/SOCKS5 前置, 不实现节点协议: Mihomo `IN-USER` 只认静态用户, 前置解析用户名选好节点后经环回 hub 拨入,
   hub 上每个节点和组一个内部用户, 节点协议仍全部由 Mihomo 处理。
3. 槽位与节点分离, 取代 `listener.node_id` 钉节点; rebind 优先同 server:port:协议的继任节点, 吸收上游改名与改参数。
4. 住宅平台用"网关 + 用户名模板", 过滤器 (`{ttl|min}` 等) 吸收各家拼法差异; 入口直接拨网关, session 由槽位绑定派生。
5. subresi 判定: 源声明为 residential 直接算, 否则经节点查 ip-api.com, 非 hosting 且非 proxy 算住宅; 判定 72 小时过期。
6. 租户密码用主密钥 AEAD 加密落库, 因为 Clash 订阅要写入密码; Clash 链接 token 由密码派生, 轮换即失效。
7. 默认池只有 sub, subresi; resi, direct, 代理组需显式授权; direct 只放行公网单播地址。
8. 入口默认关闭 (`HX_PXY_ENTRY_LISTEN` 为空), hub 默认 27890; hub 路由收进 `sub-rules`, 带 hub 的配置应用失败时去掉 hub 重试。
9. 明文 HTTP 代理一连接一请求; 住宅配额边传边计, 超额断开。

## Alternatives considered

- **什么都不做, 保留 Listener 与住宅渠道各管一种出口。** 最强理由: 无新代码, 已有接入方不动。
  否决: 每加一个接入方就要配一套端口和渠道, 上游刷新删节点后钉节点 Listener 失效。
- **入口留在 HX-BCP 的副本里, hx-pxy 不含。** 最强理由: HX-BCP 是主要使用者, 改动集中。
  否决: 两份源码各自演进, 出口修复要手工 subtree 拉取, 已经出现过只修了一边的情况。
- **把 session 编译成 Mihomo 静态用户。** 最强理由: 不需要前置。
  否决: session 名由客户端随意命名, 无法预先编译进数据面。

## Consequences

- 迁移 v43 新建两张表, 旧二进制会因 schema 更新拒绝启动, 回滚需先恢复升级前的数据库备份
- 现有 Listener, `/sub/`, `/ctl/`, 住宅渠道与预设不变

## Testing

`internal/entry/live_test.go` 起真 mihomo 验证入口经 hub 到节点打通; `server_test.go` 与 `catalog_test.go` 覆盖
SOCKS5 / HTTP CONNECT 入口, 粘性槽位, subresi 选路, 鉴权失败, 用量落库与 Clash 名字稳定。

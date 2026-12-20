# Agent Note: 客户端 profile 下载直连失败后经 hx-fastest 重试, 自动更新失败短退避

Status: implemented

Decision-ID: client-profile-fetch-fallback

## Code

- `internal/clientprofile/fetch_retry.go`
- `internal/subscription/fetcher_proxy.go`

## Problem

#51 R16. 客户端 profile 下载复用订阅加载器, 传输层 `Proxy: nil` 只走直连; 订阅域名被墙或开机时网络还没好,
下载就失败. 自动更新失败后要等 profile 的整个间隔 (常见一天) 才再试. Clash Verge 依次尝试直连, 经 Clash 代理,
经系统代理.

## Decision

- `Service.fetch` 直连失败 (且 ctx 未取消, 且有 active profile) 后经 `FetchProxy` 拿到 `hx-fastest` 抓取监听
  (`127.0.0.1:<Ports.Fetch>`, 首次会分配端口并 Apply, 与 `POST /fetch-proxy` 同一路径), 再用
  `ProxyFetcher.FetchVia` 下载一次. 两次都失败时 `lastError` 是 `fetch_failed: direct: <..>; via hx-fastest: <..>`,
  不含 URL. 经代理成功记一条 info 日志.
- 订阅加载器新增 `DefaultSourceLoader.LoadRemoteVia`: 与 `Load` 共用 `loadRemote` (体积上限, 超时, 重定向上限),
  代理只接受环回字面地址; DNS 在代理里做, 本机只拦字面私有地址与 `localhost`, 重定向同样检查.
  不往持久化的 `SourceConfig` 里加字段.
- `RunAutoUpdate` 的状态 (`autoUpdateState`) 由那一个 goroutine 独占: 连续失败第 1, 2, 3 次后分别 1, 5, 15 分钟再试
  (不超过 profile 间隔), 之后按间隔; 成功后计数清零回到间隔. 重试次数有界, 不会紧循环.

## Alternatives considered

- **什么都不做.** 最强理由: 手动刷新随时可用, 自动更新慢一点只是数据旧一点. 否决: 首次导入与开机首次更新恰恰
  在网络最不稳的时候, 直连被墙的订阅永远下不下来, 用户只能自己再开一个代理.
- **复用现有: 给加载器的 transport 加 `http.ProxyFromEnvironment`.** 最强理由: 一行. 否决: 环境变量在客户端形态下
  往往就是 hx-pxy 自己写的系统代理, 走规则而不是最快节点, 而且会改变服务器形态的订阅抓取行为.
- **再加一个经系统代理的第三次尝试.** 最强理由: 与 Verge 完全一致. 否决: 客户端形态的系统代理就是本数据面的 mixed 端口,
  与 hx-fastest 同一个数据面, 多一次只多一个超时.
- **失败后一直按 15 分钟重试.** 最强理由: 恢复更快. 否决: 订阅源长期失效时变成无界的周期性请求; 三次之后回到用户设的间隔.

## Consequences

- 直连不可达而数据面有可用节点时, profile 仍能更新; 没有 active profile (首次导入) 时只有直连.
- 第一次经代理重试会顺带开启抓取监听 (`Ports.Fetch`), 与 `POST /fetch-proxy` 相同.
- 自动更新失败后最迟 1 分钟内重试一次, 但每次尝试最多两次网络请求 (直连 30 秒超时 + 代理 30 秒超时).

## Testing

`internal/clientprofile/fetch_retry_test.go`: 直连失败经代理成功后 profile 内容更新, 代理地址是抓取监听;
两次都失败保留旧内容并写 `lastError`; 假时钟下失败按 1, 5, 15 分钟, 之后按间隔, 成功后回到间隔.
`internal/subscription/fetcher_proxy_test.go`: 经环回代理下载本地解析不了的域名; 字面私有地址, `localhost`,
非环回代理都被拒绝.

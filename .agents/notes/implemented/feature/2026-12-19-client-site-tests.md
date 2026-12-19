# Agent Note: Qt 客户端的「测试」页由客户端自己经本机代理端口发请求, 不走 hx-pxyd

Status: implemented

Decision-ID: client-site-tests

## Code

- `client/qt/src/core/site_probe.cpp`

## Problem

用户反馈: 客户端没有网站连通性测试, 也没有产品图标 (Clash Verge Rev 首页有「网站测试」卡, Mihomo Party 有测试页:
一排品牌图标磁贴, 点一下测可达与延迟)。要回答的问题是「我现在经代理能不能打开 Google / ChatGPT / Netflix…, 多快」,
答案必须与浏览器走代理时一致。

## Implementation

- `client/qt/src/core/site_items.h`, `client/qt/src/core/site_items.cpp` (测试项, 默认 16 项, JSON 存取)
- `client/qt/src/core/site_probe.h`, `client/qt/src/core/site_probe.cpp` (`SiteProbe`: 一次 HEAD, 405/501 退回 GET Range, 计到响应头)
- `client/qt/src/core/site_test.h`, `client/qt/src/core/site_test.cpp` (`SiteTester`: 列表模型, 并发上限 6, 超时, 取消, 增删改排序)
- `client/qt/src/core/app_settings.cpp` (`tests/items`, `tests/timeoutMs`)
- `client/qt/src/main.cpp` (构造, 代理端口取自 `/status` 的 mixed > http > socks, 上下文属性 `siteTester`)
- `client/qt/qml/TestsPage.qml`, `client/qt/qml/SiteTile.qml`, `client/qt/qml/SiteDialog.qml`
- `client/qt/tests/test_site_test.cpp`

## Decision

- 请求由客户端进程直接发出, 经 `127.0.0.1:<mixed-port>` (HTTP 代理, HTTPS 用 CONNECT); 「直连」开关改用 `NoProxy`
  做对照 (从不继承环境变量 `http_proxy`)。这走的是数据面的普通入站, 与浏览器同一路径; 不碰 Mihomo External Controller,
  也不新增 hx-pxyd 接口。
- 计时 = 发起到收到响应头 (含 DNS, 经代理的握手, TLS)。任何 HTTP 状态都算可达 (403/404 也说明路通了), 不跟随重定向。
  每次测试用独立的 `QNetworkAccessManager`, 避免第二次测到复用的热连接而显得偏快。
- 失败分类成稳定的原因码 (refused / dns / tls / proxy / closed / network / noproxy, 以及 timeout), QML 只认原因码。
- 只在用户点击时运行; 同时在途 ≤ 6 (`kDefaultConcurrency`), 单项超时默认 5 s (1–30 s, 持久化); 取消保留上一次结果。
- 测试项存在客户端设置 (`~/.config/HX/hx-pxy-client.conf` 的 `tests/items`), 与默认列表相同时不写 (默认列表随版本更新)。
  结果不持久化。

## Alternatives considered

- **什么都不做 / 复用现有: 用代理组的 URL 测试 (`POST /proxies/{name}/delay`) 测这些网址。** 最强理由: 已有接口, 无新代码路径。
  否决: 那测的是「某个节点到某网址」, 不经规则; 用户要的是「按当前规则与选择, 这个网站通不通」, 只有真的走入站才对。
- **在 hx-pxyd 加 `/sitetest` 接口。** 最强理由: Web 也能用, 结果可缓存。否决: 守护进程不在用户的网络命名空间/环境里也可能
  (系统服务), 结果会与桌面浏览器不一致; 且需要新契约。Web 需要时再做。
- **用 SOCKS5 端口。** 最强理由: 不依赖 HTTP 代理语义。否决: mixed 端口两者都支持, HTTP 代理时 Qt 对明文 URL 发绝对 URI,
  便于单测用一个本地 QTcpServer 扮演代理; 没有 mixed/http 端口时才退到 SOCKS5。

## Consequences

- 明文 http 测试项经代理失败时, Mihomo 可能回 502 而不是断开, 会被算作「可达 · HTTP 502」; 默认项全是 https, 不受影响。
- 每次「全部测试」打开 16 条新连接 (6 路并发), 都经用户的当前节点。

## Testing

`client/qt/tests/test_site_test.cpp`: 本地 QTcpServer 扮演服务器与 HTTP 代理 —— 可达 (204), 拒绝 → refused, 不回应 → timeout,
HEAD 405 → GET 206, 经代理收到绝对 URI, 无代理端口 → noproxy, 并发上限 3 时最多 3 个在途, 取消清空队列并保留旧结果,
增删改排序与超时的持久化和恢复默认。截图: `--screenshot-pages tests` (mock 无外网, 用 `SiteTester::seedDemo` 填结果)。

## Related

- [Qt 桌面客户端](2026-12-19-qt-desktop-client.md)
- [客户端的真延迟, 优选, 网速测试走一个隐藏的测试入口](2026-12-19-client-tests-and-rule-groups.md) — 节点级测试, 与本页的「按规则」测试互补

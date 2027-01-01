# Agent Note: Google AI 分流

Status: implemented

Decision-ID: google-ai-route

## Code

- `internal/dataplane/mihomo/compiler_client_google_ai.go`
- `internal/clientprofile/google_ai.go`
- `internal/api/client_google_ai.go`

## Problem

Issue #235。机主本机 Antigravity 报 `not eligible for Gemini Code Assist ... not currently available in your location`;
`language_server.log` 里 `daily-cloudcode-pa.googleapis.com` 回 `PERMISSION_DENIED ... Detected location: CN`。
连接表显示 Code Assist 的连接经 TUN 命中订阅的 `DOMAIN-KEYWORD,google,良心云`, 走用户手选的新加坡机场出口
(`66.90.98.35` / `2001:49f0:d0db:29::3`, FDCservers): Cloudflare 看是 SG, Google Code Assist 看是 CN。
同订阅 AWS 日本段的出口 Gemini 看到 `JPN`。订阅按关键字把所有 Google 流量交给一个通用组, hx-pxy 没有办法让 Google AI
单独走 Google 认可地区的出口; 验货也只看 Gemini 网页有没有明说拒绝, 香港出口 (Gemini 看到 `HKG`, 不支持) 被记成可用

## Decision

- 验货 (`internal/ipaudit/ai.go`): Gemini 网页报出的地区在不支持名单里 (CHN, HKG, MAC, PRK, IRN, CUB, SYR, RUS, BLR) 时
  `gemini` 判 no; 可用且地区已知受支持时多打标签 `gemini-region`
- 新自动分类组 `Gemini 可用` (`ClassGemini`, 见 ip-auto-class): 等级 A..C 且有 `gemini-region`; 旧摘要没有这个标签,
  重验之前不进组, 宁可少不可错
- 编译 (`compiler_client_google_ai.go`, 紧跟 PCDN): `Document.RouteGoogleAI` 为真且文档里 `Gemini 可用` 组有非 REJECT 成员时,
  加 inline classical 规则集 `hx-google-ai` (名单 `google-ai.list`: Code Assist, Gemini API 与网页, AI Studio, Vertex, NotebookLM,
  Antigravity; 另加 Google 登录 `accounts.google.com` 与 `oauth2.googleapis.com`, 让 Antigravity 登录, 刷新令牌与 Code Assist
  从同一地区出去, #237), 再加隐藏 url-test 组 `hx-google-ai` (成员同分类组; 内联成员原样, provider 成员沿用分类组的 filter;
  `generate_204` 健康检查, 300 s, lazy), 把 `RULE-SET,hx-google-ai,hx-google-ai` 插在开头的 client 规则之后、订阅规则之前。
  分类组为空或只有 REJECT 时什么都不加, 由订阅规则照旧决定, 不会把 Google AI 送进 REJECT。订阅里有同名组或规则集 `name_conflict`
- 设置 `Settings.RouteGoogleAI` 默认 true (旧文档按 `DefaultSettings` 解码即 true); `SetRouteGoogleAI` 经 `updateSettings`
  存并立即应用; `PUT /api/v1/client/google-ai-route`, `/status.routeGoogleAI`

## Alternatives considered

- 什么都不做, 让用户在全局 merge 里手写 Google AI 组和规则: 最强理由是零代码, 机主这次就是这样止血的 (日本高速 01/02/03/05)。
  否决: 节点名一改组就空, mihomo 把空组当 COMPATIBLE 直连; 每个国内用户都会撞上, 还得自己分辨哪个出口 Google 认
- 复用现有的 `AI 可用` 分类组: 最强理由是已经存在。否决: 它要求 Claude, OpenAI, Gemini 同时可用, 机主 7000 个节点里只有 1 个;
  而且它信旧的 Gemini 判定, 会收进香港
- 只改验货, 不加内置规则, 让用户自己把规则指向 `Gemini 可用`: 否决, 订阅的 `DOMAIN-KEYWORD,google` 排在用户规则之前也排在增强层
  append 之后, 普通用户不知道要 prepend; 内置规则一步到位, 可关
- 把全部 Google 流量都改走这个组: 否决, 证据只指向 Code Assist / Gemini 这一类按地区拒绝的服务, 搜索, YouTube 照旧听订阅

## Consequences

- 名单随发版更新; Google 换了 AI 服务的域名要改 `google-ai.list`
- 两个登录域名不只服务 Google AI: 浏览器里的 Google 账号登录也走 `Gemini 可用` 的出口 (机主 2027-01-01 要求, #237); 搜索, YouTube 不受影响
- 升级后 `Gemini 可用` 在下一遍验货 (默认 24 h 内, 手动验货立即) 才有成员, 之前行为同旧版
- 机主全局 merge 里手加的 `# ===== hx-google-ai` 一段 (#235 线上止血) 装上本版本且 `Gemini 可用` 有成员后删除
- Qt 设置页还没有开关, 只能经 API 关 (后续)

# Agent Note: 出口 IP 质量经节点探测, 免密钥来源可插拔, 按出口 IP 缓存

Status: implemented

Decision-ID: ip-quality

## Code

- `internal/ipquality/prober.go`

## Problem

主人有几千个节点, 要一眼看出哪些是住宅, 哪些是机房, 风险高不高, Claude / OpenAI / Gemini 能不能用, 并按这些事实建组 (如 AI 纯净组)。
入口的出口探测 (`internal/entry/probe.go`) 只问 ip-api 一家, 只有国家, ASN 和 hosting / mobile 两个标志, 没有风险分, 没有 IPv6, 没有解锁检查。

## Implementation

- `internal/ipquality/report.go` 数据形状 (Report, Facts, Type, Unlock, Tag)
- `internal/ipquality/providers.go` Provider 接口与 ipapi.is, ip-api, ipinfo, Cloudflare trace
- `internal/ipquality/unlock.go` Claude, OpenAI, Gemini 与可选的 YouTube, Netflix 检查
- `internal/ipquality/classify.go` 合并, 定类型, 风险分, 打标签
- `internal/ipquality/cache.go` 按出口 IP 的 TTL 缓存与按来源的限速
- `docs/IP_QUALITY.md`

## Decision

- 所有请求都经调用方给的 Fetcher 走被测节点, 包里不拨号, 不知道 Mihomo; 入口集线器和客户端探测入口各自做 Fetcher
- 先用 Cloudflare trace 拿出口 IP, 命中缓存 (默认 24 h, 4096 个出口) 就只花这一个请求; 共用出口的节点不重复查
- 来源按优先级合并: 身份字段取第一个非空, 标志取或, 风险取最大; 只有会分类的来源 (ipapi.is, ip-api) 回答过才定类型, 否则类型和风险都是未知, 不默认住宅
- 风险分 0..100: ipapi.is 的 abuser 等级词映射成分数, 再按 Tor 95, abuser 85, VPN 60, proxy 55, 机房 30, hosting 25 抬底
- 来源之间按各自间隔限速, 429 后该来源休息 10 分钟, 休息期间直接跳过不等待
- 标签是稳定 id (residential, datacenter, high-risk, clean, ai-ok ...), 界面名 (住宅, 机房, 高风险, 纯净, AI可用) 在 Labels; ai-ok 要求三家 AI 都是 yes
- 媒体检查 (YouTube, Netflix) 默认不跑, Options.Media 打开

## Alternatives considered

- **什么都不做, 继续用入口的 ip-api 探测。** 最强理由: 已经在跑, 能分住宅池。否决: 没有风险和解锁, 主人要的 AI 可用和高风险标签做不出来
- **复用入口探测, 在 probeExits 里加字段。** 最强理由: 改动最少。否决: 探测逻辑和入口的 SOCKS 拨号绑在一起, 客户端那边用不上; 拆成按 Fetcher 的包两边都能用
- **用付费 API (IPQS, Scamalytics)。** 最强理由: 风险分更准。否决: 要密钥, 主人没有; Provider 接口留着, 以后有密钥可以加一个来源
- **每个节点每次都查全部来源。** 最强理由: 最新。否决: 几千个节点很多共用出口, 免费额度会被打爆, 结果也不会变

## Consequences

- 免费来源的判断会错 (住宅代理常被标成 ISP 或不标), 报告保留每个来源的原始标志和错误, 界面能解释
- 解锁检查依赖网页特征 (claude.ai 的跳转, OpenAI iOS 主机的 403, Gemini 的拒绝文案), 网站改版会变成 unknown 而不是误报 yes

## Testing

`go test ./internal/ipquality`: testdata 里四个出口的录制或手写回答 (aws 为真实录制, 地址改写为文档网段), 无真实网络

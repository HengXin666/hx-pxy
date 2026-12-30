# Agent Note: 出口 IP 验货单, 类型与质量分开裁决, 每条发现带出处与时间, 经节点探测

Status: implemented

Decision-ID: ip-quality

## Code

- `internal/ipaudit/audit.go`
- `internal/clientprofile/ip_audit.go`
- `internal/store/client_ip_audit.go`
- `internal/api/client_ip_audit.go`
- `client/qt/src/core/ip_audit.cpp`

## Problem

主人有几千个节点, 要一眼看出每个出口是什么类型 (机房, 伪家宽, 住宅, 移动), 质量怎样, Claude / OpenAI / Gemini 能不能用, 并按这些事实建组 (如 AI 纯净组)。
#166 的 `internal/ipquality` 只有三个免密钥来源, 把类型和风险揉成一个分 (机房直接抬风险), 结论没有出处, 主人说不能当准。主人认可的参考 (linux.do 3416360 + IP-Checkup AUDIT.md, 3226794 三步法, 3125972 egress-observatory, xykt/IPQuality 来源表) 一致要求: 类型和质量是两码事, 干净机房可以高分, 伪家宽不因伪扣分, 用烂的真住宅照样低分, 查不到就写未知, 每条结论能顺着出处复查。

## Implementation

- `internal/ipaudit/report.go` 数据形状: Finding (维度, 来源, 查了什么, 值, 好坏, 扣分, 复查地址, 时间), TypeVerdict, QualityVerdict, Report
- `internal/ipaudit/source_type.go` 类型来源: ipinfo, IP2Location.io, ipapi.is, ip-api, IPPure, RDAP
- `internal/ipaudit/source_rep.go` 信誉与 ASN 来源: proxycheck, Layer3, GreyNoise, Shodan InternetDB, AbuseIPDB, Scamalytics, Cloudflare Radar
- `internal/ipaudit/dnsbl.go` DoH 查 Spamhaus, SpamCop, DroneBL
- `internal/ipaudit/live.go` 游客实测: Google, Reddit, Instagram, Threads
- `internal/ipaudit/ai.go` Claude, OpenAI, Gemini 的网页与 API 端点
- `internal/ipaudit/stream.go` Netflix 授权片, YouTube Premium
- `internal/ipaudit/verdict.go`, `tags.go` 两个裁决与标签
- `internal/clientprofile/ip_audit.go`, `ip_audit_keys.go` 批量, 落库, 密钥
- `internal/store/client_ip_audit.go`, 迁移 47 `client_ip_audits`
- `internal/api/client_ip_audit.go` `/api/v1/client/ip-audit...`
- `client/qt/src/core/ip_audit.cpp`, `client/qt/qml/IpAuditDialog.qml` 验货单面板
- `docs/IP_QUALITY.md`, `docs/CLIENT_API.md` §3.10

## Decision

- 所有请求经调用方给的 Fetcher 走被测节点; 客户端用隐藏测试入口 hx-probe, 选中节点后发请求, 从不用守护进程自己的 IP
- 报告是一串 Finding; 裁决只读 Finding, 理由用下标指回 Finding, 所以每条理由都能落到来源, 地址和时间
- 类型: ASN 级分类与 IP 级分类分开投票; 接入 ASN + IP 级托管 = 伪家宽; 托管 ASN = 机房; 两级都是接入 = 住宅 (把握最多中, 公开来源证明不了网线到哪); 只有一级或互相矛盾 = 未知; RDAP 登记国家与定位国家比出 原生 / 广播, 没登记国家就未知
- 质量: 只看信誉 (reputation) 和游客实测 (live); 类型和 ASN 画像不加不减分; 每条坏发现按表扣分, 起点 100; 一条都没读到就是 未知; A 需要至少两类独立信誉家族 (黑名单, 举报, 威胁观测, 代理情报) 干净且两项实测通过, 否则封顶 B; 商业模型分 (IPPure fraudScore, ipapi.is abuser_score, proxycheck 风险分 66 以下) 只记录不计分; 同段统计只作背景
- AI 可用单独一栏, 按服务的地区政策判断, 不影响质量等级; ai-clean = 三家都可用且等级 A 或 B
- 来源失败, 限流, 缺密钥都进 skipped, 不当干净也不扣分; Spamhaus 拒绝公共解析器 (127.255.255.x) 记为未知
- 每源限速, 429 后休息 10 分钟; 免密钥来源按 来源 + 出口 限速 (额度按调用方 IP 计, 出口之间不互等), 用了机主密钥的来源按密钥共用; 按出口 IP 缓存 24 h, 共用出口的节点只花一个 trace 请求
- 密钥可选, 用 AEAD 封存在 system_metadata, API 只回答哪些已设; 密钥只进请求头或请求地址, Finding 的地址是给人复查的公开页面
- 一次只跑一批; 节点级并发 1 (只有一个 hx-probe 选择组), 节点内来源并发 4
- 只读公开 API 与游客页面; 条款不许抓网页的 (Scamalytics, AbuseIPDB) 只走官方 API 且要主人自己的密钥; IP-Checkup (提示词) 与 xykt/IPQuality (AGPL) 只借思路, 不拷代码

## Alternatives considered

- **什么都不做, 继续用 #166 的 ipquality。** 最强理由: 已经合入, 有测试。否决: 类型与风险混在一起, 机房被当成高风险, 伪家宽无从识别, 结论无出处, 主人明确说不权威
- **在 ipquality 上加来源。** 最强理由: 改动小。否决: 它的数据形状是合并后的布尔标志, 加来源只会把更多标志或在一起, 出处和两个裁决都表达不了; 没有调用方, 换掉没有迁移成本
- **照搬检测站的综合分或取平均。** 最强理由: 实现简单。否决: 各站口径不同, 平均会把代理标记和行为记录混成一个数, 正是参考帖反对的做法
- **用浏览器跑游客实测 (headless Chromium)。** 最强理由: 能看到 JS 渲染后的页面。否决: 太重, 主人禁止在他屏幕上出窗口; 跳转, 状态码和固定文案已能区分放行与拦截, Google 的 JS 外壳页也算未弹验证
- **为每个节点建一条测试入口做真并发。** 最强理由: 批量更快。否决: 要改数据面编译器; 先串行, 留作后续

## Consequences

- 免费来源会错 (住宅代理常被标为 ISP), 报告保留每个来源的原话, 面板可逐条复查
- 网页特征 (Google sorry 页, Reddit 封锁文案, Instagram 登录跳转, AI 地区页) 改版后会变成 skipped 而不是误报
- 一个节点约 30 个请求, 串行批量 500 个节点要数小时; 缓存让共用出口的节点几乎免费

## Testing

`go test ./internal/ipaudit`: aws-oregon 为容器自身出口的真实录制 (地址改写为文档网段), 其余场景 (干净机房 = 干净伪家宽 = A, 用烂的住宅 = F, 什么都查不到 = 未知, 广播, AI 地区封锁, 密钥不进报告) 手写; `go test ./internal/clientprofile -run IPAudit` 经假测试入口按节点出口批量; Qt `test_ip_audit` 解析与标签

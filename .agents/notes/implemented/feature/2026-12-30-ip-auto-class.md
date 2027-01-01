# Agent Note: 自动 IP 质量分类: 按出口去重的后台验货, 五个分类组, 标签变了才重建

Status: implemented

Decision-ID: ip-auto-class

## Code

- `internal/ipaudit/classes.go`
- `internal/clientprofile/ip_audit_auto.go`
- `internal/store/client_ip_audit.go`
- `internal/dataplane/mihomo/compiler_client_audit.go`
- `internal/api/client_ip_audit.go`
- `scripts/ipaudit-e2e/main.go`

## Problem

#180 的验货单只能手动跑, 一批最多 500 个节点, 节点轮流用唯一的 hx-probe; 机主有约 7000 个节点, 要按组手点十几批, 真网络下要几个小时, 验货时测延迟还会 probe_busy。新节点不会被验, 报告过期没人重验, 标签只能经 API 读, 规则没法指向 "AI 可用" 这样的组。机主原话: 「自动对ip质量分类」(#169 方向 5, #191)

## Implementation

- `internal/ipaudit/audit.go` 拆成 Trace (一个请求拿出口 IP) 与 AuditExit (对已知出口做全套验货); `stream.go` 加 Netflix 非自制剧与 YouTube Premium 两个来源; `classes.go` 五个分类与 Classify
- `internal/clientprofile/ip_audit_slots.go` IPAuditSlots 个验货入口: 每个一个隐藏 select 组 hx-audit-N 加一个 loopback listener, 端口存 Settings.Ports.Audit; `internal/dataplane/mihomo/compiler_client_audit.go` 把它们编进文档
- `internal/clientprofile/ip_audit_pass.go` 一遍: 每个到期节点 trace 一次, 按出口去重; 新出口先验, 再是节点换到的出口, 再是过期出口; 出口在周期内有报告的节点只花 trace; 摘要变了才写库, 批量写
- `internal/clientprofile/ip_audit_auto.go` 守护进程自己的循环: 连上满 2 分钟后第一遍, 每遍开始前要 2 分钟内没有测速/手动验货, 之后每 10 分钟看一次到期节点; 用户测延迟/网速期间及之后 15 s, 或手动验货时暂停; 设置可关, 周期 1..168 h
- `internal/clientprofile/ip_audit_classes.go` 分类组: 住宅干净, 机房干净, AI 可用, Gemini 可用 (#235: 要 `gemini-region` 标签, 即 Gemini 报出的地区受支持; 内置 Google AI 分流跟着它, 见 google-ai-route), 流媒体可用, 已污染; 成员按分数排序; 成员签名变了才 apply; 空组只放 REJECT
- `internal/store/client_ip_audit.go` 迁移 48 `client_ip_exits`: 完整报告按出口存一份, 节点行只留摘要, 读报告时按出口回填
- `internal/api/client_ip_audit.go` `GET/PUT /ip-audit/auto`, `POST /ip-audit/auto/run`, `GET /ip-audit/classes`, `GET /ip-audit?class=`
- `scripts/ipaudit-e2e` 假出口 + 假互联网, 用真 mihomo 跑 7000 节点

## Decision

- 去重键是出口 IP, 只能经节点 trace 才知道, 所以每个节点每个周期至少 1 个请求; 全套验货 (约 30 个请求) 每个出口每个周期一次
- 验货入口与 hx-probe 分开, 自动验货从不占测速入口; 并发上限是入口数 IPAuditSlots = 4, 每个入口一次一个节点
- 用户测速时暂停而不是并行, 免得验货流量拉高延迟读数
- trace 全局每分钟最多 120 次 (500 ms 间隔, 升级后 7000 节点的第一遍约一小时铺开), 每个来源仍按 #180 的间隔与 429 休息
- 新节点 (这个进程里没 trace 过) 最先 trace; 节点的 trace 时间只在内存, 重启后全部重新 trace 一次, 出口报告从库里命中
- 分类组加在所有增强层之后, 名字与配置里已有的组或节点重名时让给配置; 有任何摘要后五个组都在, 关掉自动验货也不删, 免得指向它们的规则让配置校验失败; 空组放 REJECT 而不是 DIRECT, 不会把本该走 AI 节点的流量直连漏出去
- provider 里的成员用 include-all-providers 加锚定 filter 匹配, 内联节点直接列名

## Alternatives considered

- **什么都不做, 继续手动整组验货。** 最强理由: #180 刚合入, 已能按组跑。否决: 7000 节点要十几批手点, 新节点和过期报告没人管, 也没有组可用, 正是机主要的自动化
- **把手动批量的 500 上限放开, 由前端定时调。** 最强理由: 改动最小。否决: 仍串行占用 hx-probe 挡住测速, 前端不开就不跑, 不按出口去重仍然每个节点一份报告
- **每个节点一个入口真并发。** 最强理由: 最快。否决: 7000 个 listener 与组, 编译和内存都不可接受; 有界的 4 个入口已让 trace 成为瓶颈之外的部分
- **按节点名或服务器地址猜出口去重, 不 trace。** 最强理由: 零请求。否决: 中转, 负载均衡, 多入口同出口都会猜错, 只有经节点看到的出口才算数
- **分类组用 url-test 自动选最快。** 最强理由: 用户不用选。否决: 每组都会定时测全部成员, 后台流量随节点数增长; select 按分数排好, 默认就是最好的那个

## Consequences

- 第一遍 7000 节点的成本是 7000 个 trace 加每个独立出口一次验货; 之后每个周期同样 7000 个 trace, 验货只在出口变了或报告过期时发生
- 节点死掉只记 traceFailed, 不改它已有的摘要; 存活由测速负责
- 分类组成员变化会触发一次 apply (整份配置); 一遍里最多每 5 分钟一次, 结束时再一次
- 重启后第一次编译就从库里带上分类组, 规则里引用它们不会让启动失败

## Testing

`go test ./internal/ipaudit` (流媒体, Trace/AuditExit 缓存, Classify), `go test ./internal/clientprofile -run 'AutoPass|AutoAudit|ClassGroups|IPAutoAudit'` (去重, 第二遍全命中, 队列优先级, 测速暂停, 分类组编译与只在变化时重建), `go test ./internal/store -run IPExit`, `go test ./internal/dataplane/mihomo -run AuditSlots` (mihomo -t 校验), `go test ./internal/api -run IPAuto`; 7000 节点实测见 PR

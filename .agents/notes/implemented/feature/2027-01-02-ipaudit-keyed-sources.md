# Agent Note: IP 验货加 IPQS 与 ipdata (机主密钥, 每日封顶)

Status: implemented

Decision-ID: ipaudit-keyed-sources

## Code

- `internal/ipaudit/source_keyed.go` (IPQS, ipdata)
- `internal/ipaudit/cache.go` (`Limiter.Spend`, `Limiter.RestDay`, `ErrQuotaExhausted`)
- `internal/ipaudit/audit.go` (来源顺序, 每日上限, 额度用尽休息到 UTC 0 点)
- `internal/ipaudit/source.go` (`Keys.IPQualityScore`, `Keys.IPData`, `Source.DailyCap`)
- `internal/ipaudit/source_keyed_test.go`, `internal/ipaudit/testdata/keyed/`

## Problem

Issue #253 w4。机主要更多公认的 IP 纯净度来源。AbuseIPDB, IP2Location.io, Scamalytics, proxycheck 已在; 缺 IPQualityScore (欺诈分, 代理 / VPN / Tor, 住宅 / 移动, 近期滥用) 和 ipdata.co (threat 标记, asn.type)。两家都要密钥, 免费档额度小。

## Decision

- 两个来源都要机主密钥, 走已有的 `PUT /ip-audit/keys` (加密存库); 没设密钥 `ErrNoKey` -> `no_key`, 不产生发现, 所以不设时等级与纯净档不变 (测试 `TestKeyedSourcesOffLeaveReportUnchanged`)。
- 经节点自己的出口请求 (同其他来源的 `env.Fetch`), 10 s 请求 / 25 s 来源超时沿用。
- IPQS 密钥放 `IPQS-KEY` 头 (文档支持), 不进 URL; ipdata 只认 `api-key` 查询参数, fetcher 已把 URL 从传输错误里去掉, 发现的 URL 都是公开页。
- 每日上限 `Source.DailyCap`: 只在用了机主密钥时按 来源 + UTC 日 计数 (IPQS 30, 免费每月 1000; ipdata 1400, 免费每天 1500)。到上限, 或服务方回额度用尽 (IPQS 200 + `insufficient credits`, ipdata 403 `quota`) -> `rate_limited` 并休息到下一个 UTC 0 点; 普通 429 仍休息 10 分钟。
- 扣分 (见 `docs/IP_QUALITY.md`): 代理 / VPN / Tor 走 `flagPrivacy` (10 / 10 / 40) 与其他来源一致; IPQS 欺诈分 >= 90 / 85 / 75 扣 25 / 15 / 10 (IPQS 自己的 75 可疑, 85 高风险, 90 极可能欺诈三档), 滥用另记 reports 家族 20 / 10; ipdata 已知攻击 30 (threat), 只有已知滥用 15 (reports)。比 Scamalytics 轻, 因为 IPQS 的滥用单独扣。
- 类型投票: IPQS `connection_type` 作 IP 级, ipdata `asn.type` 作 ASN 级, `is_datacenter` 为真时再投 IP 级托管。

## Alternatives considered

- 什么都不做 / 复用现有方案: 已有的 AbuseIPDB, IP2Location.io, Scamalytics, proxycheck 覆盖举报, 代理与欺诈分, 但没有 IPQS 的近期滥用与 connection_type, 也没有 ipdata 的攻击 / 滥用汇总; 机主点名要更多公认来源, 否决。
- IPQS 密钥放 URL 路径 (文档首选写法): 否决, 路径里的密钥会进任何打印 URL 的地方; 头更稳。
- 全局每月计数持久化: 否决, 每日上限在内存里, 出口 24 h 缓存已经把调用压到每个出口每天一次; 进程重启最坏多用一天的量。

## Consequences

- 有密钥时多两个独立家族的好结果, 干净出口更容易满足 A 的两类来源要求。
- 守护进程重启会清零当天计数; 免费档超出时服务方会拒, 我们按额度用尽处理。

# 出口 IP 验货单

`internal/ipaudit` 给一个节点的出口写验货单; 决策见 `.agents/notes/implemented/feature/2026-12-29-ip-quality.md`。思路来自 linux.do 3416360 (IP-Checkup AUDIT.md), 3226794 (三步法), 3125972 (egress-observatory) 与 xykt/IPQuality 的来源表, 没有拷贝它们的代码。

## 三条原则

1. **类型和质量是两个裁决。** 类型说它是什么网络, 质量说它被怎样对待; 类型一分不加不减: 干净机房可以 A, 伪家宽不因伪扣分, 被用烂的真住宅照样 F
2. **未知就是未知。** 来源失败, 限流, 缺密钥都记进 `skipped`, 不算干净也不扣分; 没读到任何信誉或实测就不评级
3. **每条结论有出处。** 报告是一串 Finding, 每条带来源, 查了什么, 读到的值, 复查地址 (公开页面, 不含密钥) 和时间; 裁决理由用下标指回 Finding

## 报告

| 字段 | 含义 |
| --- | --- |
| `ip`, `otherExits` | trace 看到的出口; 别的来源看到了不同地址时列出 (出口不固定) |
| `asn`, `org`, `country` | 归属; 国家取各来源定位的多数 |
| `type.type` | `datacenter` 机房, `pseudo-residential` 伪家宽, `residential` 住宅, `mobile` 移动, `unknown` |
| `type.origin` | `native` 原生, `broadcast` 广播, `unknown`; RDAP 登记国家 vs 定位国家 |
| `type.confidence` | `high`, `medium`, `low`; 住宅最多 `medium` |
| `quality.grade`, `quality.score` | `A`..`F` 或 `unknown`; 0..100, 未知为 -1 |
| `ai` | `claude`, `openai`, `gemini`: `access` yes / no / unknown, `region` |
| `streaming` | `netflix`, `youtube`: 同 `ai` 的形状 |
| `findings[]` | `axis` (type, asn, reputation, live, ai, stream), `source`, `check`, `value`, `signal` (good, bad, info), `kind`, `penalty`, `note`, `url`, `at` |
| `skipped[]` | `source`, `reason` (no_key, rate_limited, failed), `detail` |
| `tags` | 见下表 |

## 类型怎么判

| ASN 级 | IP 级 | 结论 |
| --- | --- | --- |
| 托管多于接入 | 任意 | 机房 |
| 接入 (ISP, 住宅, 移动, 商业, 教育) | 有托管 | 伪家宽 (运营商广播, 机房部署) |
| 接入 | 接入, 无托管 | 住宅 |
| 任意 | 移动, 无托管 | 移动 |
| 没有 | 多数托管 / 多数接入 | 机房 / 住宅 (把握低) |
| 只有 ASN 级, 或互相矛盾 | | 未知 |

## 质量怎么判

起点 100, 每条坏发现扣分; 只有 `reputation` 和 `live` 两个维度计分。A >= 90, B >= 80, C >= 70, D >= 55, 其余 F。A 需要至少两类独立信誉家族 (blocklist, reports, threat, proxy-intel) 干净且至少两项实测通过, 并且没有坏发现, 否则封顶 89。

| 发现 | 扣分 |
| --- | --- |
| Google 搜索弹验证 (sorry 页, 429, unusual traffic) | 25 |
| Reddit 游客被拦或强制登录 | 15 |
| Instagram 公开主页强制登录 | 10 |
| Threads 公开主页强制登录 | 5 |
| Tor 出口标记 | 40 |
| VPN / 代理标记 (ipinfo privacy, ip-api, IP2Location, ipapi.is, Layer3, IPQS, ipdata) | 10 |
| proxycheck 认定代理, 或风险 >= 67 | 15 |
| ipapi.is abuser | 25 |
| AbuseIPDB 置信度 >= 50 / >= 10 | 30 / 10 |
| Scamalytics very high / high / medium | 35 / 25 / 10 |
| IPQS 欺诈分 >= 90 / >= 85 / >= 75 | 25 / 15 / 10 |
| IPQS 频繁滥用或高危攻击 / 近期滥用 | 20 / 10 |
| ipdata 已知攻击来源 / 已知滥用来源 (取重的一条) | 30 / 15 |
| GreyNoise 恶意 / 扫描噪声 | 30 / 10 |
| Spamhaus (非 PBL) / SpamCop / DroneBL 列入 | 20 / 15 / 20 |

只记录不计分: IPPure fraudScore, ipapi.is abuser_score, proxycheck 风险分与设备估计, Layer3 同 /24 住宅代理出口数, Shodan 开放端口, Spamhaus PBL, Cloudflare Radar 人类流量占比与用户估计, IPQS 机器人流量, ipdata 汇总的黑名单名单与信任分。

IPQS 与 ipdata 只在机主设了密钥时跑; 没设时记 `no_key`, 不产生任何发现, 等级与纯净档和没有它们时完全一样。它们的好结果也算独立信誉家族 (IPQS: threat + reports, ipdata: threat), 所以有密钥时 A 更容易凑齐两类干净来源, 坏结果照上表扣分。

## 来源

所有请求都经被测节点; 免费额度按调用方 IP 计, 也就是节点出口。

| 来源 | 维度 | 地址 | 密钥 |
| --- | --- | --- | --- |
| Cloudflare trace | 出口 IP, 缓存键 | `https://1.1.1.1/cdn-cgi/trace` | 无 |
| ipinfo | 定位, ASN; 有令牌时 privacy, anycast, AS type | `https://ipinfo.io/json` | 可选 `ipinfo` |
| IP2Location.io | 定位, is_proxy; 有密钥时 usage_type, as_usage_type | `https://api.ip2location.io/` | 可选 `ip2location` |
| ipapi.is | ASN / IP 级类型, 代理标记, abuser | `https://api.ipapi.is/` | 无 |
| ip-api | hosting, mobile, proxy | `http://ip-api.com/json/` | 无 |
| IPPure | isResidential, isBroadcast, fraudScore | `https://my.ippure.com/v1/info` | 无 |
| RDAP | 登记网段与国家 | `https://rdap.org/ip/{ip}` (只跟随到五大注册机构) | 无 |
| proxycheck.io | 代理, 类型, 风险, 设备 | `https://proxycheck.io/v2/{ip}` | 可选 `proxycheck` |
| Layer3 Intel | 类型, 标记, /24 代理出口 | `https://api.layer3intel.com/open/{ip}` | 无 |
| GreyNoise community | 扫描观测 | `https://api.greynoise.io/v3/community/{ip}` | 无 |
| Shodan InternetDB | 开放端口 | `https://internetdb.shodan.io/{ip}` | 无 |
| DNSBL | Spamhaus ZEN, SpamCop, DroneBL | `https://cloudflare-dns.com/dns-query` | 无 |
| AbuseIPDB | 90 天举报 | `https://api.abuseipdb.com/api/v2/check` | 需要 `abuseipdb` |
| Scamalytics | 欺诈分 | `https://api11.scamalytics.com/v3/{user}/` | 需要 `scamalyticsUser` + `scamalytics` |
| IPQualityScore | 欺诈分, 代理 / VPN / Tor, connection_type (住宅, 移动, 企业, 教育, 机房), 近期滥用 | `https://www.ipqualityscore.com/api/json/ip?ip={ip}&strictness=1` (密钥走 `IPQS-KEY` 头) | 需要 `ipqualityscore`; 每天最多 30 次 (免费档每月 1000 次) |
| ipdata | threat (Tor, VPN, 代理, 机房, 已知攻击 / 滥用, 黑名单), asn.type | `https://api.ipdata.co/{ip}?fields=ip,country_code,asn,threat` | 需要 `ipdata`; 每天最多 1400 次 (免费档每天 1500 次, UTC 0 点重置) |
| Cloudflare Radar | ASN 人类流量占比, 用户估计 | `https://api.cloudflare.com/client/v4/radar/...` | 需要 `cloudflare` (Radar 读令牌) |
| Google, Reddit, Instagram, Threads | 游客实测 | 搜索页, `/r/popular/`, `instagram.com/instagram/`, `threads.com/@instagram` | 无 |
| Claude, OpenAI, Gemini | AI 可用 | 网页与 API 端点 (`api.anthropic.com`, `api.openai.com`, `generativelanguage.googleapis.com`), cdn-cgi/trace 看地区 | 无 |
| Netflix, YouTube | 流媒体 | 授权片 `netflix.com/title/81280792` (200 或跳到本地区页 = 可看, 404 = 只有自制剧), `youtube.com/premium` 的不可用文案 | 无 |

AbuseIPDB 与 Scamalytics 的条款不许抓网页, 只走官方 API; 没有密钥时它们记为 `no_key`。Spamhaus 拒绝公共解析器, 经 DoH 常得到 127.255.255.x, 记为未知。

## 标签

| id | 界面 | 条件 |
| --- | --- | --- |
| datacenter, pseudo-residential, residential, mobile | 机房, 伪家宽, 住宅, 移动 | 类型 |
| native, broadcast | 原生, 广播 | 登记国家 vs 定位 |
| grade-a .. grade-f | A .. F | 质量等级; 未知不打 |
| claude, openai, gemini | 服务名 | 该服务可用 |
| ai-clean | AI纯净 | 三家 AI 都可用且等级 A 或 B |
| netflix, youtube-premium | Netflix, YouTube Premium | 该流媒体可用 |

## 成本与节奏

一个节点约 30 个请求, 来源并发 4, 每个请求 10 s 超时, 每个来源 25 s; 出口 24 h 内命中缓存只花 1 个 trace 请求。手动一次只跑一批, 节点轮流用 hx-probe (节点级并发 1)。每源按间隔限速: 免密钥来源的额度按调用方 IP 计, 所以按 来源 + 出口 分开限速, 出口之间不互等; 用了机主密钥的来源按密钥共用一个间隔; 429 后该来源 (在那个出口上) 休息 10 分钟。带每日上限的密钥来源 (IPQS, ipdata) 按 UTC 日计数, 到上限或服务方回额度用尽 (IPQS `insufficient credits`, ipdata 403 `quota`) 就跳过并休息到下一个 UTC 0 点, 记 `rate_limited`。

## 客户端

API 见 `docs/CLIENT_API.md` §3.12。Qt 代理页: 节点菜单「IP 验货单」看一个节点并可重新验货, 分组菜单「整组 IP 验货」跑整组。设置页「IP 质量」开关自动验货, 选重验周期, 看进度和每个分类组的节点数。

## 自动验货

守护进程自己跑, 默认开, 周期 24 h (设置里 6 / 12 / 24 / 48 h, API 1..168 h)。

1. 对升级用户温和: 守护进程连上满 2 分钟后才跑第一遍, 每一遍都要等 2 分钟内没有测延迟/网速和手动验货才开始; 之后每 10 分钟看一次到期节点: 这个进程里没 trace 过的 (新节点) 最先, 再是上次 trace 早于周期的
2. 每个节点经 4 个隐藏验货入口之一 (`hx-audit-1..4`: 隐藏 select 组 + 环回 listener, 与 hx-probe 分开) 请求一次 trace 拿出口 IP; trace 全部入口合计每分钟最多 120 次 (间隔 500 ms; 7000 节点的第一遍约一小时铺开), 5 s 超时
3. 按出口 IP 去重。出口在周期内有报告 (内存缓存, 否则库里的出口报告): 节点只记摘要, 算 `cacheHits`; 否则排队全套验货, 新出口 (从没验过) 先, 再是节点换到的出口, 再是报告过期的出口; 同一出口的其他节点算 `shared`
4. 完整报告按出口存一份 (`client_ip_exits`), 节点行只留摘要; 摘要没变不写库
5. 用户测延迟 (单个, 整组, 批量), 真延迟, 网速时以及结束后 15 s 暂停; 手动验货在跑时也暂停
6. 节点连不上只记 `traceFailed`, 不动它已有的摘要

### 分类组

| id | 组名 | 条件 |
| --- | --- | --- |
| residential-clean | 住宅干净 | 住宅或移动, 等级 A/B |
| datacenter-clean | 机房干净 | 机房或伪家宽, 等级 A/B |
| ai | AI 可用 | Claude, OpenAI, Gemini 都可用, 等级 A..C |
| gemini | Gemini 可用 | Gemini 可用且它报出的地区受支持 (标签 `gemini-region`; 不含中国大陆, 香港, 澳门等), 等级 A..C; 内置 Google AI 分流跟着它 (#235) |
| streaming | 流媒体可用 | Netflix 非自制剧可看, 等级 A..C |
| polluted | 已污染 | 等级 D/F |

- select 组, 成员按分数从高到低, 默认选中的就是最好的; 加在所有增强层之后, 规则 (含增强层) 可以写 `DOMAIN-SUFFIX,anthropic.com,AI 可用`
- 有任何摘要后六个组都在, 空组只放 REJECT (指向它的流量被拒, 不会直连漏出去); 关掉自动验货也不删, 免得引用它们的规则让配置校验失败
- 配置里已有同名的组或节点时让给配置; provider 里的成员用 `include-all-providers` + 锚定 `filter` 匹配
- 成员签名变了才重新应用配置: 一遍跑得久时最多每 5 分钟一次, 一遍结束再一次; 重启后第一次编译就从库里带上

## 纯净档

给看板筛选用的一档, 由已有的等级, 类型和原生/广播推出 (`ipaudit.BandOf`), 不另算分, 也不改分类组:

| band | 名称 | 条件 |
| --- | --- | --- |
| native-residential | 原生住宅 | 住宅或移动, 原生, 等级 A/B |
| clean | 干净 | 其余等级 A/B (机房, 伪家宽, 广播或原生未定的住宅) |
| fair | 一般 | 等级 C |
| polluted | 已污染 | 等级 D/F |
| unknown | 未知 | 没有评级; 不算干净 |

摘要行存定位国家 (`country`, 各源定位多数) 与 `origin`, 看板的 `exitCountry` 筛选用它而不是节点名 (`docs/CLIENT_API.md` §3.13)。

## 测试

`internal/ipaudit/testdata/aws-oregon` 是 2026-12-29 从构建容器自己的出口录下的回答 (地址改写为 198.51.100.0/24); 其余场景写在测试里。CI 不联网。

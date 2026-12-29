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
| `findings[]` | `axis` (type, asn, reputation, live, ai), `source`, `check`, `value`, `signal` (good, bad, info), `kind`, `penalty`, `note`, `url`, `at` |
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
| VPN / 代理标记 (ipinfo privacy, ip-api, IP2Location, ipapi.is, Layer3) | 10 |
| proxycheck 认定代理, 或风险 >= 67 | 15 |
| ipapi.is abuser | 25 |
| AbuseIPDB 置信度 >= 50 / >= 10 | 30 / 10 |
| Scamalytics very high / high / medium | 35 / 25 / 10 |
| GreyNoise 恶意 / 扫描噪声 | 30 / 10 |
| Spamhaus (非 PBL) / SpamCop / DroneBL 列入 | 20 / 15 / 20 |

只记录不计分: IPPure fraudScore, ipapi.is abuser_score, proxycheck 风险分与设备估计, Layer3 同 /24 住宅代理出口数, Shodan 开放端口, Spamhaus PBL, Cloudflare Radar 人类流量占比与用户估计。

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
| Cloudflare Radar | ASN 人类流量占比, 用户估计 | `https://api.cloudflare.com/client/v4/radar/...` | 需要 `cloudflare` (Radar 读令牌) |
| Google, Reddit, Instagram, Threads | 游客实测 | 搜索页, `/r/popular/`, `instagram.com/instagram/`, `threads.com/@instagram` | 无 |
| Claude, OpenAI, Gemini | AI 可用 | 网页与 API 端点 (`api.anthropic.com`, `api.openai.com`, `generativelanguage.googleapis.com`), cdn-cgi/trace 看地区 | 无 |

AbuseIPDB 与 Scamalytics 的条款不许抓网页, 只走官方 API; 没有密钥时它们记为 `no_key`。Spamhaus 拒绝公共解析器, 经 DoH 常得到 127.255.255.x, 记为未知。

## 标签

| id | 界面 | 条件 |
| --- | --- | --- |
| datacenter, pseudo-residential, residential, mobile | 机房, 伪家宽, 住宅, 移动 | 类型 |
| native, broadcast | 原生, 广播 | 登记国家 vs 定位 |
| grade-a .. grade-f | A .. F | 质量等级; 未知不打 |
| claude, openai, gemini | 服务名 | 该服务可用 |
| ai-clean | AI纯净 | 三家 AI 都可用且等级 A 或 B |

## 成本与节奏

一个节点约 30 个请求, 来源并发 4, 每个请求 10 s 超时, 每个来源 25 s; 出口 24 h 内命中缓存只花 1 个 trace 请求。客户端一次只跑一批, 节点轮流用 hx-probe (节点级并发 1)。每源按间隔限速, 429 后该来源休息 10 分钟。

## 客户端

API 见 `docs/CLIENT_API.md` §3.12。Qt 代理页: 节点菜单「IP 验货单」看一个节点并可重新验货, 分组菜单「整组 IP 验货」跑整组。按标签自动建组还没做, 先用 `GET /ip-audit?tag=ai-clean` 拿节点列表。

## 测试

`internal/ipaudit/testdata/aws-oregon` 是 2026-12-29 从构建容器自己的出口录下的回答 (地址改写为 198.51.100.0/24); 其余场景写在测试里。CI 不联网。

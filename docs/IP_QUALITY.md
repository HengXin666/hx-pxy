# 出口 IP 质量

`internal/ipquality` 给一个节点的出口打分和打标签; 决策见 `.agents/notes/implemented/feature/2026-12-29-ip-quality.md`

## 报告

| 字段 | 含义 |
| --- | --- |
| `ip`, `ipv6`, `hasIpv6` | 出口地址; IPv6 由 `https://[2606:4700:4700::1111]/cdn-cgi/trace` 判定 |
| `asn`, `org`, `country`, `city` | 归属与位置 |
| `type` | `residential`, `isp`, `mobile`, `hosting`, `datacenter`, 空为未知 |
| `risk` | 0 (干净) 到 100 (滥用), -1 未知 |
| `proxy`, `vpn`, `tor`, `abuser` | 来源给的原始标志 |
| `unlock` | `claude`, `openai`, `gemini` (总是查), `youtube`, `netflix` (可选); 每项 `status` 为 yes, no, partial, unknown, 可带 `region` |
| `tags` | 见下表, 排序稳定 |
| `sources`, `errors` | 回答了的来源; 每个失败来源的原因 |

## 标签

| id | 界面 | 条件 |
| --- | --- | --- |
| residential | 住宅 | type residential |
| isp | ISP | type isp (商业线路, 或住宅段被标为代理) |
| mobile | 移动 | type mobile |
| datacenter | 机房 | type datacenter 或 hosting |
| high-risk | 高风险 | risk >= 60 |
| clean | 纯净 | 0 <= risk < 20 |
| ipv6 | IPv6 | 有 IPv6 出口 |
| ai-ok | AI可用 | Claude, OpenAI, Gemini 都是 yes |
| claude, openai, gemini, youtube, netflix | 服务名 | 该项 yes |

## 来源 (免密钥)

| 来源 | 地址 | 间隔 | 给什么 |
| --- | --- | --- | --- |
| Cloudflare trace | `https://1.1.1.1/cdn-cgi/trace` | 每次 | 出口 IP, 国家; 缓存键 |
| ipapi.is | `https://api.ipapi.is/` | 2 s | 机房, VPN, Tor, abuser, 网络类型, abuser 等级 |
| ip-api | `http://ip-api.com/json/` | 1.5 s | hosting, proxy, mobile, ASN |
| ipinfo | `https://ipinfo.io/json` | 1 s | ASN 与位置 |

免费额度按调用方 IP 计, 而请求从各节点出口发出, 所以额度按出口分摊; 限速只为礼貌。429 让该来源休息 10 分钟。加来源实现 `Provider` 并放进 `Prober.Providers`; 需要密钥的来源从构造参数拿密钥, 不写进代码

## 成本

一次完整探测约 10 个请求 (trace 2, 来源 3, AI 检查 5), 每个请求 10 s 超时; 出口 24 h 内命中缓存只花 1 个 trace 请求

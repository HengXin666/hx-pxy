# Agent Note: 一键体检: 常见故障一句话定位, 一个按钮修复

Status: implemented

Decision-ID: quick-triage

## Code

- `internal/checkup/verdict_triage.go`
- `internal/envrepair/git_proxy.go`
- `cmd/hx-pxyd/checkup_triage.go`

## Problem

Issue #190 (#169 方向 3 和 6)。#173 体检和 #172/#177/#185 修复环境已在, 但在容器里真跑 hx-pxyd + Mihomo 逐个注入机主机器上出现过的故障时:
`~/.gitconfig` 的 github 代理指向死端口, 误切全局模式, 订阅流量用完或过期, 系统时间偏差, hxoad 设了自启却没在跑, 这几类体检一行都不提;
所有节点都超时时说「换一个节点」; Clash Verge, 不属于 hx-pxy 的 GSettings 死端口, resolv.conf 假 DNS 有原因没有按钮。
入口只在概览的「诊断」, 修复环境另开一个对话框。

## Implementation

- 新事实 (`internal/checkup/facts.go`, 取法 `triage_sources.go`): `InfoNodes` (各组成员里带套餐信息的名字), `Nameservers`
  (/etc/resolv.conf), `ClockSkew` (直连 HTTP HEAD 两个网站取 `Date`, 不走代理), `RemoteUnits` (`default.target.wants` 里的 hxoad /
  cloudflared), `SourceFact.Usage` (profile 的 subscription-userinfo), `ExitFact` 的同组抽测 (`Group` `Sampled` `Alive` `Best`)
- 新判定 (`verdict_triage.go`): `mode` 与 `clock` 两层进 `chain`; `planCheck` 进订阅层; `evalLeftoverDNS` 在 DNS 层最先;
  出口不通时 `deadExit` 区分「全组不通」和「换一个就好」; 远程隧道层看单元而不只看进程
- 一个按钮: `Check.Manual` 是给人复制的命令, 用于 hx-pxy 不替人改的东西; 前端 `repairable` 时「修复」, 否则「复制命令」
- 新修复 (`cmd/hx-pxyd/checkup_triage.go`): `rule_mode` (`SetMode(rule)`), `best_node` (解释探测地址的路由, 对选出口的组 `BestOfGroup`)
- git 代理 (`internal/envrepair/git_proxy.go`): `Facts.GitConfigs` 由 `ProxyFacts` 读; 死端口只报告 (`git_proxy`, 带 unset 命令),
  `ProxyStates` 把它列给体检的系统代理层 (`Reader: git`, 不参与「没指向 hx-pxy 当前端口」的判断)
- 不属于 hx-pxy 的 KDE / GSettings 死端口仍只报告 (#185 的归属规则不变), 但带上关掉它的命令 (`backendManual`)
- 出口测速改为 3.5 s, 抽测 8 个成员每个 2.5 s, 仍在出口层 7 s 的时限内
- Qt: `Checkup` 解析 `manual`, 导出报告带「命令:」; `requestOpen` / `openRequested` 给托盘「一键体检」; `CheckupDialog` 每条红线一个按钮,
  `open_envfix` 在这条红线下就地展开 `CheckupEnvFixInline.qml` (修复所选后自动再体检, 备份与撤销仍进完整对话框); 概览按钮改名「一键体检」
- 文档: `docs/CLIENT_API.md` §3.10

## Decision

- 订阅流量用完 / 过期是 `fail`: 那时节点确实都不通, 而它在链上排在代理出口前, 第一条红线就是根因, 不是「换节点」
- 信息节点按名字认 (剩余流量, 到期, 过期, 套餐, expire, remaining): 多数机场只这样写套餐, 没有 userinfo 头; 认错的代价是一条琥珀或红线, 不改任何东西
- 时间偏差用网站的 `Date` 头, 只走直连明文 HTTP: 时间偏了 TLS 会先坏, 读不到就跳过, 不添噪音
- 只抽测出口所在组的 8 个成员, 且只在出口不通时测: 一次体检不对几千节点发请求
- 用户自己的文件 (git 配置), 要 root 的 (resolv.conf, 对时), Clash Verge 和归属不明的桌面代理一律给命令, 不替人改, 与 #163 / #185 一致

## Alternatives considered

- **什么都不做, 让人看「代理出口不通」自己去翻订阅和日志。** 最强理由: 不加代码。否决: #190 的实测里九类故障五类没有任何一行提到, 两类说错了原因
- **复用修复环境的检测器给体检, 不加新事实。** 最强理由: 一处检测。否决: 修复环境只管本机残留, 模式, 订阅额度, 时间, 节点存活不是残留; git 代理两边都用, 所以放在 envrepair 由体检读
- **归属不明的死端口直接改为不用代理。** 最强理由: 用户马上能上网。否决: #185 刚定归属只看端口, 不明的只报告; 这里只补命令
- **订阅额度只看 userinfo 头。** 最强理由: 结构化, 不会误认。否决: 本地导入的 profile 没有头, 很多机场只发信息节点

## Consequences

- `checkup.Client` 多了 `Groups` 与 `ProxyDelays`, `checkup.Host` 多了 `Nameservers` `RemoteUnits` `ClockSkew`; 新实现要一并提供
- 时间层要外网的明文 HTTP; 完全断网时它跳过
- Qt 体检框不再用 `envFixRequested` 打开修复环境 (信号保留给别的调用方)

## Testing

`go test ./internal/checkup` (`TestTriageScenarios` 是 #190 的故障表: 每类故障的第一条红线, 一句原因, 一个按钮; 抽测与信息节点解析),
`go test ./internal/envrepair` (git 代理, 不明死端口带命令), `go test ./cmd/hx-pxyd -run 'Checkup|Triage'`; Qt `ctest -R checkup`;
容器实测见 #190 评论

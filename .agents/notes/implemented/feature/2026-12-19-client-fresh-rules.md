# Agent Note: 国内与私有地址直连规则每天自动更新, 下载走订阅里最快的节点

Status: implemented

Decision-ID: client-fresh-rules

## Code

- `internal/api/client_probe_routes.go`
- `internal/clientprofile/fetch_proxy.go`
- `internal/dataplane/mihomo/compiler_client_fresh.go`

## Problem

用户原话: 「本地国内分流和直连的规则应该可以实时更新」, 以及自更新「让他自己去选择当前的那个。只要是在当前订阅里面的任意一个节点, 就可以用它最快地去下载」。
订阅自带的直连规则是机场写死的列表, 订阅不刷新就不变; GEOSITE / GEOIP 读的 geosite.dat / geoip.dat 是导入时拷进来的, 之后从不更新。
自更新经混合端口走用户手选的节点, 选的是美国节点时从 GitHub 下载很慢。

## Implementation

- `internal/dataplane/mihomo/compiler_client_fresh.go` (`addFreshRules`, `freshRulesAt`)
- `internal/clientprofile/fetch_proxy.go` (`FetchGroup`, `Service.FetchProxy`)
- `internal/api/client_probe_routes.go` (`POST /fetch-proxy`)
- `client/qt/src/main.cpp` (HxUpdater 的 proxy)
- `docs/CLIENT_API.md` §3.6

## Decision

- 规则源用 MetaCubeX/meta-rules-dat 的 mrs 规则集 (上游每天构建, cn 源为 blackmatrix7 ChinaMax, Mihomo 原生二进制格式, 体积小): `geosite/private`, `geosite/cn` 走 DIRECT, `geoip/cn` 带 `no-resolve` 走 DIRECT。rule-provider `interval: 86400`, Mihomo 自己定时刷新
- 插入位置: 最后的 MATCH 之前。订阅与增强里的每条规则 (把 example.com, 10.x 送进办公虚拟机的规则, 去广告) 都优先, 新规则只接住没人匹配的流量
- 同时打开 `geo-auto-update` (24 小时) 并给出同一仓库的 `geox-url`, 订阅自己的 GEOSITE / GEOIP 规则也随之更新; 订阅写了这几个键时不覆盖
- 下载出口: 隐藏的 url-test 组 `hx-fastest` (`include-all`, 排除 Direct / Reject, 10 分钟测一次), 规则集经它下载; 订阅没有节点时走 DIRECT.
  include-all 只看订阅自己的节点与 provider, 不看服务端节点 (`.agents/notes/implemented/bug-fix/2026-12-20-client-include-all-sees-profile-only.md`)
- 自更新: `POST /fetch-proxy` 按需分配环回端口 `ports.fetch`, 编译出同名 mixed 监听器直接指向 `hx-fastest`, 不过规则; 客户端连上守护进程后取地址设给 HxUpdater.proxy

## Alternatives considered

- **什么都不做 / 复用现有: 依赖订阅自带规则, 用户手动刷新订阅。** 最强理由: 零改动, 机场规则本来就按自己的节点调过。否决: 刷新订阅不等于刷新直连列表, geo 数据库更是从不更新, 用户明确要自动更新
- **Loyalsoldier/clash-rules 的 txt 规则集。** 最强理由: 名气最大, 有白名单 / 黑名单两套现成规则。否决: 文本格式解析慢且体积大, 只对应 Clash Premium; meta-rules-dat 是 Mihomo 官方组织维护, 同时出 mrs 与 geo 数据库, 一个来源管两件事
- **把直连规则放到订阅规则最前面, 或订阅开头的 REJECT 之后。** 最强理由: 国内站一定直连。否决: geosite:cn 含 example.com, tencent.com, 会抢走用户送进办公虚拟机的规则; 放最前还会让去广告 REJECT 失效
- **自更新复用 hx-probe。** 最强理由: 已有隐藏组与监听器。否决: hx-probe 是 select 组, 测试时被改成某个节点, 与下载同时使用会互相干扰

## Consequences

- 每天从 GitHub 拉 3 个 mrs 和 4 个 geo 文件, 经最快节点
- 只影响订阅与增强都没匹配到的流量; 订阅末尾的 GEOIP,CN 之类规则仍先于它们, 但读的 geo 数据库现在每天更新
- 规则页多出三条来源为 client 的 RULE-SET, 规则集页能看到它们的更新时间并手动刷新
- 客户端 0.3.3 起自更新经 `hx-fastest`; 守护进程不支持 `/fetch-proxy` 时沿用应用代理

## Testing

- `go test ./internal/dataplane/mihomo -run Fresh` (位于 MATCH 之前, 来源, 监听器, 不覆盖订阅的 geo 设置, 无节点时 DIRECT, 重名冲突)
- HX-UI-Qt `tst_updater` 的 `proxyCarriesTheCheck`

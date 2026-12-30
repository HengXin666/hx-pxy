# Agent Note: 屏蔽 PCDN

Status: implemented

Decision-ID: client-block-pcdn

## Code

- `internal/dataplane/mihomo/compiler_client_pcdn.go`
- `internal/clientprofile/pcdn.go`
- `internal/api/client_pcdn.go`

## Problem

Issue #201。Firefox 上看 B 站常卡约 5 秒: TUN 在本机先完成 TCP 握手, 再 DIRECT 拨号到已经失效的 PCDN 边缘
(机主机器 2026-12-30: `ali-edge-v2.solseed.cn:8444` i/o timeout, 实测 5.06 s 才失败; `*.mountaintoys.cn` 的奇怪端口)。
播放器以为连上了一直等, 不回退正常 CDN。机主的全局 merge 把整个 B 站 (含 `bilivideo`) 写成 DIRECT, PCDN 也跟着直连。

## Decision

- 名单 `internal/dataplane/mihomo/pcdn.list` (go:embed, 随客户端发布, 不联网更新): 每行一条 classical 规则, 只收确定只用于
  PCDN / P2P / STUN 的域名, 取自 Sukka reject-no-drop, uselibrary/PCDN, answerzx/bilibili-pcdn-rules, elianokk pcdn 的交集并人工核对;
  拿不准或会误伤主站的 (`p2p*.qq.com` 通配, `ppio` / `m-p2p` 关键字, `kodo.bilivideo.com`, `p.scdn.co`) 不收
- 编译 (`compiler_client_pcdn.go`, `mergeClientDocument` 合并规则之后): `Document.BlockPCDN` 为真时加 inline classical 规则集
  `hx-pcdn`, 并把 `RULE-SET,hx-pcdn,REJECT` 插在开头一串 `source: client` 规则 (进程, TUN 绕过, 自有入站) 之后、订阅与增强层规则之前,
  所以订阅里的 B 站 DIRECT 挡不住它。服务与桌面代理两种角色走同一条合并路径, 都生效。订阅里有同名规则集 `name_conflict`
- 设置 `Settings.BlockPCDN` 默认 true (旧设置文档按 `DefaultSettings` 解码, 缺字段即 true, 不需要迁移); `SetBlockPCDN` 经
  `updateSettings` 存并立即应用; `PUT /api/v1/client/block-pcdn`, `/status.blockPCDN`; Qt 设置页「网络」里「屏蔽 PCDN」开关

## Alternatives considered

- 什么都不做, 让用户自己在 merge 里加 REJECT: 最强理由是零代码, 机主当晚就是这么止血的。否决: 每个用户都会碰到, 名单要自己找,
  还得知道要排在自己的 DIRECT 之前; 默认开的内置开关一步到位
- 复用现有的 fresh rules (meta-rules-dat 远程 mrs 规则集) 再加一个远程 PCDN 规则集: 最强理由是名单每天更新。否决: 远程名单
  (elianokk 等) 包含误伤主站的关键字与通配, 无法逐条把关; 下载失败时规则集为空; fresh rules 排在最后, 挡不住订阅的 DIRECT
- 逐条内联到规则表: 最强理由是 `/rules` 里每条都看得到。否决: 规则表多 51 行且混在订阅规则之间, 一条 RULE-SET 更好认, 关时整段消失
- REJECT-DROP: 否决, 丢包会让播放器再等一次超时, 要的是立刻失败

## Consequences

- 名单只能随发版更新; 新出现的 PCDN 域名要改 `pcdn.list` 发版
- 机主在全局 merge 里手加的 `# ===== hx-pcdn` 一段 (#201 止血) 装上内置版本后删除, 发版说明写明
- 只按域名与端口匹配: TUN 下要靠 fake-ip 或 sniffer 拿到域名, 纯 IP 直连的 PCDN 不在范围内

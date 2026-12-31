# Agent Note: 钉住的节点被订阅下线后, 体检说实话并给一键改钉

Status: implemented

Decision-ID: retired-pins-repin

## Code

- `internal/listener/repin.go`
- `internal/checkup/verdict_layers.go`
- `cmd/hx-pxyd/checkup_pins.go`

## Problem

主人机器 (client-v0.3.19, 2026-12-30) 体检报「订阅 故障 — 41 个监听器被扣下 (pinned_node_unavailable)」, 修法让去「订阅」换 403 的链接。只读排查:

- 13 个订阅当时全部 `consecutive_failures=0`, 早先那次 403 已恢复, 跟这 41 行无关。
- 41 行全钉在 `lifecycle_state=retired`, `sources=[]` 的节点上: 免费池, shadowmere, node-maint 来源 10 月到 12 月陆续换掉节点。按名字找替身只有 4 个疑似, 且出口国家不同, 改名容错救不回来。
- 41 = 37 个启用 + 4 个早已停用的 `probe-resi-01..04`: 编译器摘除死钉时不看 `enabled`。
- 体检把 `pinned_node_unavailable` 一律记在订阅头上, 给的唯一动作是 `refresh_sources`; 订阅没坏时它什么也修不了, 这些行永远被扣下。

## Decision

1. 停用的监听器带死钉照样摘除, 但不上报, 不进「被扣下」的计数 (`withholdPinnedListeners` 返回 dropped 集合给 client route 过滤用)。
2. 体检: 有订阅在失败时保持 `fail` + `refresh_sources` (刷新可能把节点带回来); 订阅都正常时为 `warn`, 写「N 个监听器钉住的节点已下线 (例: 监听器 → 旧节点)」, 同地区有能用节点时给 `repin_listeners`。主人自己的上网不受影响, 所以不再是红灯。
3. `listener.Service.Repin`: 只动启用且钉在 retired / disabled / 已删除节点上的行; 替身从 `ListGroupNodeCandidates` 里挑同地区 (`board.RegionOf` 读名字) 的 healthy, 再 degraded, 按延迟; 已被别的启用监听器钉住的节点排后; 同一旧节点的行跟同一个替身, 不同旧节点尽量拿不同替身 (钉不同节点通常是要不同出口)。写完只 Apply 一次, 失败把每行的 `node_id` 写回原值。
4. 编译期仍然不回落 (`listener-pins-a-node` §三 不变): 改钉是主人按「修复」后写回库里的持久改动, 监听器列表和体检都看得见新节点。

## Alternatives considered

- 什么都不做, 让体检继续报订阅故障: 最强理由是零代码, 节点也许会回来。否决: 41 行的节点已 retired 且无来源, 刷新订阅修不了, 这些行永远被扣下。
- 编译期自动回落到同组 / 同地区节点并提示: 违背 §三, 调用方拿到 200 和一个能用但不是它钉的出口; 提示没人看时就是静默换出口。
- 按显示名做改名容错: 实测 37 行只有 4 个同名候选, 且同名不同国家 (`Farah_VPN [US]` vs `[BG]`), 会错钉。
- 单独的 REST 端点 `POST /listeners/repin`: 当时体检的修复按钮已是一键入口。#215 加了预览与勾选 (`Repin(ctx, ids)`, ids 为 nil 即本篇的全改), 见 `.agents/notes/implemented/feature/2026-12-31-repin-preview.md`。
- 挑 quarantined 节点: 它们正在连续失败, 改过去等于换一种扣下。

## Consequences

- 体检的 `subscriptions` 一项在订阅都正常时最多是黄灯; `Pins` 探针每次体检读一次监听器表和候选节点 (2 秒限时)。
- 同地区没有能用节点 (如 JP 池空了) 的行原样留着, 体检的修法里写明要去「监听器」里处理。
- 地区只从节点名读, 读不出地区 (纯 IP 名, 节点行已删除) 的行不改。

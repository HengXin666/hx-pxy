# Agent Note: 客户端文档写显式 GLOBAL, 成员带来源, 地区与占位标记

Status: implemented

Decision-ID: client-global-slim

## Code

- `internal/dataplane/mihomo/compiler_client_global.go`
- `internal/clientprofile/placeholder.go`
- `internal/clientprofile/groupsdelta/delta.go`
- `internal/clientprofile/board/fleet.go`

## Problem

Issue #242, #244。桌面守护进程的 Mihomo 文档里同时有服务端出口组的节点 (机主本机 6615 个 `hx-node-<指纹>`) 和订阅。文档没写 GLOBAL, Mihomo (v1.19.29 `config.go parseProxies`) 就把文档里全部节点和组塞进自动 GLOBAL, 实测 6689 个成员, 其中 3 个是 剩余流量 / 距离下次重置 / 套餐到期 占位; 客户端整组测速一次拨 6689 次。`/groups` 成员只有名字, 类型和延迟, 看不出来源和地区; 出口组整组从来不是可选项。

## Decision

- 合并客户端文档时追加一个 select 组 `GLOBAL` (Mihomo 见到同名组就不再自动生成, `hasGlobal`): `DIRECT`, `REJECT`, 订阅的组 (文档顺序), 服务端出口组整组 (非隐藏), 订阅自己的内联节点去掉占位节点。不放 `hx-node-*`, 不放 hx-pxy 的隐藏组 (`hx-probe`, `hx-audit-*`, `hx-fastest`, `hx-google-ai` 在合并之后才加, 本来就不在)。订阅自己写了 GLOBAL 时原样保留。
- 出口组名随 `Compiled.ClientEgressGroups` 进运行视图; `ClientGroups` 给每个成员填 `origin` (`builtin` | `group` | `egress` | `proxy`), `region` (ISO 代码, 与节点看板同一个 `board.RegionOf`), `placeholder` (`clientprofile.PlaceholderNode`, 按名字里的 剩余流量 / 到期 / 重置 / 官网 等词)。
- IP 验货自动巡检的叶子 (`auditLeaves`) 和节点看板无组时的 GLOBAL 兜底都跳过 `egress` 成员: 出口组名不是节点。

## Alternatives considered

- 什么都不做, 让客户端只藏 `hx-node-*`: 最强理由是零编译改动, 运行时 GLOBAL 不变。否决: 全局模式照样能选到几千个服务端节点, 其它前端 (Verge 式面板, MCP) 仍看到 6689 个; 根因在文档里没有 GLOBAL。
- 把服务端节点挪进 proxy-provider 让自动 GLOBAL 看不到: 最强理由是 GLOBAL 仍由 Mihomo 生成。否决: 要重做服务端编译和共享入口; 出口组也还是选不到。
- GLOBAL 保留 Mihomo 的顺序 (节点在前, 组在后): 否决, 人在 GLOBAL 里先找的是组; 组在前。
- 占位节点从所有组里删掉: 否决, 订阅的组是订阅写的, 改它们的成员会让选择记忆和订阅不一致; 只在 GLOBAL 不放, 其余组由 `placeholder` 让前端隐藏。

## Consequences

- 全局模式里可以直接选出口组; 以前记住的 GLOBAL 选择若是某个 `hx-node-*`, 升级后恢复失败, 自动选择 (autopick) 回到入口组。
- 纯客户端形态 (没有服务端组) 也写显式 GLOBAL, 内容与 Mihomo 自动的相同, 只是组排到节点前面。

## Testing

- `go test ./internal/dataplane/mihomo -run 'ClientGlobal|AnnotateMembers'`: GLOBAL 成员精确列表, 没有 `hx-node-*` 和占位, 订阅自带 GLOBAL 不改, 成员标注; `mihomo -t` (v1.19.29 linux-arm64) 通过。

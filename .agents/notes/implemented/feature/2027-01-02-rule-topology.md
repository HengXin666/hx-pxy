# Agent Note: 规则路由拓扑: 列出全部规则与去向, 改规则目标, 自建节点组

Status: implemented

Decision-ID: rule-topology

## Code

- `internal/api/client_topology.go`
- `internal/clientprofile/topology.go`

## Problem

机主原话 (2027-01-02, #252): 拓扑视图只显示一条 "我 -> 某订阅代理 -> 某目的地"; 他有很多规则, 要看到**每一条规则和它去哪**
(组 / 节点 / DIRECT / REJECT), 能就地改一条规则走哪个代理或组并立即生效, 能自己建一组节点让它在组内自动挑以吸收单节点波动。
已有的 Qt 拓扑 (`client/qt/src/models/topology_model.cpp`) 只折叠实时连接, 没流量的规则不出现; 改规则只能手写增强层 YAML。

## Implementation

- `internal/clientprofile/topology.go` (`Topology`: 编译后的规则表, 目标分类, 命中数, 分页筛选)
- `internal/clientprofile/rule_target.go` (按括号外逗号拆规则, `retarget` 键的读与写)
- `internal/clientprofile/rule_retarget.go` (`RetargetRule`)
- `internal/clientprofile/node_groups.go` (`NodeGroups`, `PutNodeGroup`, `DeleteNodeGroup`)
- `internal/clientprofile/compose.go` (rules 层应用 `retarget`)
- `internal/api/client_topology.go`, `internal/api/client.go`, `internal/api/client_routes.go`
- `docs/CLIENT_API.md` §3.4.3, §3.4.4

## Decision

- 拓扑的事实来源是**编译后的客户端文档** (`ClientDocument`), 不是实时连接也不是 Mihomo `/rules`: 它是用户能改的那一份,
  规则文本可以直接拿来改; 实时连接只叠加 `hits` / `rate`, 按 (类型忽略大小写和分隔符, 内容) 归到第一条相同的规则。
- 改规则目标写当前 profile rules 增强层的新键 `retarget` (规则去掉目标后的文本 -> 新目标), 在 delete/prepend/append 之后原位改写目标。
  原位保证匹配顺序不变; 以 "去掉目标的文本" 为键, 订阅刷新改了原目标时用户的选择仍生效。改完再编译一次, 确认规则真的指向新目标
  (来自 script / 全局层的规则改不了, 明确报错)。
- 自建节点组写当前 profile groups 增强层 `prepend` (同名替换), 名字不得与订阅已有的组或节点重名; 删除只删 prepend 里的自建组,
  有引用时与 `DeleteGroup` 一样 409 列出。
- 三个写操作都走 `commit`: 编译 → `ValidateClient` → 持久化 → 热重载 → 失败回滚到上一版层。

## Alternatives considered

- **什么都不做 / 复用现有: 让用户在 配置 → 增强 里手写 rules 层 prepend 和 groups 层。** 最强理由: 零新接口, 已能表达。
  否决: prepend 只能把改过的规则挪到最前, 改变匹配顺序 (它可能抢走后面更具体规则的流量); 用户还得懂 Verge 语法。需求说的正是就地改。
- **rules 层 delete 原规则 + prepend 改过的规则。** 最强理由: 纯 Verge 语义, Verge 也认。否决: 同上, 顺序会变。
- **merge 层整表替换 `rules`。** 最强理由: 能精确表达顺序。否决: 订阅刷新后的新规则全被冻结的旧表盖掉。
- **拓扑从 Mihomo `/rules` 读。** 最强理由: 就是运行中的那份, 含 hx-pxy 自己加的规则。否决: 类型名与配置写法不同, 没有可回写的文本,
  改目标仍要回到编译文档; hx-pxy 自己的规则在文档里标注去 `GET /rules` 看。

## Consequences

- Clash Verge 会忽略 `retarget`; 把增强层导给 Verge 时这部分不生效。
- 逻辑规则 (AND/OR/NOT) 的 payload 写法与 Mihomo 报的不同, 不计命中。

## Testing

internal/clientprofile/topology_test.go (规则拆分, 全表列出与命中, 筛选分页, 改目标原位生效与撤销, 拒绝路径与回滚);
internal/clientprofile/node_groups_test.go (建, 替换, 作为目标, 有引用拒删, 删除, 各种非法输入不写层);
internal/api/client_topology_test.go (路由, 状态码, 错误码)。

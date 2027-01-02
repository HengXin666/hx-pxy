# Agent Note: Qt 客户端规则拓扑页: 服务端分页筛选, 浮层就地改去向与组内切换, 自建节点组

Status: implemented

Decision-ID: rule-topology-qt

## Code

- `client/qt/src/core/rule_topology.cpp`
- `client/qt/src/models/topology_rules.cpp`

## Problem

机主原话 (#252): 拓扑要列出每一条规则和它去哪, 能展开, 看出哪些直连; 就在拓扑上用浮动下拉切换, 不要在订阅页之间跳;
能就地改一条规则的目标; 能自己建节点组; 节点上万也要撑得住。后端 (#256) 已给 `GET /topology` (分页规则, 目标, 命中),
`PUT /topology/rules/target`, `/node-groups`; Qt 客户端只有按实时连接折叠的流量拓扑 (`topology_model.cpp`), 没流量的规则不出现, 也不能改。

## Implementation

- `client/qt/src/core/rule_topology.{h,cpp}` (`RuleTopology`: 筛选, 分页, 可见时 3 s 原地刷新, 改去向)
- `client/qt/src/models/topology_rules.{h,cpp}` (`TopologyRuleRows`: 以规则序号为键, 追加与原地更新)
- `client/qt/src/core/target_search.{h,cpp}` (`TargetSearch`: `GET /groups/{GLOBAL|组}/members` 分页搜索, 分段)
- `client/qt/src/core/node_groups.{h,cpp}` (`NodeGroups`: 列表, 表单校验, PUT / DELETE, 引用报错文案)
- `client/qt/src/models/keyed_row_model.{h,cpp}` (`append`: 下一页不重置视图)
- `client/qt/qml/RuleTopologyPage.qml`, `TopologyRuleRow.qml`, `TargetPicker.qml`, `NodeGroupDialog.qml`, `NavTable.qml` (规则 → 规则拓扑, 页 17), `Main.qml`
- `client/qt/mock/topology.go` (mock 的 `/topology`, retarget, `/node-groups`, `/groups/{name}/members`)
- `client/qt/tests/test_rule_topology.cpp`, `client/qt/tests/fake_daemon.h`

## Decision

- 规则表的事实来源是守护进程的 `GET /topology`; 搜索, 去向, 类型, 只看命中, 只看改过全部放在查询串, 客户端不筛。
  一页 200 条, 列表滚到底取下一页 (插入行, 不重置); 页面可见时每 3 s 用 `offset=0&limit=已加载条数 (最多 500)` 重取,
  同一批规则 (序号相同) 只更新变了的行; 规则表本身变了 (订阅刷新) 才从第一页重来。revision 变化 (别的前端改了配置) 也触发一次重取。
- 行以规则序号 (`index`) 为键: 改去向后规则文本会变, 序号不变。
- 改去向: `PUT /topology/rules/target` 带 If-Match, 成功后立刻改这一行 (文本, 去向, 已改), 再重取确认; 失败弹错误文案并重取。
  空目标 = 还原订阅原去向。
- 候选去向与节点组成员都走 `GET /groups/{name}/members?q=&offset=&limit=100`: GLOBAL 含 DIRECT / REJECT, 订阅组, 出口组, 订阅节点,
  服务端搜索与分页, 几千个节点也只取一页; 自建组单独成段 (GLOBAL 不一定含它们)。行带分段 (内置, 我的节点组, 代理组, 节点),
  ListView 的 section 画段头。
- 组内切换节点复用 `backend.selectNode` (`PUT /groups/{name}`), 只对 `select` 组开放; 浮层同一处, 用分段控件切换模式。
- HX-UI-Qt v0.17 没有可搜索的浮层选择器: 浮层用 `QtQuick.Controls.Basic` Popup + HX-UI-Qt 的 `PopupSurface`, `SearchField`,
  `LatencyPill`, 与库里 `Menu` 的入场动画一致; 组件化进 HX-UI-Qt 记为后续。

## Alternatives considered

- **什么都不做 / 复用现有: 规则页 (`RulesPage.qml`) 加一列去向。** 最强理由: 规则页已有按段折叠与搜索, 改动最小。
  否决: `/rules/groups` 不带命中, 不带目标种类与组当前节点, 也没有能回写的规则文本; 需求要的是就地改与组内切换。
- **一次取全部规则在 QML 里筛。** 最强理由: 筛选即时, 不用分页。否决: 规则可达数万条 (规则集展开前也有上千), 每 3 s 全量重取与 JS 筛选太重。
- **浮层候选直接用本地 `GroupModel`。** 最强理由: 已在内存, 不用请求。否决: 大组与 GLOBAL 可有几千成员, 客户端为性能只保留摘要; 服务端搜索才撑得住上万节点。
- **先在 HX-UI-Qt 做 SearchPicker 组件再消费。** 最强理由: 仓库规则要求缺组件先进库。否决 (本次): 发版需要库 PR 合入与打 tag,
  不在本次授权内; 浮层只由库里的现成部件组合, 记为 HX-UI-Qt 的后续项。

## Consequences

- 超过 500 条已加载时, 500 条以后的行命中不再实时刷新 (守护进程 limit 上限), 滚回前 500 条仍实时。
- 守护进程没有 `/groups/{name}/members` (旧版) 时浮层显示读不到候选; `/topology` 缺失时页面显示错误。

## Testing

`ctest -R rule_topology` (页面解析与组信息, 查询串, 追加与原地刷新, 规则表变动重载, 改去向往返含 If-Match 与失败,
候选分段与分页追加, 节点组表单, 请求体, 引用报错); 对 mock 截 `rule-topology`, `rule-topology-picker`, `rule-topology-group` 深浅两套。

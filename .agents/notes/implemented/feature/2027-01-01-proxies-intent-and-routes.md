# Agent Note: 代理页先筛后测, 路由总览与每组角色

Status: implemented

Decision-ID: proxies-intent-and-routes

## Code

- `client/qt/src/models/route_summary.cpp`
- `client/qt/src/core/backend.cpp`

## Problem

Issue #242, #243。机主在代理页要从几千个节点里一个个挑: 整组测速和优选取组的全部成员, 不看筛选框和 "隐藏超时"; 剩余流量 / 套餐到期 这类信息条和真节点混在一起; 节点卡片看不出地区和来源。页面也不说哪个组是 MATCH 兜底, 哪个被规则用, 模式只在副标题, 于是切组时不知道影响了什么。

## Decision

- 成员带守护进程给的 `origin`, `region`, `placeholder` (CLIENT_API §3.3, #246)。`NodeModel` 永远不显示占位条 (选中的除外), 加地区筛选 (选中的始终留着); `testable()` 是当前显示的可测成员, `GroupModel::testableMembers` 用它, 所以整组测速和优选只测页面上看得见的; 页面不显示的组 (托盘菜单) 仍测全部可测成员。
- "隐藏超时" 改叫 "只看可用", 默认开。
- 地区筛选条: `GroupModel::regions` 把所有组的订阅节点按名字去重后按地区计数, 旗帜由 ISO 代码拼区域指示符; 一次选一个地区, 对所有组生效, 与文字筛选叠加。
- 节点卡片第二行加来源: 订阅节点写地区名, 出口组写 "自建出口组", 组写 "代理组"。
- `routes::summarize` (纯函数, 输入 `/rules`, `/groups`, 模式): 兜底入口 (规则模式 MATCH 的目标, 全局模式 GLOBAL, 直连为空) 和沿当前选择走到节点的链; 规则按层计数 出口组入口 (内置里带 IN-NAME / IN-USER 的) · 内置 · 全局增强 · 订阅增强 · 订阅; 每组一行角色。客户端算, 不加接口: `/rules` 每条已带 `source` 和 `proxy`。
- 代理页顶部 "路由总览" 卡片: 模式切换, 兜底链用 HX-UI-Qt 的 `ChainFlow` (点一跳滚到那个组或定位那个节点), 规则分层徽标和 "看规则"; 组卡片标题旁显示角色, 在兜底链上的组带 "当前出口链"。

## Alternatives considered

- 什么都不做, 让机主用 节点看板 的分面筛选: 最强理由是看板已有地区 / 标签 / 状态分面和批量操作。否决: 看板不能在组里选节点, 也不影响代理页的测速; 机主抱怨的正是选节点这一步。
- 守护进程出一个 `/routes` 接口: 最强理由是 Web 控制台和 MCP 也能用。否决 (这次): 数据都已在 `/rules` 和 `/groups`, 纯函数在客户端可测; 别的前端要时再下沉。
- 地区多选: 否决, 一个地区一点就到, 多选用文字筛选 `香港|日本`。
- "只看可用" 连未测的也藏: 否决, 刚换订阅时全是未测, 会把组藏空。

## Consequences

- 以前关掉过 "隐藏超时" 的用户保持关闭 (偏好按值保存); 新装默认开。
- 全组测速的数量随筛选变, 按钮提示写 "显示的 N 个"。

## Testing

- `tests/test_proxies_intent.cpp`: 兜底链, 分层计数, 各模式下的角色; 占位不显示, 只看可用与地区筛选后 `testable()` 与 `testableMembers` 只含显示的成员; 地区计数与旗帜。

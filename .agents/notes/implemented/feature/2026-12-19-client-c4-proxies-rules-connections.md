# Agent Note: 代理 / 规则 / 连接页的品牌图标在 C++ 里按名称和主机匹配一次并缓存, 节点过滤改成可解析的语法, 测速并发全局封顶

Status: implemented

Decision-ID: client-c4-proxies-rules-connections

## Code

- `client/qt/src/core/backend_latency.cpp`
- `client/qt/src/models/brand_match.cpp`

## Context

Extends [客户端整组测速流式化](2026-12-19-client-latency-streaming.md): 它的每组上限 8 现在再加一个所有组共享的上限。

## Problem

用户反馈 (issue #26): 规则、测试、代理组没有产品图标, 认不出; 代理页过滤只能按子串; 连接页只有一张平表,
看不到完整链路。成熟客户端 (Clash Verge Rev, Mihomo Party, zashboard) 都有图标、`delay<200` / `type=vless`
过滤和连接详情抽屉。难点是连接页: 2000 条连接每秒一刷, 如果每行每次在 QML 里跑 `HxBrands.brandFor`
(遍历几百个关键词), 一秒就是几十万次字符串匹配。

## Implementation

- `client/qt/src/models/brand_match.h`, `client/qt/src/models/brand_match.cpp` (`brand::forName` / `forHost` / `forRule`, 缓存, `hostKey`, `flagOf`)
- `client/qt/src/models/node_filter.h`, `client/qt/src/models/node_filter.cpp` (`NodeFilter::parse`)
- `client/qt/src/models/node_model.cpp` (`flag` / `label` / `brand` 角色, 单节点测速转圈)
- `client/qt/src/models/connection_model.cpp` (`brand` 角色, `get(id)`, `applied`)
- `client/qt/src/models/rule_group_model.cpp` (`brand` / `proxyBrand` 角色)
- `client/qt/src/core/latency_run.h` (`LatencyBudget`), `client/qt/src/core/backend_latency.cpp`
- `client/qt/src/main.cpp` (`brand::setResolver(&hxui::HxBrands::brandFor)`)
- `client/qt/qml/GroupCard.qml`, `client/qt/qml/NodeTile.qml`, `client/qt/qml/RulesPage.qml`, `client/qt/qml/PolicyChip.qml`,
  `client/qt/qml/ConnectionsPage.qml`, `client/qt/qml/ConnectionsTable.qml`, `client/qt/qml/ConnectionDrawer.qml`
- `client/qt/tests/test_c4_brands_filter.cpp`

## Decision

- **品牌在 C++ 模型角色里给出, 按名称 / 主机缓存**: `hxpxy_core` 不链接 QML 库, 所以匹配器以函数注入
  (`brand::setResolver`, main.cpp 装 `HxBrands::brandFor`, 测试装假的)。主机先取注册域名的那一段
  (`www.youtube.com` → `youtube`, `a.b.co.uk` → `b`), 不中再把整个主机按词匹配; IP 不匹配。缓存上限 8192 条, 满了清空重来
  (不无界增长)。连接页每秒刷新只做一次哈希查找; 解析器每个新主机跑一次 (单测 `brandCacheAcrossTicks` 守住)。
- **规则的图标看载荷**: RULE-SET / GEOSITE / DOMAIN-KEYWORD / PROCESS-NAME 按名称, DOMAIN* 按主机, 其他类型给类型图标;
  策略单独一个 `proxyBrand` 用在策略胶囊上 (DIRECT 绿, REJECT 红, 组为品牌色加图标)。
- **节点过滤语法** (照 CVR): 空格分隔为且, `!` 取反, `a|b` 多选, `/re/` 正则 (大小写不敏感), `delay<200` 等比较 (未测与超时
  不参与比较), `delay=timeout|untested`, `type=vless`, `udp`。坏的正则或输入一半的 `delay<` 不生效, 而不是什么都不显示。
- **测速并发全局封顶**: 每组仍是 8, 但几个组同时测 (它们大多共享节点) 时总在途请求也不超过 8 (`LatencyBudget`)。
  单击延迟胶囊只测那一个节点, 不占预算 (用户明确的单次动作), 测试中再点无效。
- **连接表是客户端自己的 ListView**, 不用 HX-UI DataTable: DataTable 单元格只能是文字或 Badge, 放不下主机图标。
  点击行打开右侧抽屉, 只在打开时每个快照后读那一行 (`ConnectionModel::get`)。

## Alternatives considered

- **什么都不做 / 复用现有: QML 里每个委托绑定 `BrandIcon { name: host }`。** 最强理由: 零 C++ 改动, BrandIcon 本来就这么用。
  否决: 委托复用与每秒 dataChanged 会让可见行反复调用 `brandFor`; 主机还要先截出注册域名, 这段逻辑放在 QML 里每次都得重算。
  代理组头只有几个, 仍直接用 `BrandIcon { name }`。
- **在 HX-UI DataTable 加一个「图标单元格」列选项。** 最强理由: 通用, 别的表也能用。否决 (本轮): 本仓库不改 uiqt; 已作为
  通用组件需求上报。等 DataTable 支持后可把 `ConnectionsTable.qml` 换回去。
- **每组上限之外不加全局上限。** 最强理由: 简单。否决: 三个共享节点的组同时测就是 24 个并发握手, 正是上一篇 note 要避免的。
- **把单节点测试也放进预算排队。** 否决: 用户点了就该立刻看到转圈并出结果, 一次一个请求不构成压力。

## Consequences

- `brand::` 的缓存是进程内全局状态, 只在主线程用; `setResolver` 会清空它。
- 连接的源地址不在 hx-pxyd 的 `/connections` 契约里, 抽屉不显示「源」; 要显示需后端加字段。
- 按延迟排序时节点网格仍会整体重建 (NodeModel 顺序变化走 reset), 没有 FLIP 动画。

## Testing

- `ctest -R c4_brands_filter`: 过滤语法, 主机键, 规则与名称匹配, 2000 行连续刷新不重复调用解析器, 抽屉数据, 单节点转圈,
  跨组预算。
- `--screenshot-pages proxies-testing,rules-expanded,connections-detail` 深浅两套截图。

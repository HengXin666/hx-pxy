# Agent Note: 客户端拓扑页在 C++ 里按 1 Hz 聚合连接, 入口取 Mihomo 的入站元数据

Status: implemented

Decision-ID: client-topology

## Code

- `client/qt/src/models/topology_model.cpp`
- `internal/dataplane/mihomo/client_controller.go`

## Problem

用户要一个 Clash Party / zashboard 那样的实时拓扑: 流量从哪进 (TUN / 系统代理 / 端口), 命中哪条规则, 经哪个组,
从哪个节点出去。连接快照 (`GET /connections`, `connections` 事件) 每秒一份、可达 2000 条; 而 `chains` 只有出口与组,
没有入口。HX-UI-Qt 0.3 的 `TopologyGraph` 已能画 (布局、折叠、悬停都在库里), 缺的是把连接折成四列的数据。

## Implementation

- `client/qt/src/models/topology_model.{h,cpp}` (`TopologyModel`: 聚合, 节流, 筛选词)
- `client/qt/qml/TopologyPage.qml` (度量切换, 暂停, 点节点跳到连接页)
- `client/qt/src/api/types.{h,cpp}`, `internal/clientprofile/dataplane.go`,
  `internal/dataplane/mihomo/client_controller.go` (连接的 `inbound` / `inboundType` / `inboundPort`)
- `client/qt/src/models/connection_filter.cpp` (筛选也匹配 `inbound`), `client/qt/qml/ConnectionsPage.qml` (外部设的筛选词回填搜索框)
- `client/qt/qml/Main.qml` (页 7, `wantConnections` 含拓扑页, 点节点经 `navigate` 跳到连接页)

## Decision

- 四列: 入口 → 规则 → 代理组 → 出口。入口优先按 `inboundType == Tun` 认 TUN, 再按 `inboundPort` 对状态里的端口
  (混合端口在系统代理开着时叫「系统代理」, SOCKS5, HTTP, 共享入口, 统一入口), 再用监听器名; 旧守护进程没有这些字段时
  退回进程名。规则把 Mihomo 的 `RuleSet` / `GeoIP` 等写回配置里的写法 (`RULE-SET`, `GEOIP`)。`chains` 多于一跳时
  最外层 (`chains.last()`) 是组, `chains[0]` 是出口; 只有一跳的连线从规则直连出口。
- 守护进程把 Mihomo 连接元数据的 `inboundName` / `type` / `inboundPort` 原样透传成可选字段, 不在服务端分类:
  端口与系统代理状态客户端本来就有, 分类规则留在一处。
- 聚合在 C++ (`TopologyModel::aggregate`, 每条连接 O(1) 哈希累加), 只在页面可见且未暂停时开 1 s 定时器, 且只在连接
  或上下文 (组, 状态) 变了时重算; 结果与上次相同就不发 `graphChanged`, 空闲的图不重绘。度量: 速率 (上+下行, 速率为 0
  的连接不画), 连接数, 总量。
- 点节点: `filterFor(id)` 给出连接页的筛选词 (规则载荷, 组名, 节点名, 入口的监听器名或进程名), 页面设好
  `backend.connections.filterText` 后发 `navigate(3)`; 「其他 N 项」没有筛选词, 只跳转。

## Alternatives considered

- **什么都不做, 让用户看连接表。** 最强理由: 连接页已有全部连接与 chains, 不加代码.
  否决: 连接表没有入口信息, 也看不出流量在入口, 规则, 组, 节点之间怎么分布, 这正是用户要的拓扑
- **在 QML 里用 JS 每秒遍历连接模型聚合。** 最强理由: 不加 C++ 类, 改起来快。
  否决: 2000 行每秒逐行 `data()` 取 QVariant 并建 JS 对象, 正是连接表改用 C++ diff 要避免的开销
- **守护进程直接给出「入口」分类 (tun / system-proxy / mixed ...)。** 最强理由: 客户端少一段逻辑, Web 控制台也能用。
  否决: 系统代理开没开、端口号都是客户端已有的状态, 服务端再分一遍就有两套规则; 原样透传也让旧客户端不受影响
- **只用进程名做入口列。** 最强理由: 不用改 API。
  否决: 进程说的是「谁」不是「从哪进」, 用户要看的是 TUN 与系统代理各接了多少; 进程名只做旧守护进程的退路

## Consequences

- Main.qml 的 `wantConnections` 绑定要包含拓扑页, 否则页面打开时没有连接快照
- `inbound*` 是可选字段; mock 按权重给 TUN / 混合端口 / 共享入口, 规则集按主机名给 openai / youtube / github 等

## Testing

`ctest -R topology` (四列与连线求和, 入口命名与退路, 规则类型, 度量, 只在激活且有变化时重建, 2000 条的耗时);
`go test ./internal/dataplane/mihomo -run TestManagerConnectionsCarriesInbound`; 对 mock 截 `topology` 深浅两套。

# Agent Note: 节点看板在守护进程一次拼好, 分页筛选后只回一页; 批量写普通增强层

Status: implemented

Decision-ID: client-node-board

## Code

- `internal/clientprofile/board/fleet.go`
- `internal/clientprofile/board/page.go`
- `internal/clientprofile/board_view.go`
- `internal/clientprofile/board_batch.go`
- `internal/api/client_board.go`
- `internal/dataplane/mihomo/compiler_client.go`
- `client/qt/src/core/node_board.cpp`
- `client/qt/qml/NodeBoardPage.qml`

## Problem

机主 (#164): 订阅动辄几千个节点, 加上 Agent 和外部服务在用, 想一眼看到每个节点被谁用 (服务名, 进程名), 各代理组的状况,
使用情况和订阅更新情况, 并能批量管理。之前只有 代理 页按组铺瓷砖, 用量 (#168) 只有 API, 没有一张按节点的表, 也没有批量操作。
真用时还发现: Mihomo 的 `find-process-mode: strict` 只在配置里有 PROCESS-NAME 规则时才查进程, 大多数机场配置没有, 每个程序都显示成「本机」。

## Decision

- 看板行 = 组列表 (#170 的共享 frame) 里每个叶子节点去重, 按配置首次出现的顺序; 组列表的序号或停用列表变了才重建
  (`board.Build` 要读每个名字认地区), 每次请求只 `board.Join` 用量, IP 验货与标签, 再筛选, 排序, 分页; 分面按全表计数。
- 节点最近使用者: usage 账本的节点维加 `recent` (窗口内用过的使用者, 有界), `consumers` 仍是此刻在用的。
- 批量: 标签只存元数据 (`client_node_tags`, 按订阅); 停用 / 启用写当前订阅 `proxies` 增强层的 `delete`, 加入组写 `groups`
  增强层 `prepend`; 都是用户在 订阅 → 增强 里看得到, 撤得掉的普通编辑, 走同一套编译与应用。批量可以按名字, 也可以把筛选本身交给守护进程解析。
- `find-process-mode` 改为 `always`。成本实测 (Mihomo v1.19.29, 1000 条串行代理连接, 读 /proc 的 CPU 时间, 容器 2 核 arm64):
  off 约 0.95 ms/条, always 约 1.1-1.2 ms/条, 多 0.15-0.24 ms/条 (每千条 150-240 ms), 进程数从 100 加到约 1900 (fd 700 → 37k) 不变。
  每秒 100 条新连接约多 2% 单核, 所以一直开, 不做「只在看板打开时开」(那要重载配置, 断掉所有连接)。
- Qt: `NodeBoard` 只在页面可见时每 5 秒拉当前标签页 (节点 / 组 / 使用者), 一页 100 行, `ListView` 只建可见行; 使用者按类型一个图标
  (桌面程序用产品标志, Agent `sparkles`, 代理服务 `send`, 局域网设备 `wifi`, 本机 `house`)。

## Alternatives considered

- **什么都不做 / 复用 代理 页。** 最强理由: 组瓷砖已经能看延迟, 也能测速。否决: 瓷砖按组铺, 同一节点在十几个组里重复,
  看不到谁在用, 也没有跨组的筛选和批量。
- **客户端拉整个组列表自己拼。** 最强理由: 后端零改动, groups.delta 已经推全量。否决: 七千节点乘十几个组在 QML 里过滤和排序会卡,
  Web 与 MCP 还要各写一份; 守护进程已有共享 frame, 拼一次全客户端共用。
- **停用写独立的「黑名单」表。** 最强理由: 不碰用户的增强层。否决: 多一处看不见的状态, 用户在 增强 里看不出节点为什么没了;
  `delete` 本来就是增强层的语义。
- **find-process-mode 只在看板打开时 always。** 最强理由: 平时零开销。否决: 切换要重载 Mihomo 配置, 打断连接; 实测开销小。

## Consequences

- `GET /board/nodes`, `GET /board/groups`, `POST /board/batch` (CLIENT_API §3.13); Qt 侧栏 高级 → 节点看板 (页 16)。
- 停用的节点从所有组消失, 在看板筛 `已停用` 可以再启用; 标签跟着订阅, 换订阅后另起一套。
- 用量仍只在内存 (#168 的限制不变)。

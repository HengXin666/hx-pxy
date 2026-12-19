# Agent Note: Qt6 桌面客户端只做 hx-pxyd 的前端, 状态全在守护进程, 列表在 C++ 增量更新

Status: implemented

Decision-ID: qt-desktop-client

## Code

- `client/qt/src/core/backend.cpp`

## Problem

客户端形态 (docs/CLIENT.md §6.2) 要一个取代 Clash Verge Rev 的 Linux 桌面程序: 托盘实时网速, 模式 / 系统代理 / TUN,
代理组与延迟, 2000 条连接的实时表, 配置与增强层, 日志。它必须和 Web 控制台看到同一份状态, 并且上千条连接时不卡。
后端与客户端并行开发, 只共享 docs/CLIENT_API.md 这份契约。

## Implementation

- `client/qt/src/core/backend.h` (唯一给 QML 的对象, 事件分发, 刷新策略)
- `client/qt/src/api/` (ApiClient, SseParser, EventStream, typed payloads)
- `client/qt/src/models/connection_model.cpp` (按 id 的增量 diff)
- `client/qt/src/tray/` (托盘图标渲染与菜单)
- `client/qt/mock/mockserver.go` (契约的内存实现, 供开发与截图)
- 界面组件: HX-UI-Qt (见 `2026-12-19-client-ui-hx-ui-qt.md`)

## Decision

- 客户端不保存代理状态: `state` 事件整份替换状态, `groups` 事件整份替换代理组, revision 变化时重新拉配置与规则;
  写请求都带 `If-Match: <最近的 revision>`, 409 时先全量刷新再提示。本地只存界面偏好 (地址, 令牌文件, 主题, 测速)。
- JSON 只在 C++ 里解析成 typed struct; QML 只绑定属性与模型角色, 不拼 JSON, 不排序。
- 连接表: `connections` 话题单独一条 SSE, 只在概览或连接页可见时订阅; 负载在线程池解析 (只保留最新一份),
  回到 GUI 线程按 id diff —— 删除按连续区间, 变化的行一次 `dataChanged`, 新行一次追加, 从不 reset;
  排序与筛选是 C++ 的 QSortFilterProxyModel, 比较直接读 typed 行。
- 日志: 环形缓冲 5000 条, 120 ms 批量插入; 暂停时积压不丢 (同样有上限)。
- 托盘图标每秒用 QPainter 画上下行速率, 22/24 px 去掉小数换更大的字, 文字带反差描边以适配深浅面板。
- 主题与组件来自 HX-UI-Qt (由 HX-UI 的 `dist/tokens.json` 生成), 客户端不手写颜色, 也不自带组件。

## Alternatives considered

- **什么都不做, 继续用 Clash Verge Rev。** 最强理由: 现成, 功能全。
  否决: 两个 TUN 共存正是 docs/CLIENT.md §1 的回环根因; Verge 也看不到 hx-pxy 的入口与远程服务器
- **客户端直连 Mihomo External Controller (像 Verge 那样)。** 最强理由: 连接与延迟接口现成, 不用等后端。
  否决: AGENTS.md §3 禁止前端直连数据面; 两个前端也就无法经同一个 revision 同步
- **QML 里用 XMLHttpRequest / JS 解析与 ListModel。** 最强理由: 代码少, 改界面快。
  否决: 2000 行 / 秒的 JSON 在 JS 里解析和 ListModel 整表替换会掉帧, 也无法单测
- **每秒整表 `beginResetModel` 替换连接。** 最强理由: 实现最简单。
  否决: reset 丢滚动位置, 重建所有委托, 排序代理也要全量重排; diff 后每 tick 约 3 ms (2000 行, 含排序代理)
- **托盘用 KF6 StatusNotifierItem。** 最强理由: KDE 下能力更多 (HXLoLi-Studio 用的就是它)。
  否决: 多一个只在 KDE 有的依赖; QSystemTrayIcon 在 KDE 上本身就走 SNI, GNOME 没有扩展时速率仍在 tooltip
- **Widgets 界面。** 最强理由: 原生控件, 无 QML 引擎开销。
  否决: 用户已有的 HXLoLi-Studio 是 Qt Quick, 组件写法与观感要一致

## Consequences

- 后端必须按契约在每个写操作后推 `state`, 选择 / 延迟变化时推 `groups`, 否则客户端界面不会更新
- 新的 API 字段要先进 `src/api/types.*` 再到模型角色; QML 不碰原始 JSON
- 托盘只有在桌面提供托盘时才可用; 没有托盘时关闭窗口即退出 (不然无法找回窗口)
- mockserver.go 是契约的第二份实现, 契约改动时要一起改

## Testing

`ctest` (client/qt/README.md): ApiClient 解析与真实 HTTP 往返, SSE 任意分块, 连接 diff 与 2000 行性能, 托盘图标,
其它模型; `backend_live` 在设置 `HXPXY_MOCK_URL` 时对 mock 跑端到端。界面用 `--screenshot-dir <dir> --screenshot-all`
在 Xvfb 下截每页的深浅两套图人工检查。

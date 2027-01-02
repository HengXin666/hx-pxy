# Agent Note: Qt 客户端网速列, 测一下, 网速历史, 自动抽样设置与切换关闭三档

Status: implemented

Decision-ID: qt-speed-switch

## Code

- `client/qt/src/core/node_speed.cpp`

## Problem

后端已合入按节点落库的网速结果与看板 `speed` 字段 (#259), `POST /speed/test`, `GET /speed/history`, 自动抽样 `/speed/sampler`
(#253), 以及切换后关闭连接的三档 `switchClose` (#261); Qt 客户端看板没有网速列, 不能按网速排序, 不能单测一个节点,
看不到历史, 设置里只有「切换后断开旧连接」的开关, 没有抽样的开关, 按流量计费与预算。

## Implementation

- `client/qt/src/core/node_speed.{h,cpp}`: `NodeSpeed` (测一下默认轻量 `mode=light`, 同时只测一个; 历史按需拉),
  `SpeedSampler` (设置页可见时每 5 s 读 `/speed/sampler`, 写开关, 按流量计费, 预算); `speedCell()` 给看板行加网速字段
- `client/qt/src/core/node_board_rows.cpp` (行带网速), `client/qt/src/api/types.{h,cpp}` (`switchClose`, `switchCloseBody`),
  `client/qt/src/core/client_status.h`, `backend.h`, `backend_actions.cpp` (`setSwitchClose`)
- `client/qt/qml/NodeBoardRow.qml`, `NodeBoardFilters.qml` (排序 网速 / 视频), `NodeBoardPage.qml`, `SpeedHistoryPopover.qml`,
  `SpeedSamplerSettings.qml`, `SettingsPage.qml`
- `client/qt/mock/speed.go` (mock 的 `/speed/*`, 看板 speed join), `mock/diagnose.go` (`{"mode"}`)
- `client/qt/tests/test_node_speed.cpp`, 截图 `board-speed-testing`, `board-speed`, `board-speed-history`, `settings-speed`

## Decision

- 网速列只读看板 `speed` (最新一条), 点开才拉 `GET /speed/history`; 浮层与规则拓扑的选择浮层同一做法 (Basic Popup + `PopupSurface`)。
- 测一下默认轻量 (`mode=light`, Cloudflare 与 Apple, 最多 2 MB), 省订阅流量; 同一时刻只允许一个 (守护进程也只有一把测试锁), 结果弹一行并刷新看板。
- 切换关闭用分段控件三档 (智能 / 全部断开 / 不断开); 守护进程没报 `switchClose` (旧版) 时写 `{"enabled"}`, 智能与全部都读作开。
- 抽样设置读守护进程报的字段: 有 `monthlyMB` / `budget` 按月 (`0` = 按订阅额度 1%, 显示订阅总额), 否则按旧版的 `dailyMB` 按天,
  写回时用同一个键; 本月测速流量读 `traffic` (自动与手动分开); 没有 `/speed/sampler` (404) 时整节隐藏。
- 设置 > 纯净度数据源密钥 (`client/qt/src/core/ip_audit_keys.{h,cpp}`, `IpAuditKeysSettings.qml`, #264 的 IPQS / ipdata 与原有带密钥来源):
  只写, 每个来源显示 已设 / 未设, 输入框是密码框, 保存后清空; 守护进程从不回密钥, 客户端也不留。
- 浮层里另给「完整测」(`mode=full`, 含视频目的地): 轻量测不出视频档, 需要时才花这份流量。

## Alternatives considered

- **什么都不做 / 复用现有: 代理页已有单节点网速测试弹窗 (`SpeedTestDialog`)。** 最强理由: 已有图表与取消。否决: 它测单目的地且不落库,
  看板要的是存下来的多目的地结果与排序。
- **把测一下与历史放进 `NodeBoard`。** 最强理由: 少一个类型。否决: 看板类已承担分页, 筛选, 批量; 另一个并行分支也在改它, 独立类冲突小。
- **抽样预算用输入框。** 最强理由: 任意值。否决: 四档分段与 IP 质量的重验周期一致, 够用且不会输错。

## Consequences

- 看板每页 100 行各带一份网速字段, 解析开销可忽略; 历史浮层只在打开时请求。
- 旧守护进程: 看板 `speed` 为空时网速列显示「—」, 测一下与历史报读不到。

## Testing

`ctest -R node_speed` (网速单元格, 看板行, 排序查询串, 历史比例与目的地, 测一下往返含轻量与忙, 抽样按月与旧版按天, 写回键, 404 隐藏,
切换三档解析与旧版请求体); 对 mock 截上述四张, 深浅两套。

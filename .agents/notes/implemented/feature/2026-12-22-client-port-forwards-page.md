# Agent Note: 端口映射页 (#100 f5): Qt 显示并管理守护进程看护的 SSH 本地转发

Status: implemented

Decision-ID: client-port-forwards-page

## Code

- `client/qt/src/core/client_forwards.cpp`
- `client/qt/src/models/forward_rows.cpp`

## Problem

#100 (属 #98): 机主手写的 `ssh -N -L` (systemd 用户单元或终端里挂着) 在桌面上看不见: 断了不知道, 端口是多少要翻单元文件。
后端已有 `internal/portforward` 与 `/api/v1/client/forwards` (`docs/CLIENT_API.md` §3.8: 增删改, 重启, 扫描与接管 systemd 单元并回滚,
SSE topic `forwards`), Qt 客户端此前不读它们。页面要: 列表 (名称, 可复制的本机地址, 远端地址, 经过的 SSH 主机), 状态灯与失败时
ssh 最后一行错误, 开关, 重启, 编辑 / 新建, 删除确认, 发现可接管单元时的横幅与接管结果 (含回滚原因), 实时更新, 空状态一句话说明。

## Implementation

- `client/qt/src/models/forward_rows.cpp` (`forwardrows::`): 纯函数。`row` 把一项转成 `KeyedRowModel` 的行 (`status` 角色而不是
  `state`: `state` 是 QML Item 自带属性); 失败行的 `detailText` 是 `lastError` 加 `nextRetryAt` 的本地时刻; IPv6 主机加方括号。
  `formError` / `body` 是对话框的本地校验与请求体 (不带 `enabled`: 新建默认开, 更新保持); `toggleBody` 是开关的 PUT, 因为 PUT 是全量,
  它带上行里的全部字段只改 `enabled`。`errorText` 翻译 `forward_port_taken`, `too_many_forwards`, `invalid_request`。`scan` 只把
  `supported` 且 (`active` 或 `unitEnabled`) 的单元放进「一键接管」, 与守护进程的 `actionable` 同一口径; `adoptSummary` 把每个失败单元的
  错误与 `rolledBack` 写成一句
- `client/qt/src/core/client_forwards.cpp` (`ClientForwards`, QML 里的 `clientForwards`): 用主 `ApiClient` (本机 `/api/v1/client`,
  与 Backend 共享令牌和 revision)。页面可见时 `active` 打开一条只订 `forwards` 的 `EventStream`, 不可见就关; GET 一次再由事件整表替换。
  流开头的 `state` 只把 revision 往前推, 权威来源仍是 Backend 的主流。写 (新建, 修改, 开关, 删除, 接管, 交还) 带 If-Match;
  `restart` 与 `import-systemd` 不改状态, 不带。409 `revision_conflict` 时回答头已把 revision 前移, 这里重新拉列表并报文案; 开关失败
  时行回到守护进程的值 (`ToggleSwitch` 设 `checkable: false`, 只发请求不自己翻转)
- QML: `ForwardsPage.qml` (页, 横幅, 空状态), `ForwardRow.qml`, `ForwardDialog.qml`; `Main.qml` 页号 14, 侧栏放在「服务器」组里
  (都是到别的机器), 图标 `link`; 管理远程时隐藏 (客户端 API 不经透传, 远程的映射不归本机)。截图 `forwards`, `forwards-edit`
- `client/qt/mock/forwards.go`: 契约的内存实现, 打开后 1.2 秒到 running, `*.internal` 目标总是 failed, `pg-tunnel.service` 接管失败并回滚;
  mock 的事件流订了 `forwards` 时先发一次列表 (与守护进程一致)

## Decision

- 列表状态只来自守护进程, 不在客户端推测 (例如不在点开关后自己画「运行中」); 写的应答项立即替换该行, 之后以事件为准
- 事件流按页面可见开关, 与连接页的 `connections` 同一做法: 看不见时守护进程不必为它推送
- 新页面单独一个 C++ 对象而不是塞进 `Backend` (已 210 行头文件, 动作分在多个文件): 与服务器页, 中转页的结构一致, 测试能单独构造

## Alternatives considered

- **什么都不做, 用户继续 `systemctl --user status` / 看终端。** 最强理由: 后端已能接管并看护, 状态在 API 里, 零前端代码。否决: #100 的目标
  就是在桌面上看见并管理; 没有页面, 接管入口与失败原因都没人看到
- **复用现有 `Backend` 的主事件流, 把 `forwards` 加进它的 topics。** 最强理由: 少一个连接, 侧栏计数一直是新的。否决: 每次映射或状态变化
  都会推给所有时刻, 而大多数时间页面不在屏幕上; 旧守护进程不认 `forwards` topic 时会让整条主流 400, 拖垮全部页面
- **轮询 `GET /forwards`。** 最强理由: 简单, 与旧守护进程兼容。否决: 状态 (starting → running, failed 的重试) 是秒级的, 轮询要么慢要么
  浪费; API 已提供只在变化时推送的事件
- **QML 里直接拼 JSON 与判断错误 code。** 最强理由: 少 C++ 文件。否决: `client/qt/README.md` 与 `docs/CLIENT_UNIFY.md` §7 约定 QML 不拼 JSON,
  且逻辑放在 C++ 才能写单元测试

## Consequences

- 侧栏计数只在页面打开过并加载后出现 (与服务器页相同); 失败数用 `!` 徽标
- 守护进程没有 forwards 服务 (旧版本) 时 GET 404, 页面显示「守护进程版本过旧」, 事件流遇到 400 停止重试
- 侧栏在 800 px 高的窗口里需要滚动才能看见最后一项 (HX-UI-Qt `Sidebar` 不会把选中项滚进视野)

## Testing

`client/qt/tests/test_forwards_page.cpp` (`forwards_page`): 行与文案 (含纳秒时间戳), 表单与请求体, 开关的全量 PUT, 错误文案, 可接管筛选与接管摘要,
原地更新与事件, 对本地 QTcpServer 的 If-Match / 409 / 重新拉取 / 重启不带 If-Match; 设 `HXPXY_MOCK_URL` 时对 mock 跑实时流, 新建, 端口冲突, 接管回滚。
`go test ./client/qt/mock` 覆盖 mock 的 revision, 端口冲突, 启动延迟与接管。

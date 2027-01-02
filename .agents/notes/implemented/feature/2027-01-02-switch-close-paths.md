# Agent Note: 所有换出口的路径走同一条关闭路径; smart 模式旧成员还通时保留长连接

Status: implemented

Decision-ID: switch-close-paths

## Code

- `internal/switchclose/closer.go`
- `internal/dataplane/mihomo/switch_close.go`
- `internal/clientprofile/switch_close.go`
- `internal/api/switch_select.go`
- `cmd/hx-pxyd/switch_close.go`

## Problem

Issue #254 (机主 2027-01-02): 切换后必须真的切过去, 旧连接不能挂在旧出口上, 但也不能一切全断, 有的连接 (SSH, WebSocket)
断了就回不来。#257 只让客户端形态的用户选择按原成员精确关闭; 服务器形态的组选择, 开箱自动选, 应用后恢复到不同成员,
住宅轮换, url-test / fallback 自己换节点, 配置删掉节点都换了出口却不关旧连接; 关闭也只有开 / 关, 不区分旧出口死活。

## Implementation

- `internal/switchclose`: `Closer.AfterSwitch(Switch{Group, Previous, Next, Reason})` 读一次连接表, 选出 `chains` 里紧挨组的是原成员的连接
  (原成员为空退回按组名), 按 `Mode` 关: `all` 全关; `smart` 先挑长连接候选 (目的端口在 `Policy.KeepPorts`, 默认 22; 或建立超过
  `LongLivedAfter`, 默认 5 分钟), 没有候选就全关, 有候选才问 `Controller.MemberAlive(原成员)`: 死则全关, 活 (或判断不出) 则保留端口候选,
  对年龄候选隔 `SampleAfter` (1 秒) 再读一次表, 字节数在涨的保留, 其余关; `off` 不关。总时限 5 秒, 脱离调用方取消, 并发 8,
  失败只记日志。`CloseRemoved(exists)` 关链路里有已不存在名字的连接 (被删节点等同死, 不保留长连接)
- `Selecting` 包住只有 `SelectProxy` 的调用方: 读当前成员 → 选择 → 成员变了就 `AfterSwitch`; 读不到当前成员时照常切换但不关
  (按组名会连新成员的连接一起关)。`Watcher.Run` 是唯一常驻 goroutine: 每 30 秒 `Source.AutoGroupNows`, 与上轮比, 变了的组以
  `ReasonAuto` 关 (一轮至多 8 组, 其余留在下一轮); `Applied()` 信号 (容量 1) 触发 `Sweep` = `ProxyNames` + `CloseRemoved`, 空表不清
- `internal/dataplane/mihomo/switch_close.go`: `SwitchController` (连接表, 关单条 404 视为成功, `MemberAlive` = `/proxies/{name}` 的
  `alive` 为 false 或 404 即死, 否则 1.5 秒延迟测试), `AutoGroupNows` (整表 `/proxies` 只在应用后或每 10 分钟读, 其余按组读, 至多 32 组),
  `ProxyNames`, `GroupNow`, `SetAppliedHook` (`Apply` 成功后在锁外调用); 原 `CloseConnectionsVia` 删除
- 调用方: `clientprofile` 的 `SelectGroup` (用户), `pickWorkingNodes` (自动选, GLOBAL 与入口组), `restoreSelections` (先 `ClientGroupNow`,
  恢复到不同成员才关); `api.selectWithClose` (服务器形态组选择, 当前成员取 `ReadGroup`); 住宅由 `cmd/hx-pxyd` 注入 `Selecting`
  作为 `residential.Selector`; `cmd/hx-pxyd/switch_close.go` 组装 `Closer` (模式 = 客户端设置, 无客户端层时默认 smart), `Watcher`
  作为后台任务 `switch_close_watch`
- 设置: `Settings.SwitchClose` (`switchClose`, 空读 `CloseOnSwitch`: true → smart, false → off), 写入时两个字段同写;
  `/status.switchClose`, `PUT /close-on-switch` 接受 `{"mode"}` 或旧 `{"enabled"}`

## Decision

- 一个包持有策略与有界关闭, 各路径只报 "组从谁换到谁"; 数据面只提供 `Controller` / `Source`, 领域包不依赖 Mihomo 类型
- smart 只在有长连接候选时才做健康检查与第二次读表: 常见切换 (全是新开的网页连接) 仍是一次读表, 不多花时间
- 判断不出原成员死活时保留长连接: 关闭不可撤销, 留着最坏是这几条还走旧出口, 用户可选 `all`
- "仍在走流量" 用两次读表的字节差: Mihomo 连接表没有逐连接速率, WebSocket 升级在表里也看不出, 年龄 + 流量覆盖 WebSocket / 长 QUIC / 推流
- 旧 `closeOnSwitch: true` 读作 smart 而不是 all: 绝大多数文档里的 true 是默认值而非选择, 新默认应一并生效
- url-test / fallback 的变化靠一个 goroutine 轮询而不是挂在事件流上: 事件流只在有前端打开时才读, 而 Mihomo 自动换节点不触发组变更信号

## Alternatives considered

- **什么都不做, 保持 #257: 只有客户端用户选择关。** 最强理由: 已上线, 行为可预期。否决: issue 列出的其余五条路径仍把连接留在死节点上
- **复用现有: 每条路径各自调原来的 `CloseConnectionsVia`。** 最强理由: 改动最小。否决: 五处各自读当前成员, 各自判断模式与时限, 长连接策略要写五遍
- **复用事件流 (`groupsFeed`) 检测自动组变化。** 最强理由: 不加 goroutine。否决: 没有前端连接时不读, 且自动换节点不移动 generation, 帧不会刷新
- **smart 用连接表里累计字节 / 年龄估速率, 不读第二次表。** 最强理由: 只读一次。否决: 一条早先传过大文件现已空闲的连接会被当成活跃长连接
- **按 issue 草案的 `affected` / `group` / `off` 命名。** 最强理由: 与 issue 文字一致。否决: 机主任务要求 `all` / `smart` / `off`, 且 `group` (按组名全关) 已被 #257 判为过宽

## Consequences

- smart 模式下有长连接候选的切换最多多 1.5 秒健康检查 + 1 秒采样, 仍在 5 秒总时限内; 住宅轮换响应随之变长
- 守护进程常驻多一个 30 秒轮询 (按组小请求), 应用后多一次 `/proxies` 整表与一次连接表读取
- 被保留的长连接继续走旧出口, 直到程序自己断开; 需要立刻切走时用 `all` 或 关闭全部
- 服务器形态没有设置入口, 固定 smart

## Testing

- `go test ./internal/switchclose` (模式, 健康未知, 同成员, 读表失败, 孤儿, 兼容, `Selecting`, `Watcher` 轮询 / 限额 / 清理 / 停止)
- `go test ./internal/dataplane/mihomo -run 'SwitchController|DestinationPort|AutoGroupNows|MemberAlive|AppliedHook'`
- `go test ./internal/clientprofile -run 'SelectGroup|Restored|SwitchClose|AutoPick'`
- `go test ./internal/api -run 'ServerGroupSelection|ClientSwitchCloseMode|ClientCloseOnSwitch'`, `go test ./internal/residential -run RotationCloses`

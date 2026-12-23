# Agent Note: 新版客户端接管界面, 后台不动; 预期的重启是软断线; 按版本与能力协商

Status: implemented

Decision-ID: client-handover

## Code

- `client/qt/src/core/backend.cpp`
- `client/qt/src/daemon/launch_plan.cpp`
- `internal/api/system_info.go`
- `cmd/hx-pxyd/schema_info.go`

## Problem

#109, #111 (#107 无损更新 2 的子项)。#108 之后 hx-pxyd 重启本身已经很快, 但客户端一侧的过渡仍然生硬:

- 启动新 AppImage 只会把旧窗口拉到前台 (单实例协议 v1 只会说 "show"), 要换版本只能托盘「退出」再开, 而「退出」会把
  系统代理与 TUN 存成关, 停掉 Mihomo, 断开全部连接。
- 自更新重启不带参数 (`--hidden` 丢了), 页面回到概览, 窗口位置与正在管理的远程服务器也丢了。
- 自更新后 `UseBundled` 换了 bundle 就重启守护进程, 却不等它就绪就发 `ready`, 第一条事件流落在重启间隙。
- Backend 把任何断流都当作断线: 状态, 曲线, 连接表清空, 红色「未连接」横幅, 退避 0.5 s 起翻倍到 10 s;
  hx-pxyd 已经会在退出前发 `event: restarting`, 客户端没用上。
- 「启用 TUN 权限」无条件写停止标记重启数据面; 更新只换了 hx-pxyd 时, 只为给它补 CAP_NET_ADMIN 也会断全部连接。
- 版本: launcher 只比 sha, 跑一个更旧的 AppImage 会把守护进程降级, 降级后库比程序新, 进入只读模式, 客户端毫无提示;
  `system/info` 只有粗粒度的 features (连 `forwards` 都没有), 页面靠 404 才知道守护进程太旧; 客户端从不显示守护进程版本。

## Decision

- 单实例协议 v2 (`client/qt/src/app/instance_protocol.h`): 新实例发一行 hello `{proto:2, version, build, pid,
  replace}`, build 是可执行文件的「大小-修改时间」。旧实例 (v2) 对不同 build 且不更旧 (或 `--replace`) 的新实例:
  先把界面状态写进 `$XDG_RUNTIME_DIR/hx-pxy-handover.json`, 回复 `handover`, 关闭 socket, 然后只 `quit()`,
  不走 `quitAll`, 所以守护进程, 系统代理与 TUN 一概不动; 相同 build 或更旧的回复 `show` 并拉起窗口。
  500 ms 内没有回复的是 v1 实例: 新实例用 SO_PEERCRED 拿到对端 pid, 核对 `/proc/<pid>/exe` 是 hx-pxy-client,
  发 SIGTERM (v1 没有处理器, 不跑「退出」), 等它消失后再监听。新实例等旧进程退出 (5 s 上限) 再继续, 托盘只有一个。
- 交接文件 (`handover_state.h`): page, hidden, geometry, remoteTarget, fromVersion, 写入时间; 只读一次, 超过
  2 分钟作废, 权限 0600。自更新重启同样写它, 并把原参数去掉 `--page` 后带给新进程。用户主动启动而接管时照常显示窗口。
- 启动时 `UseBundled` 且 `launchBlocking` 真的重启了守护进程, 先 `waitHealthy` 再 `ready`。
- 软断线: EventStream 看到 `restarting` 事件 (或 Backend::expectRestart) 后, 接下来 20 次重连固定 250 ms, 用完
  才回到指数退避。Backend 在 restarting 期间断流不清状态, 曲线与连接表, 页面整体置灰, 横幅换成信息色的
  「后台正在重启…」; 重新连上即恢复, 8 s 仍未连上则当作普通断线清空。launcher 自己重启守护进程 (启用 TUN 权限)
  前发 `restartExpected`, launcher 仍在寻找或启动守护进程时同样显示信息横幅而不是「未连接」。
- 启用 TUN 权限读 `bin/mihomo` 的 `security.capability`: Mihomo 已有 CAP_NET_ADMIN 时只 `setcap` hx-pxyd, 只
  重启 hx-pxyd (不写停止标记, Mihomo PID 不变); 否则照旧两个文件一起授权并让 Mihomo 重新 exec。

- `system/info` 增加 `api_level` (当前 2, 没有字段的按 1), `capabilities` (`client.restart-event`, 有客户端层时
  `handover`, 再有端口映射时 `client.forwards`), `schema {version, supported}` (`version` 取迁移之后与库自身的较大者;
  `compat_from` 在 store 跟踪 expand/contract 之前省略), features 补上 `forwards`。
- `launch_plan.replaceRule`: 守护进程报 schema_newer 永不替换; 两边都是发布版本号且运行中的更新时不替换 (不降级);
  其余 (bundle 更新, 同版本不同 build 即开发构建, 未知版本如 `dev`) 照旧按内容 sha 决定。`Plan.keepDaemon` 时 launcher
  不复制, 不重启, 之后的「启动并重试」与 TUN 授权也只启动现有副本, 不覆盖。
- Backend 每次连上读 `/api/v1/system/info`: 设置页显示守护进程版本; `schema_newer` 时全局只读横幅; 守护进程是更新的发布
  版本时提示「后台是更新的 vX」。

## Alternatives considered

- **什么都不做, 继续「先退出再启动」。** 最强理由: 零改动, 行为最可预测。否决: 退出把代理与 TUN 存成关并断开全部
  连接, 这正是 issue 要去掉的。
- **复用现有的 "show" 消息, 新实例直接 SIGTERM 旧实例。** 最强理由: 不用改协议, v1 兼容路径本来就要这样做。否决为
  主路径: 旧实例来不及保存页面与窗口, 而且分不清「同一版本再点一次」与「换了版本」, 会把同版本的窗口也换掉。
- **旧实例 execv 新二进制 (PID 与托盘 ID 不变)。** 最强理由: 托盘不闪。否决: AppImage 每次挂载点不同, exec 前要
  先卸载 FUSE; 界面状态照样要序列化, 收益只是少闪一下托盘。
- **严格锁步: 客户端与守护进程版本不同就拒绝连接。** 最强理由: 永远不会错位。否决: 外部实例与远程服务器天然会错位,
  而守护进程比客户端新时它本来就兼容旧客户端的 API。
- **复用 features 表达细粒度能力。** 最强理由: 少一个字段。否决: features 是服务族, 前端据此显示页面; 把「会发 restarting」
  这类行为塞进去会让旧前端误显示页面。
- **软断线时保持 connected=true。** 最强理由: 页面一点都不变。否决: 写操作会在重启间隙发出并失败; connected=false
  加保留数值, 页面置灰, 用户看得到「正在切换」而不是错误。

## Consequences

一个忙到 500 ms 都回不了 hello 的 v2 实例会被当成 v1 用 SIGTERM 替换: 界面状态丢失, 后台不受影响。build 只看
大小与修改时间, 同一文件复制后修改时间变了会被当作不同 build (接管, 无害)。旧实例 5 s 内没退出时新实例照样继续,
短暂会有两个托盘图标。

停着的守护进程副本无法知道版本 (hx-pxyd 没有 `--version`), 所以守护进程没在跑时, 更旧的 AppImage 仍会用自带的
副本覆盖它; 只有运行中的守护进程受 replaceRule 保护。`api_level` 要随前端必须感知的 API 增改手动加一。

# Agent Note: 无损更新: hx-pxyd 重启接管在跑的 Mihomo, 换二进制先排空

Status: implemented

Decision-ID: lossless-update-adopt-dataplane

## Code

- `internal/dataplane/mihomo/adopt.go`
- `cmd/hx-pxyd/main.go`
- `internal/config/config.go`
- `client/qt/src/daemon/launch_plan.cpp`

## Problem

#61 (无损更新, 2026-12-20): 0.3.8 到 0.3.11 每次更新都断网 15 到 30 秒。Mihomo 是 hx-pxyd 的普通子进程:

- `startLocked` 把 stdout/stderr 接到 Go 的轮转写入器上, 也就是一根管道; hx-pxyd 一退, Mihomo 下一行日志就
  SIGPIPE 退出。`Close` 也主动 SIGTERM 它。
- Qt 写的 systemd --user 单元没有 `KillMode`, 默认 control-group: `systemctl --user restart` 连 Mihomo 一起杀。
  AppImage 换了 hx-pxyd 就 restart, 所以每次客户端更新都拆 TUN, 断全部连接。
- run.sh 的 Ctrl+C 杀整个进程组, Mihomo 在组里。
- hx-pxyd 被 `kill -9` 后留下的 Mihomo 占着端口, 下次启动的端口预检失败 (#51 R19)。

#51 R14 (控制面出事带走数据面) 与 R19 (守护进程兜底) 是同一个问题。

## Decision

数据面比控制面活得久: hx-pxyd 退出时默认不碰 Mihomo, 下一个 hx-pxyd 接管它, 首次 Apply 走热重载。

- 进程: `process{pid, origin, done, stopWatch}`, origin 是 `ownedChild` (本 Manager 拉起, `cmd.Wait` 喂 done) 或
  `adopted` (上一个 hx-pxyd 拉起, pidfd 观察者喂 done, 观察者归 Manager, `Close` / 停止时结束)。信号一律
  `syscall.Kill(pid, …)`。`process.go`。
- 拉起: `Setsid` 独立会话; stdout/stderr 是 `O_APPEND` 打开的 `mihomo.log` 文件, 不是管道。日志轮转改为 hx-pxyd
  做的 copytruncate (尾部 maxBytes 拷到 `.1`, 原文件截断, Mihomo 的 O_APPEND 描述符接着从头写), 在 Apply,
  看护每个 tick 与拉起时检查, 保留 `WithLogRotation(maxBytes, backups)` 与 24 小时年龄轮转。`logwriter.go`。
- 记录: 拉起后原子写 `<runtimeDir>/mihomo.pid` = `{pid, start_time (/proc/<pid>/stat 第 22 字段), binary (解析
  符号链接的绝对路径), version (mihomo -v), config (active.yaml 绝对路径)}`; 有意停止时删除。
- 接管 (`NewManager` 末尾, `adopt.go adoptRunning`): 记录里的 pid 活着, start_time 相同, `/proc/<pid>/exe` 就是
  记录的 binary, 控制 socket 的 `GET /version` 应答, 才接管: `status.adopted=true`, PID 与 running 立即可见。
  端口预检把接管进程的端口 (从 active.yaml 读) 当作自己的。记录无效就删掉照旧。没有记录时 (旧版本被 kill -9),
  只接管命令行正好是 `-d <runtimeDir> -f <active.yaml>` 且 socket 应答的 mihomo, 并补写记录。
- 退出: `Close` 默认 detach (停看护与观察者, Mihomo 与记录留下)。只有停止标记 `dataplane.stop-on-exit` 存在时才
  停 Mihomo, 再删标记与记录。cmd/hx-pxyd 把标记放在数据目录 (`--data-dir`, Qt 的 `Plan.dataDir`), 默认在
  runtimeDir; 启动时删掉旧标记 (它只对写它时在跑的那个 hx-pxyd 有效)。Qt 托盘「退出 (还原代理)」与「启用 TUN
  权限」先写标记 (后者要 Mihomo 重新 exec 才拿到 setcap 的能力); run.sh `--stop-dataplane` 同理。
- 换二进制: 接管时记录的 binary / version 与本 hx-pxyd 解析出的不同, 或 exe 显示 `(deleted)` (文件被 rename
  替换), 就记 `pending_restart: "binary_updated"`。看护每个 tick 读 `GET /connections`, 为 0 或超过
  `--mihomo-drain-timeout` / `HX_PXY_MIHOMO_DRAIN_TIMEOUT` (默认 10 分钟, 0 到 24h) 才停旧的, 走原有的拉起与就绪
  等待; 这次重启不计入熔断。`drain.go`。
- Qt 单元加 `KillMode=process`: restart / stop 只给 hx-pxyd 发信号。
- `/api/v1/dataplane/status` 只多两个字段: `adopted`, `pending_restart`。

## Alternatives considered

- **什么都不做, 更新时照旧重启整个栈。** 最强理由: 零代码, 更新本来就少, 断 15 到 30 秒用户能重连。否决: 用户
  明确要求任何更新都不断线 (#61), 而且 kill -9 后的孤儿 Mihomo 让下次启动的预检直接失败 (R19), 现状连恢复都不稳。
- **复用现有的 `--mihomo-external` (systemd 管 Mihomo, 控制面只热重载)。** 最强理由: 服务端已经有这条路径, 数据面
  寿命天然与控制面无关。否决: 桌面要第二个用户单元, Qt 要管两个单元的写入与升级顺序, run.sh 没有 systemd;
  external 模式下控制面也不看护进程 (`superviseOnce` 直接返回), 失去 #48/#49 的自愈。接管只多一个记录文件。
- **新 Mihomo 先起, 交接监听 fd (SCM_RIGHTS) 或 SO_REUSEPORT 双开, 再交接 TUN (#61 原设想)。** 最强理由: 换数据面
  二进制也不断已有连接。否决: Mihomo 不支持从外部接收监听 fd, 也不设 SO_REUSEPORT, TUN 由它自己建删; 要做就得
  改 Mihomo 或自己写数据转发, AGENTS.md §1 禁止后者。排空再换是在上游不改时能做到的诚实版本: 换二进制时,
  排空超时后仍开着的连接会断, TUN 会重建。
- **`Pdeathsig = SIGTERM` (#51 R19 的修法)。** 最强理由: 一行代码, 孤儿进程不再占端口。否决: 与目标相反, hx-pxyd
  一重启数据面就死; 接管同样解决了孤儿占端口。
- **只用 pid 文件, 不比对 start_time 与 exe。** 最强理由: 更简单。否决: pid 会复用, 接管一个无关进程后 SIGTERM
  会杀错进程。
- **轮询 `kill(pid, 0)` 观察接管进程。** 最强理由: 不依赖 Linux 5.3 的 pidfd。否决: 僵尸进程 (父进程还没回收) 对
  `kill(pid, 0)` 仍然成功, 会把已退出的 Mihomo 当成在跑; pidfd 在退出瞬间可读。

## Consequences

- hx-pxyd 重启 (AppImage 更新, `systemctl --user restart`, run.sh 重跑, 崩溃, kill -9) 不再断连接也不重建 TUN;
  测试: `internal/dataplane/mihomo/adopt_test.go` 用真 Mihomo 经 mixed 端口保持一条 CONNECT 隧道跨两个 Manager。
- 改规则, 订阅, 监听继续走 `PUT /configs?force=true`, 已建立的连接留在原进程 (`TestHotReloadKeepsEstablishedConnections`)。
- 仍会断的: Mihomo 二进制换版本且排空超时后仍有连接; 换 Mihomo 必然重建 TUN; 托盘「退出」; 「启用 TUN 权限」那一次。
- 接管只在 Linux 上可用 (`/proc`, pidfd); 其他平台 `adopt_other.go` 一律不接管, 行为同旧版但 Mihomo 仍活过 hx-pxyd。
- run.sh 的 Ctrl+C 默认留下 Mihomo; 开发机上要连 Mihomo 一起停用 `--stop-dataplane`。
- 活动日志在两次检查之间可能超过 maxBytes; 拷贝与截断之间写入的几行会丢; 备份仍不超过 maxBytes。

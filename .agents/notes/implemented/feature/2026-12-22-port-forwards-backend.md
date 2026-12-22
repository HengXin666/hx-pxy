# Agent Note: 端口映射后端 (#100): 守护进程托管 ssh -N -L, 存 SQLite, 可接管 systemd 用户单元

Status: implemented

Decision-ID: port-forwards-backend

## Code

- `internal/portforward/service.go`
- `internal/api/client_forwards.go`
- `internal/store/forwards.go`

## Problem

#100 (属 #98): 机主把开发机端口映射到本机靠手写的 systemd 用户单元 (`ssh -N -L ...`), hx-pxy 客户端看不见也管不了: 断了不知道,
端口是多少要翻单元文件。要让端口映射成为守护进程的一项能力, 有状态, 有 API, 并能把已有的单元收过来。

## Implementation

- 存储: 迁移 `port_forwards` 表 (`internal/store/forwards.go` 的 CRUD), 期望状态 (名称, 本机地址, 远端地址, SSH 目标, 是否启用, 接管自哪个单元) 是事实来源
- `internal/portforward`: `Service` 做校验与写入 (同一把锁串行, 写后 `Supervisor.Sync`); `Supervisor` 每条启用的映射一个属主 goroutine 跑
  OpenSSH (`BatchMode`, 读用户的 `~/.ssh/config` 与 ssh-agent, 只监听本机环回地址), 退出后按 1 秒起翻倍到 60 秒退避重启;
  状态 running / starting / failed, 带 ssh stderr 最后一行与本机端口探活; 映射数有上限 (`ErrTooMany`)
- 活过守护进程重启 (#61 的"任何更新都不断线"): 有状态目录 (`WithStateDirectory`, cmd/hx-pxyd 用 `<数据目录>/forwards`) 时
  ssh 以 `Setsid` 起在独立会话, 不设 `Pdeathsig`, stderr 写 `<id>.log` (文件不是管道, 守护进程退了 ssh 照写; 失败原因读文件尾部最后一行),
  原子写 `<id>.pid` = `{id, pid, start_time (/proc/<pid>/stat 第 22 字段), command, args}` (`detach.go`)。runner 每次拉起前先看记录:
  pid 活着, start_time 相同, `/proc/<pid>/cmdline` 正好是记录的命令行, 才算我们的 ssh; 记录的命令行与现在要起的相同就接管 (pidfd 观察退出,
  pidfd 发信号, 不再起第二个), 不同 (守护进程停着时改了映射) 就停旧的再起新的; 不是我们的 ssh 就丢记录, 绝不发信号。
  Run 结束 (守护进程退出) 时 detach: 停观察者, ssh 与记录留下; 停止标记 `dataplane.stop-on-exit` (托盘「退出」写) 在时改为停掉。
  停用, 删除, 改命令行, 重启是有意停止: SIGTERM, 5 秒后 SIGKILL, 删记录与日志; 同一映射的新 runner 等旧 runner 停完再起, 不抢端口与记录。
  首次 Sync 后清扫一次: 不在期望集合里的记录 (守护进程停着时被停用或删除), 是我们的 ssh 就 SIGTERM, 文件删掉。非 Linux 不接管, 照旧随守护进程退出
- 接管: `ScanSystemd` 解析 `~/.config/systemd/user/*.service` 里 ExecStart 的 `ssh -N -L`; 一键接管按 停旧单元 → 起新映射 → 确认 running →
  disable 旧单元 的顺序做, 任何一步失败就停掉新的并重新启用旧单元; 不删单元文件; 可交还 (重新启用单元并删除映射)
- API: `/api/v1/client/forwards` 列表, 增, 改, 删, 重启, 扫描, 接管, 交还 (`docs/CLIENT_API.md` §3.8); 写走客户端全局 revision (If-Match);
  变化经 SSE `forwards` topic 推送

## Decision

- 数据面仍是 OpenSSH, hx-pxyd 只看护进程, 不进转发路径 (AGENTS.md §1, §8)
- 接管而不是删除: 旧单元只 disable 不删文件, 机主随时能交还或自己恢复

## Alternatives considered

- **什么都不做, 继续用手写的 systemd 单元。** 最强理由: 已经在跑, systemd 自己会重启, 零代码。否决: 客户端里看不见状态和失败原因,
  #100 要的正是在桌面上看见并管理
- **由 hx-pxyd 生成并管理 systemd 用户单元 (复用 systemd 的看护)。** 最强理由: 重启与日志交给 systemd, 守护进程退出不影响映射。否决:
  没有 systemd 的环境 (脱离模式) 不可用, 状态要再从 systemctl 回读, 失败原因 (ssh 最后一行) 拿不到; 后续若要映射活过守护进程重启, 再按
  #61 接管 Mihomo 的做法给 ssh 加接管 (已做, 见 Implementation)
- **ssh 照旧随守护进程退出 (Pdeathsig), 新守护进程起来再拉起。** 最强理由: 没有记录文件与 pid 复用的风险, 守护进程退出不留进程。否决:
  每次更新映射断数秒, 正在用的连接全断, 违背 #61 的"任何更新都不断线"
- **复用 mihomo 包的接管辅助函数。** 最强理由: /proc 读取与 pidfd 观察者已经写好测好。否决: 它们是 mihomo 包私有的, 带 Mihomo 专属判据
  (二进制, 控制 socket, 排空); 抽成公共包要动 #61 的代码与 note, 这里只需几十行的本包等价物 (`process_linux.go`)
- **在 Go 里自己实现 SSH 端口转发 (golang.org/x/crypto/ssh)。** 最强理由: 不依赖外部 ssh, 状态更细。否决: 要重做 `~/.ssh/config`,
  agent, known_hosts, ProxyJump 的全部语义, 且控制面会进入数据路径

## Consequences

- hx-pxyd 重启, 更新, 崩溃 (含 kill -9) 都不断映射: ssh 不随守护进程退出, 新守护进程接管它; `restarts` 与 `since` 从接管时重新计
- 守护进程停着时 ssh 无人看护: 它自己退了要等下一个守护进程才重起; 托盘退出以外的方式退出守护进程后不再启动, ssh 会一直跑 (与原来的 systemd 单元相同)
- 拉起到写记录之间崩溃, 或记录写失败, 留下的 ssh 无人认领, 占着端口让新 ssh 退避重试; 与 Mihomo 不同, 这里不扫 /proc 补认 (ssh 命令行不含 hx-pxy 自己的路径, 认错代价是杀用户自己的 ssh)
- 日志在每次拉起时截断, 一个 ssh 生命期内不轮转 (`-N` 不带 `-v` 时 ssh 几乎不写 stderr)
- 接管需要单元能被完全复现 (只含一个 `-L`, 无 `-R`/`-D`), 否则扫描结果标 `supported: false`

## Testing

- `go test ./internal/portforward/ ./internal/store/ ./internal/api/ ./cmd/...`: 假 ssh 脚本测重启退避与状态, ExecStart 解析与接管回滚, REST + If-Match + 事件
- `internal/portforward/detach_test.go`: 重启 supervisor / service 后同一 pid 仍在跑且本机端口可连; 停用后进程与记录都没了; 守护进程停着时停用的被清扫;
  停着时改了命令行换新 pid; 死 pid 与复用 pid 的记录被丢弃且不误杀; 停止标记让 ssh 随守护进程退出; 失败原因从日志文件读

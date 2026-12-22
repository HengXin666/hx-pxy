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
  #61 接管 Mihomo 的做法给 ssh 加接管
- **在 Go 里自己实现 SSH 端口转发 (golang.org/x/crypto/ssh)。** 最强理由: 不依赖外部 ssh, 状态更细。否决: 要重做 `~/.ssh/config`,
  agent, known_hosts, ProxyJump 的全部语义, 且控制面会进入数据路径

## Consequences

- ssh 子进程设了 `Pdeathsig`, hx-pxyd 退出 (含更新重启) 时映射会断开数秒, 新守护进程起来后按期望状态重新拉起; 这与 #61 的无损更新原则不一致, 是已知后续项
- 接管需要单元能被完全复现 (只含一个 `-L`, 无 `-R`/`-D`), 否则扫描结果标 `supported: false`

## Testing

- `go test ./internal/portforward/ ./internal/store/ ./internal/api/ ./cmd/...`: 假 ssh 脚本测重启退避与状态, ExecStart 解析与接管回滚, REST + If-Match + 事件

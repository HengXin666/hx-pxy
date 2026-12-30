# Agent Note: 一键修复环境, 预览后带备份清理 hx-pxy 自己的代理残留, 可撤销

Status: implemented

Decision-ID: env-repair

## Code

- `internal/envrepair/detect.go`
- `internal/sysproxy/local.go`
- `internal/api/client_envfix.go`
- `cmd/hx-pxyd/envfix.go`

## Problem

切换代理客户端, 崩溃, SIGKILL 或断电之后, 机器上常留下残局: 桌面系统代理和 `environment.d` 变量指向没人听的端口,
指向空表的 ip rule, 陈旧的 Mihomo。现在只能手工 `ip rule del`, 改 kioslaverc, 找进程 (#163)。
机主 2026-12-29 定: hx-pxy 要和 Clash Verge 并存, Clash 的东西一样都不能动。

## Implementation

- `internal/envrepair/model.go` Action, Privilege, Step, Facts
- `internal/envrepair/detect.go` 检测器表, 纯函数 PlanFacts
- `internal/envrepair/repair.go` Repairer: Plan, Apply (重新检测, 先写备份再改), Undo (逆序), Backups
- `internal/envrepair/system_linux.go`, `netlink_linux.go`, `proc_linux.go` 真实适配器
- `internal/sysproxy/local.go` 桌面代理键的读写与本机端口判断; 系统代理按后端 (KDE, GSettings) 检测与修复见 proxy-stale-check (#182)
- `internal/api/client_envfix.go` `/client/envfix`; `cmd/hx-pxyd/envfix.go` 接线与 `hx-pxyd envfix`
- `client/qt/src/core/env_fix.cpp` 设置 · 网络「修复环境」: 预览, 只勾可执行项, 只发勾选的 id, 结果, 备份与撤销; 界面 `client/qt/qml/EnvFixDialog.qml`
- `docs/CLIENT.md` §17, `docs/CLIENT_API.md` §3.9

- #190: 新增只报告的 `git_proxy` 检测器 (`git_proxy.go`), 由 `ProxyFacts` 读 `~/.gitconfig` 与 `$XDG_CONFIG_HOME/git/config`, 见 quick-triage

## Decision

- 规划是 Facts 上的纯函数, 检测器是一张表; Apply 重新读 Facts 再规划, 只执行请求里仍存在的 id, 预览之后出现的东西不会被顺手改
- 只有 hx-pxy 的东西可执行: 端口是 hx-pxy 的 (配置或实际端口, 历史默认, 自己写的环境文件, 见 proxy-stale-check), ip rule 在 9100-9110 (表 2468 为空) 或 8990 协议 161 且自己的 TUN 不在,
  Mihomo 的 `-d` 是本数据目录且同一 uid 且不是托管或排空中的 pid; Clash 的 9000/2022, Verge 的端口, 进程, 自启项只报告
- 权限分 user / net_admin / root / report; net_admin 用已有的 CAP_NET_ADMIN 进程内 netlink, root 只给手动命令, 不新增 sudo / pkexec
- ip rule 按 dump 出来的原始 rtnetlink 负载删除, 撤销时原样 RTM_NEWRULE 加回, 不用自己重建规则字段
- 每项改动前把原值 (文件内容, 桌面代理键, 规则负载) 写进备份清单并 fsync, 中途崩溃也能撤销; 改动失败从清单里去掉
- 结束进程按 pid 加 start_time 认, 防 pid 复用; 不能撤销, 预览里标 `undoable: false`
- Qt 界面不自己判断能不能执行: 开关只给 `privilege` 为 user / net_admin 的项, root 与 report 灰显并给可复制的手动命令; 默认只勾可撤销的可执行项, 结束进程要自己勾

## Alternatives considered

- **什么都不做, 继续手工清理。** 最强理由: 零风险。否决: 每次切换都要人查 ip rule 和 kioslaverc, #163 就是为此开的
- **复用 sysproxy.Disable 与 Verge 接管里的逻辑。** 最强理由: 已有代码。否决: Disable 只撤自己写的恢复记录, 接管会停 Verge, 正违反并存的决定; 只复用了 sysproxy 的键读写与本机判断
- **用 `ip rule` / `pkexec` 执行。** 最强理由: 实现简单。否决: 新增提权流程, 机主红线禁止; netlink 在进程内用已有能力
- **连 Clash 的残留一起清 (表为空且没有 TUN)。** 最强理由: 残局更干净。否决: 机主要求并存时不动 Clash 的任何东西, 只报告
- **与 mihomo 包共用 netlink 代码。** 最强理由: 少一份重复。否决: 需要先把 mihomo 的 rule 读写抽成公共包, 超出本次范围, 记为后续

## Consequences

- netlink 收发在 `internal/envrepair` 与 `internal/dataplane/mihomo` 各有一份, 以后抽公共包时一起迁
- nft 残表与无主 TUN 设备暂不检测 (读 nft 要 root), 留后续
- 备份留在数据目录 `envfix/`, 不自动清理

## Testing

`go test ./internal/envrepair ./internal/sysproxy ./internal/api -run EnvRepair ./cmd/hx-pxyd -run EnvFix`: 假系统适配器与临时 /proc, 不碰真实系统代理, ip rule 和文件。Qt: `ctest -R env_fix` (QTcpServer 假守护进程)

# Agent Note: 客户端形态取代本机 Clash, 一台机器只有一个 TUN

Status: proposed

Decision-ID: client-profile

## Problem

本机同时运行 Clash Verge 与 hx-pxy 受管 Mihomo, 两者都想接管路由, 上游拨号互相被对方 TUN 捕获形成回环;
日常切节点, 给服务配出口, 远程改服务器分散在 Verge, Web 控制台和 SSH 三处。

## Proposal

- 同一个 hx-pxyd 增加 `client` profile (桌面, 用户服务, 只听本机), 与现有 `server` profile 共用领域模型与数据面编译
- 客户端形态下 hx-pxy 的受管 Mihomo 是本机唯一 TUN, Clash Verge 退役; 启动时发现外来 TUN 就拒绝开自己的 TUN 并提示
- 控制面外连打 `SO_MARK`, 策略路由不让它进 TUN, 作为第二道保险
- Web 控制台 (React + HX-UI) 与 Qt6 客户端都只是 hx-pxyd 的前端, 经状态版本号 + SSE 同步
- 完整规划与分期见 `docs/CLIENT.md`

## Alternatives considered

- **什么都不做, 保留 Verge 与出口跟随 (#10)。** 最强理由: 已经止血, 不用新写客户端。
  否决: 两个 TUN 共存是回环的根因, 出口跟随只覆盖已知的几种宿主机变化, 开机顺序与 Verge 升级仍会复发
- **给 Verge 写规则排除 hx-pxy 进程。** 最强理由: 改动最小。
  否决: 依赖 Verge 的进程匹配与配置覆盖, Verge 升级或换订阅就会丢; 也解决不了界面分散
- **另起一个独立客户端仓库。** 最强理由: 服务端与客户端发布节奏可以分开。
  否决: 订阅, 规则, 入口与数据面编译会分叉成两份, 正是刚收口的问题

## Risks

- 特权助手是新的攻击面: 只接受固定几条命令, 校验调用方 UID
- GNOME 默认没有托盘, 速率显示退到 tooltip
- 迁移期 Verge 与 hx-pxy 不能同时开 TUN, 切换要一次完成

## Consequences

- 需要极小的特权助手管理 TUN 与 ip rule, 守护进程本身不提权
- Web 控制台按 P2 从 shadcn/ui 迁到 HX-UI

## Acceptance criteria

- 本机只剩一个 TUN, 关掉 Verge 后浏览器与其他服务全部经 hx-pxy 出网, 无回环
- 重启或断网后系统代理与路由自动恢复
- Web 控制台与 Qt6 客户端同时打开, 任一端切节点另一端 1 秒内更新
- 其余按 `docs/CLIENT.md` §8 各期完成标准

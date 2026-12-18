# Agent Note: hx-pxy 是唯一源码仓库, 消费方用子模块自动跟随

Status: implemented

Decision-ID: single-source-submodule-sync

## Problem

hx-pxy 曾有三份源码: 本仓库, HX-BCP 的 `packages/proxy` (git subtree 副本, 在副本里单独加过功能),
HX-Jungle 的 `toolbox/hx-pxy` (子模块)。修复要手工 subtree 拉取, 两边经常只更新了一边, 已经分叉过一次。

## Code

- `.github/workflows/notify-consumers.yml`

## Decision

- 所有代码改动只进 hx-pxy; HX-BCP 的 `packages/proxy` 与 HX-Jungle 的 `toolbox/hx-pxy` 都是指向本仓库 main 的 git 子模块, 不在那里改代码
- main 每次更新后, `notify-consumers` 用 `HX_SYNC_TOKEN` (能写两个仓库的 fine-grained PAT) 向两边发 `repository_dispatch` (`hx-pxy-updated`)
- 两边的 `bump-hx-pxy` 工作流收到事件, 或定时 (HX-BCP 每 30 分钟, 私有的 HX-Jungle 每 6 小时), 执行 `git submodule update --remote` 并把新指针提交到 main; 没配令牌时只是晚到 (最多 30 分钟或 6 小时)
- 发版只走本仓库的 `v*` tag, `install.sh` 一直从本仓库 Releases 下载

## Alternatives considered

- **什么都不做, 继续 git subtree 手工拉取。** 最强理由: 消费方仓库自包含, 克隆不用 `--recursive`。
  否决: 拉取靠人记得, 已经发生过一边修了另一边没修, 副本里还长出了上游没有的功能
- **Go module 依赖代替子模块。** 最强理由: Go 生态的标准做法, 版本语义清楚。
  否决: HX-BCP 消费的是整个程序 (含 web 前端, 脚本, 发版包), 不是一个 Go 库, 子模块才能原样带上
- **只用 Dependabot 的 gitsubmodule 更新。** 最强理由: 不用令牌, 不用写工作流。
  否决: 最快每天一次, 而且每次开 PR 要手动合, 达不到"像引用一样同时更新"
- **消费方工作流只靠定时, 不发事件。** 最强理由: 不需要跨仓库令牌。
  否决: 保留为兜底; 有令牌时事件让更新在一两分钟内到达

## Consequences

- 消费方克隆后要 `git submodule update --init`; 它们的 CI checkout 需要 `submodules: true`
- 机器人直接推送的指针提交用 GITHUB_TOKEN, 不会再触发消费方自己的 CI; 代码已在本仓库 CI 测过
- 在消费方的子模块目录里改代码会在下一次自动更新时被丢弃, 必须回到本仓库提 PR

## Testing

工作流本身由 actionlint 校验; 端到端在首次合入 main 后看两边是否出现 `chore(proxy): bump hx-pxy` 提交。

# 唯一源码仓库与消费方子模块同步

hx-pxy 是唯一源码仓库, HX-BCP 的 `packages/proxy` 与 HX-Jungle 的 `toolbox/hx-pxy` 用 git 子模块跟随它, 由本仓库的 [`sync-consumers`](../.github/workflows/sync-consumers.yml) 工作流在 main 变化时主动推送指针。决策日期 2026-12-19, 状态: 已实现

## 问题

hx-pxy 曾有三份源码: 本仓库, HX-BCP 的 `packages/proxy` (git subtree 副本, 在副本里单独加过功能), HX-Jungle 的 `toolbox/hx-pxy` (子模块). 修复要手工 subtree 拉取, 两边经常只更新了一边, 已经分叉过一次

## 决策

- 所有代码改动只进 hx-pxy; HX-BCP 的 `packages/proxy` 与 HX-Jungle 的 `toolbox/hx-pxy` 都是指向本仓库的 git 子模块, 不在那里改代码
- 只有本仓库 main 有新提交时才同步: `sync-consumers` 用每个消费方各自的可写 deploy key (私钥存为本仓库 secret `HX_SYNC_KEY_BCP` 与 `HX_SYNC_KEY_JUNGLE`) 检出两个消费方, 用 `git update-index --cacheinfo` 把子模块指针直接覆盖成本次提交并推到它们的默认分支
- 消费方不跑任何同步工作流, 也没有定时任务; 指针已是本次提交时什么都不做
- 发版只走本仓库的 `v*` tag, `install.sh` 一直从本仓库 Releases 下载

## 备选方案

- **什么都不做, 继续 git subtree 手工拉取.** 最强理由: 消费方仓库自包含, 克隆不用带子模块. 否决: 拉取靠人记得, 已经发生过一边修了另一边没修, 副本里还长出了上游没有的功能
- **Go module 依赖代替子模块.** 最强理由: Go 生态的标准做法, 版本语义清楚. 否决: HX-BCP 消费的是整个程序 (含 web 前端, 脚本, 发版包), 不是一个 Go 库, 子模块才能原样带上
- **消费方各自跑 bump 工作流, 本仓库只发 repository_dispatch 加定时兜底.** 最强理由: 令牌只需触发事件. 否决: 三个仓库各一份工作流, 定时任务在没有变化时也耗 Actions 分钟; 同步本来就该由源头在 main 变化时主动推
- **只用 Dependabot 的 gitsubmodule 更新.** 最强理由: 不用令牌. 否决: 最快每天一次, 每次开 PR 要手动合
- **一个 fine-grained PAT 写两个仓库.** 最强理由: 一个 secret. 否决: PAT 绑在个人账号上, 会过期, 创建只能走网页; deploy key 用 gh 就能建, 权限只到单个仓库

## 后果

- 消费方克隆后要 `git submodule update --init`; 它们的 CI checkout 需要 `submodules: true`
- 机器人用 deploy key 推送的指针提交会触发消费方的 push CI
- 在消费方的子模块目录里改代码会在下一次同步时被覆盖, 必须回到本仓库提 PR
- deploy key 只能写它所在的那一个仓库, 不过期; 轮换时重新生成一对并更新对应 secret

## 验证

actionlint 校验工作流; 端到端以合入 main 后两边出现 `chore(proxy): bump hx-pxy to <sha>` 提交为准

## 为什么不是 Agent Note

工作流是 YAML, agent-notes 门禁只在 AST 语言的声明上建锚点, 这条决策没有可锚定的代码端, 所以记在 docs 里

# Agent Note: Agent Notes 升级到 v2 精确双链红线

Status: implemented

Decision-ID: agent-notes-v2

## Code

- `scripts/redlines/agent_notes.py`

## Problem

仓库停在 v1 配置: `.agents/notes.config.json` 用 `internal/**` 一类 glob, note 没有 `## Code` 与 `Decision-ID`, 源码里的 note 引用是散落在单行注释里的 `See ...`. `.github/workflows/agent-notes.yml` 调用的 `.agents/skills/hx-agent-notes/scripts/verify-all.ts` 已不存在, 所以每个 PR 和 main 上的 agent-notes 检查都失败, 失败也就不再说明任何事

用户原话: 「你那个东西升到最新就行了, 那个什么什么 CI 的乱七八糟的」

## Decision

- 从 HX-Home 复制 hx-agent-notes 2.3 到 `.agents/skills/hx-agent-notes`, 用它的安装器生成 `scripts/redlines/agent_notes.py`, 根 AGENTS.md 的标记块, `.agents/notes/AGENTS.md` 与三份工作流 (`agent-notes.yml`, `agent-notes-full.yml`, `agent-notes-report.yml`). 旧工作流里与 note 无关的消费契约门禁和能力目录门禁移到 `contracts.yml`, 原样保留
- guarded 用精确路径: `cmd`, `internal`, `scripts`, `web/src`, 根目录的 `install_test.go` (install.sh 是 shell, 改名接管与网卡枚举两条决策的 AST 端在这个测试里), 以及九个 Qt 源文件 `client/qt/src/core/backend.cpp`, `backend_groups.cpp`, `backend_latency.cpp`, `exit_ip.cpp`, `site_probe.cpp`, `client/qt/src/daemon/launch_plan.cpp`, `client/qt/src/models/brand_match.cpp`, `topology_model.cpp`, `traffic_history.cpp`
- `client/qt/src` 不整目录纳入: tree-sitter-cpp 不认识 Qt 的 `emit` 关键字与 `Q_OBJECT` 一类宏, 79 个文件里 41 个解析失败, 整目录纳入就是 41 条永久阻断. 只纳入能解析且承载客户端决策的 `.cpp`, 让这些决策仍有 AST 锚点
- `web/e2e` 与 `web/vite.config.ts` 不纳入: v1 本来就排除 `*.spec.*` / `*.test.*`, 构建配置不是决策锚点的位置
- 全部 active note 迁到 v2 格式: 每个直接父目录一个代表文件, 声明顶部多行块注释反向引用, 其余散落引用删除. 已无代码约束的记录 (61 组收敛一次性运维, linkup 渠道一次性配置, 已由客户端后端 note 实现的 client-profile 提案) 直接删除, 历史在 Git; 既有 `archived/` 只作历史数据保留, 不再新增

## Alternatives considered

- **什么都不做, 继续用 v1 配置并修好旧 workflow 的脚本路径.** 最强理由: 改动最小, 旧 note 一篇不用动. 否决: 2.3 的门禁只接受 v2 配置, 旧命令也都委托到 v2, 修路径只会把失败换成配置错误; v1 的 glob 和文本引用也正是 v2 要消除的漏洞
- **整目录纳入 `client/qt/src`.** 最强理由: 客户端所有源码都受门禁保护, 没有挑选. 否决: Qt 宏让四成文件 AST 解析失败, 除非改客户端代码风格, 门禁永远红
- **完全不纳入 Qt 源码.** 最强理由: 配置最短, 不会有人因为在这几个文件里写 `emit` 被门禁拦下. 否决: 八篇只约束客户端的决策会失去全部代码端, 只能删掉或留成永久错误
- **把 v2 检查设成 required check.** 最强理由: 违规无法合入. 否决: skill 规定 CI 始终容错完成, 有效性看诊断与 review, required 的永远成功 job 没有意义

## Consequences

- 每个 PR 的 agent-notes 工作流都会完成并上传完整 JSON, 有问题时在代码行评论; CI 成功不等于双链有效, 本地用 `uv run scripts/redlines/agent_notes.py --diff` 看退出码
- 九个纳入的 Qt 文件里不能写 `emit`, 否则 AST 解析失败; 信号直接调用即可 (`emit` 本身是空宏)
- 没有现成决策的存量目录 (如 `internal/alert`, `internal/terminal`, `internal/cfworker`, `web/src/components/ui`) 在 `--all` 里报 unowned-directory, 需要有人补真实决策, 不用占位 note 掩盖

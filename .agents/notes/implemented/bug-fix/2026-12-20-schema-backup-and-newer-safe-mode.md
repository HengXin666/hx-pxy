# Agent Note: 迁移前快照, 库比程序新时只读安全模式而不是退出

Status: implemented

Decision-ID: schema-backup-and-newer-safe-mode

## Code

- `internal/store/schema_guard.go`
- `internal/api/schema_guard.go`

## Problem

#51 R8. 库版本比程序新时 `migrate` 返回错误, `store.Open` 失败, `cmd/hx-pxyd` 直接退出, 数据面跟着没了;
AppImage 自更新可以回到旧版本, 用户也可能手动跑旧 AppImage. 另外迁移逐条提交, 没有迁移前快照, 迁移中途失败后
没有可回退的副本.

## Decision

- `Store.checkSchema` (在 `migrate` 里, 读完已记录版本之后): 库版本取 `schema_migrations` 最大值与
  `PRAGMA user_version` 的较大者.
  - 比程序新: 记 `SchemaState{Ahead: true}`, 不迁移, `Open` 照常成功. 读路径照旧. 只有程序落在库的兼容窗口外
    (`Supported < compat_from`, 或库没记录这个版本的窗口) 才 `Newer: true` 进只读; 窗口内照常读写
    (#110, `.agents/notes/implemented/feature/2026-12-23-server-upgrade-rollback.md`).
  - 有待执行的迁移且不是空库: 先 `VACUUM INTO <db>.pre-v<目标版本>` (先写 `.tmp`, chmod 0600, 再 rename),
    同名快照已存在 (上次中途失败) 就保留那份较旧的; 之后只留版本号最大的 3 份. 快照在任何迁移事务之外, 不涉及网络.
- API 层 `Server.schemaGuard` (只在 `SystemInfo.SchemaNewer` 为真时挂上, 位于鉴权之内, `trackWrites` 之内):
  `/api/*` 的非 GET/HEAD/OPTIONS 一律返回 503 `{"error":{"code":"schema_newer"}}`, 例外是登录, 登出, 2FA 校验
  (会话不属于新 schema 的数据) 与远程 hx-pxyd 转发 (不写本机库). `/api/v1/system/info` 带 `schema_newer`,
  客户端 `GET /status` 带 `schemaNewer`.
- `cmd/hx-pxyd/main.go` 只加两处: 打开后在安全模式下记一条 warn, `SystemInfo.SchemaNewer` 取 `database.SchemaNewer()`.
  之后的启动流程不变, 数据面照常按库编译并 Apply.

## Alternatives considered

- **什么都不做.** 最强理由: 拒绝启动是最安全的数据保护, 旧程序绝不会碰新 schema. 否决: 代价是整机没有代理,
  而用户降级往往正是因为新版本有问题, 这时最需要的是代理先跑起来.
- **复用现有: 迁移前调用已有的 `BackupTo` (SQLite Online Backup API).** 最强理由: 同一个备份实现, 也有一致性保证.
  否决: `BackupTo` 要求目标不存在并经过临时文件和 backupMu, 是给手动备份 / 导出用的; `VACUUM INTO` 一条语句得到
  压缩过的一致副本, 不需要第二条连接, 正好适合启动阶段.
- **库级只读 (`PRAGMA query_only = ON`).** 最强理由: 从根上保证旧程序不写新库. 否决: 管理员登录要写会话, 统计 /
  探测 / 订阅刷新的后台任务会持续报错, 启动时的 Apply 也可能因写库失败而拉不起数据面; 需要大范围改造 (本轮不做).
- **`store.Open` 返回 `ErrSchemaNewer` 加只读句柄.** 最强理由: 调用方被迫显式处理. 否决: 同时返回值和错误不符合
  Go 惯例, 而且需要改 `main` 的错误分支; 用 `SchemaState()` 暴露更小.

## Consequences

- 降级运行时代理照常, 前端看到 `schema_newer` 可以提示升级; 新版本回来后从同一个库继续.
- **残留风险**: 安全模式只拦管理 API. 后台任务 (流量统计落库, 探测指标, 订阅定时刷新, `application_version`
  元数据) 仍会写库; 旧程序对新 schema 的写入若违反新约束会失败并记日志, 不会被静默接受, 但没有被主动停掉.
  若新 schema 改名或删除了旧程序读取的表, 编译会失败, 数据面按 R7 的 last-known-good 机制处理 (本条未实现 R7).
- 每次有迁移的升级多一份数据库大小的磁盘占用, 最多 3 份.
- 未做: issue 里 "自更新拒绝装比库 schema 旧的版本" (在 Qt 自更新侧).

## Testing

`internal/store/schema_guard_test.go`: 回退一条迁移后重新打开, `<db>.pre-v<latest>` 存在, 0600, 能打开且是迁移前的
schema 与数据, 旧快照只留 3 份; 已是最新时不做快照; `user_version = latest+1` 时 `Open` 成功, `SchemaState` 标记
newer, 能读, 不做快照. `internal/api/schema_guard_test.go`: 同一个更新的库, 客户端 `/status` 200 且 `schemaNewer`,
`/system/info` 带 `schema_newer`, `PUT /client/mode` 返回 503 `schema_newer` 且模式没变; 正常库写请求照常.

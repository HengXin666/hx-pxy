# Agent Note: 服务端升级不碰没变的东西, 失败能连库一起回滚

Status: implemented

Decision-ID: server-upgrade-rollback

## Code

- `cmd/hx-pxyd/migrate.go`
- `internal/store/schema_compat.go`

## Problem

#110 (#107 无损更新 2). 服务端 `hx-pxy-install upgrade` (含客户端「服务器」页的远程一键更新) 有三处生硬:

- 迁移只能前进, 扩展和收缩混在同一个版本里, 上一版二进制读新库只能整体进只读安全模式;
  升级失败切回旧版后管理面不能写, 远程一键更新 (写操作) 也被拦, 只能手动处理 `.pre-vN`.

- `install.sh` 升级无条件 `restart` 数据面 (所有用户连接断), `hx-pxy.service` 的 `Requires=` 与终端单元的
  `PartOf=` 让控制面和终端互相连带重启 (发起更新的 Web 终端被切断).
- `RELIABILITY.md §14.1` 承诺的离线迁移预检与数据库恢复, `install.sh` 都没做.

## Decision

- 迁移标 `kind`: `expand` (只加: 表, 可空或带默认值的列, 索引) 或 `contract` (删, 改名, 重建).
  46 及以前统一按 contract 计 (`grandfatheredContractThrough`), SQL 不动; 之后每条必须声明, lint 测试禁止
  expand 里出现 DROP / RENAME / 关外键重建 / 不带 DEFAULT 的 NOT NULL 列.
- `compat_from(V)` = 不超过 V 的最新 contract 版本, 即还能读写这个 schema 的最老程序版本. 连同它对应的版本号
  (`schema_compat_from` / `schema_compat_version`, `system_metadata`) 在每条迁移的事务里由 `recordMigration`
  写入 (两条 apply 路径共用), 库不比程序新时打开也会补写.
- 打开时库比程序新 (`Ahead`): 记录的窗口属于当前库版本且 `compat_from <= Supported` 就照常读写; 窗口缺失,
  属于别的版本 (旧程序或手改 `user_version`) 或程序太旧, 才 `Newer` 进只读安全模式. 旧程序不改写窗口.
- 离线工具 `hx-pxyd migrate` (`main.go` 只加一行分派, 逻辑在 `store/schema_offline.go`), 每个输出一行 JSON:
  - `--check`: 只读打开原库 (没有 `-wal` 时 `immutable=1`, 不在旁边留下 root 拥有的 `-wal/-shm`),
    `VACUUM INTO` 同目录的临时副本, 用正常的 `store.Open` 跑完迁移, `quick_check`, 删除副本.
    迁移失败, 损坏, 或副本会落在兼容窗口外 (降级安装) 都返回非 0; 原库字节不变.
  - `--status`: 只读报告 `version`, `supported`, `compat_from`, `exists`.
  - `--restore-snapshot [--version N]`: 控制面锁被占用就拒绝; 校验 `<db>.pre-vN` 的 `quick_check`,
    把当前库连同 `-wal/-shm` 改名为 `<db>.failed-<UTC>`, 再把快照改名回去. N 默认是本程序的最新 schema
    (新版本迁移的目标). 以 root 运行时 `-wal/-shm` 改回库文件的属主.

- `install.sh` 只做薄的编排, 判断都交给 `hx-pxyd migrate`:
  - 切换前比较新旧 `mihomo` / `hx-pxyd` 与单元文件的 sha256: 都没变的数据面 / 终端只 `systemctl start`
    (运行中是空操作), 控制面总是 restart. 单元改 `Wants=` + `After=`, 去掉终端的 `PartOf=`.
  - 切换前用新二进制 `migrate --check`, 失败就不装新版本目录, 不切软链, 不碰服务.
  - `wait_until_ready` 之后观察 `HX_UPGRADE_OBSERVE_SECONDS` (默认 60) 秒: 控制面与数据面 active,
    `/health/ready`, 配了 `HX_PXY_ENTRY_LISTEN` 时入口端口能连上; 连续 3 次不过算失败.
  - 失败: 切回软链与单元; 新二进制 `--status` 显示本次升级推进了 schema, 且旧二进制没有 `migrate`
    (按二进制里的标记 `hx-pxyd-migrate-v1` 判断, 没有这个子命令的旧版会把参数当成启动控制面) 或其
    `supported < compat_from` 时, 先停控制面再 `--restore-snapshot`; 再启动旧版.
  - 每次写 `<data>/state/last-upgrade.json` (from, to, result, 是否重启数据面 / 终端, 是否恢复库).

## Alternatives considered

- **什么都不做 / 复用现有只读安全模式.** 最强理由: 已经实现且安全, 旧程序绝不会写新库. 否决: 服务端回滚后
  管理面和远程更新都被拦, 正是最需要修的时候不能修.
- **每个版本声明支持的 schema 范围 (程序侧 `min_schema`).** 最强理由: 不需要库里存东西. 否决: 旧程序不知道
  未来的迁移是否兼容, 只有写迁移的新程序知道, 所以窗口必须由新程序写进库.
- **逻辑写在 install.sh 里.** 最强理由: 不需要新子命令, 旧二进制也能用. 否决: 脚本已超过 500 行,
  VACUUM INTO / 迁移 / quick_check 在 shell 里只能靠 sqlite3 CLI (服务器上不一定有), 也测不了.
- **蓝绿部署 (新版本在临时端口用库副本冒烟).** 最强理由: 真正零停机. 否决: SQLite 单写者加 flock,
  副本上的写会丢; 预检部分已经吸收进 `migrate --check`.
- **只存 compat_from 不存版本号.** 最强理由: 少一个键. 否决: 不记录窗口的程序 (#110 之前) 把库推进后,
  留下的旧窗口会被误当成有效窗口.

## Consequences

- 以后的 expand 迁移不再让上一版只读; contract 迁移照旧关闭窗口, 需要分两个发布做 (先停止读取, 再删).
- 升级时 Mihomo 没变就不断用户连接; 控制面仍有一次重启 (管理面中断约为优雅退出加启动的时间).
- 回滚恢复快照会丢掉新版本运行期间 (最多观察窗加就绪等待) 的写入, 它们留在 `.failed-<ts>` 里, 需要手动取回.
- `--check` 会拒绝把库降级安装到窗口外的旧版本 (原本只读运行); 要强制降级需手动处理.
- 窗口外的旧程序仍有原残留风险 (后台任务写库), 见 `.agents/notes/implemented/bug-fix/2026-12-20-schema-backup-and-newer-safe-mode.md`.

## Testing

`install_upgrade_test.go` (假 systemctl / curl, 全部路径在临时目录): Mihomo 与单元不变时只 `start` 数据面,
hx-pxyd 变了才重启终端; 新版本 (真编译的 hx-pxyd) 迁移后就绪失败, 软链回 v1, 库回到迁移前版本与数据,
迁移后的库留作 `.failed-*`, 恢复前停了控制面, `last-upgrade.json` 记 rolled_back; 旧版在窗口内时保留迁移后的库;
预检失败不装不切不重启, 库字节不变; 观察窗内变坏也回滚.

`cmd/hx-pxyd/migrate_test.go`: 落后一版的库 `--check` 通过且原库字节和目录内容不变; 迁移失败 (表已存在)
与损坏文件返回非 0, 原库不变, 不留副本; 没有库时 check/status 不创建库; status 报出窗口; 控制面持锁时
restore 拒绝, 释放后恢复到迁移前版本, 新版写入的库保留为 `.failed-*`; 原库被打开 (活 WAL) 时 check 照常.

`internal/store/schema_compat_test.go`: 现有迁移的 kind lint 与 lint 对坏例子的拒绝; 注入一条 expand 迁移后
旧程序打开为 ahead 且可写, 不改写窗口; 注入 contract 迁移后旧程序只读; 没有窗口的存量库打开后补写.

# HX-Pxy 可靠性、安全与部署规范

## 1. 目标

该文档定义 v1 在个人 Linux 服务器上的运行底线。重点不是“服务能启动”，而是：

- 服务器随时重启后能够自动恢复。
- 订阅源、网络、数据面或配置失败时仍保留上一版可用代理。
- 安装、升级和回滚可重复执行。
- 资源占用可控，后台任务不会拖垮代理转发。
- 管理面、订阅凭据和代理认证不被意外暴露。

---

## 2. 故障域与恢复策略

| 故障 | 必须行为 | 禁止行为 |
| --- | --- | --- |
| 订阅下载失败 | 使用最后成功快照，记录失败并退避重试 | 清空节点或生成空配置 |
| 订阅解析失败 | 保存拒绝原因，不切换快照 | 部分解析后静默覆盖旧快照 |
| 节点检测服务失败 | 保留旧指标并标记过期 | 将全部节点立即判死 |
| 配置编译失败 | 保留当前配置，返回结构化错误 | 写坏生效配置文件 |
| Mihomo 校验失败 | 不应用候选配置 | 强制重启数据面 |
| Mihomo 应用后不健康 | 回滚上一版配置 | 继续运行未知状态配置 |
| 控制面崩溃 | systemd 重启；数据面继续工作，新控制面接管它 (§14.3) | 控制面退出时主动杀死健康数据面 |
| 数据面崩溃 | systemd 恢复；控制面发出告警 | 无限无退避重启 |
| SQLite 短暂锁竞争 | busy timeout + 有界重试 | 无界重试或阻塞请求线程 |
| 磁盘空间不足 | 停止非关键写入和测速，发出告警 | 持续写日志直至磁盘耗尽 |
| SMTP 不可用 | 保存告警状态并有限重试 | 阻塞核心任务 |
| 服务器断电 | WAL 恢复，加载最后有效配置 | 依赖内存状态才能启动 |
| 数据库比程序新 (降级 / 手动跑旧版本) | 不迁移, 只读安全模式, 写请求 503 `schema_newer`, 数据面照常 (#51 R8) | 守护进程拒绝启动, 数据面跟着没了 |
| 全新安装没有 geo 数据库 | AppImage 内置钉 sha256 的四个 geo 文件, 守护进程启动时只补缺的 (#51 R6) | `mihomo -t` 校验时经未就绪的代理下载导致整份配置失败 |
| 客户端 profile 直连下载失败 | 经 `hx-fastest` 抓取监听再试一次; 自动更新失败按 1, 5, 15 分钟退避, 之后按间隔 (#51 R16) | 等一整个更新间隔才再试 |
| 开启系统代理时桌面已指向本机代理 (如 Verge `127.0.0.1:7897`) | 恢复记录把它当作 "未设置" 并记一条 warn 日志 (#51 R17) | 关闭后把桌面指回已退役的本机端口 |

---

## 3. 启动状态机

控制面启动按固定顺序执行：

```text
BOOT
 -> load minimal config
 -> acquire singleton lock
 -> open SQLite
 -> run migrations
 -> verify filesystem permissions
 -> load active desired state
 -> verify current runtime config
 -> check/start dataplane
 -> reconcile desired state and runtime state
 -> start API
 -> start schedulers with jitter
 -> READY
```

要求：

- [x] 使用数据目录内的 `control-plane.lock` 文件锁保证单实例，避免两个控制面同时写数据库和配置；锁文件记录当前 PID，进程退出后内核释放锁。
- [ ] 数据库迁移失败时服务进入 `FAILED`，不得继续运行旧二进制写新结构。
- [ ] 当前 runtime 配置缺失但数据库状态完整时，重新编译并校验。
- [ ] 数据库不可用但当前数据面健康时，控制面不得破坏数据面。
- [x] API 的 `/health/live` 可在初始化早期返回: 绑定监听后立即服务最小 mux (`/health/ready` 与其他路径 503 `starting`), 初始化完成再换完整 API (#108, §14.4)。
- [ ] `/health/ready` 只有数据库、配置和数据面协调完成后返回成功。
- [ ] 后台任务启动时添加随机抖动，避免重启后同时刷新和测速全部节点。

---

## 4. 配置事务与回滚

### 4.1 文件状态

```text
runtime/
├── active.yaml
├── previous.yaml
├── active.meta.json
└── candidates/
    └── <version>.yaml
```

### 4.2 应用流程

1. 从数据库 Desired State 生成候选配置。
2. 计算内容哈希；与当前哈希相同则跳过应用。
3. 将候选写入同一文件系统下的临时文件。
4. `fsync` 文件和必要目录。
5. 调用 Mihomo 配置检查。
6. 保存当前 `active.yaml` 为 `previous.yaml`。
7. 原子重命名候选文件为 `active.yaml`。
8. 触发数据面重载或受控重启。
9. 检查进程、External Controller、关键 Listener 和代理组。
10. 成功后将版本标记为 Active；失败则恢复 `previous.yaml` 并再次检查。

要求：

- [ ] 所有配置版本具有单调版本号和内容哈希。
- [ ] 只有一个配置 Apply 事务能够同时运行。
- [ ] 新请求到来时合并为最新 Desired State，避免重复连续重启。
- [x] url-test / load-balance (round-robin、consistent-hashing、sticky-sessions) 组的节点成员按节点名 (`hx-node-<指纹>`) 稳定排序输出，延迟只决定选中哪些节点 (排序 + limit + retain)，不决定写入配置的顺序；这两类组由 Mihomo 自行测速选路，顺序无意义，若按延迟排序则每轮探测都改变配置字节、触发一次完整重载 (issue #81)。select 与 fallback 保留流水线顺序 (select 首个成员为默认，fallback 顺序即优先级)；组引用保持 source_spec 顺序在前，DIRECT 在末尾。由 `internal/dataplane/mihomo/compiler_member_order_test.go` 验证。
- [x] select (manual) 组按延迟排序的订阅池成员顺序粘滞: 保留上一次被 Mihomo 接受的配置里的顺序 (Manager 应用成功后交回 Compiler, 只存内存, 守护进程重启后回到延迟顺序, 最多多一次重载), 新成员按延迟追加到末尾, 消失的成员移除; 只有最快成员比当前首个成员快出明显幅度 (组设了 retain.margin>0 就用它, 单位毫秒; 否则须同时快 50 ms 以上且超过首个成员延迟的 30%) 才整体改回延迟顺序, 避免探测抖动每 1-3 分钟改一次配置并热重载 (issue #83); node_ids 显式节点仍在最前, fallback 仍严格按延迟 (优先级语义)。由 `internal/dataplane/mihomo/compiler_member_order_sticky_test.go` 验证。
- [ ] 回滚也必须经过校验和健康检查。
- [ ] 连续回滚失败时停止自动变更并进入人工干预状态。
- [ ] UI 展示候选配置 diff、校验结果、应用时间和回滚原因。

端口被占 (#51 R1, #67): 发布前逐个探测新端口, 只降级被占的那一个, 不让整个 Apply 失败 (TUN 与其余端口照常起来)。
客户端 mixed / socks / http 端口挪到上方第一个空闲且文档内未用的端口 (最多试 100 个); 统一入口 hub 被占仍报错,
走去掉 hub 的回退; 其余 Listener 从文档里拿掉。每个被占端口记进 `/api/v1/dataplane/status.conflicts`
(含占用进程的 pid / comm, 能查到时), 并打一条 warn。看护发现某个被占端口空出后重做一次 Apply, 端口回到配置值;
这类重做计入独立窗口, 不做无界重试。

启动兜底 (#51 R7, #69): 启动时 Apply 失败 (编译错误或 `mihomo -t` 拒绝), 且本进程没有被接受的配置、也没有数据面在跑
(没有接管到上一个 hx-pxyd 留下的 Mihomo) 时, 先用 `mihomo -t` 校验磁盘上的 `active.yaml`, 通过就拉起它, 按其中的
Listener 与顶层 mixed / socks / http 端口等就绪; `/api/v1/dataplane/status.degraded` 为 `last_known_good`,
`last_error` 保留原始错误, Apply 的调用方仍收到失败。降级期间看护每轮重做完整 Apply (计入主熔断窗口, 有界),
降级的 Mihomo 挂了就从同一文件重新拉起 (独立窗口); 任何一次 Apply 成功即热重载替换它并清掉 `degraded`。
兜底不可行或失败时没有数据面: 客户端层把桌面系统代理恢复成原值, 不指向没人听的端口, 存储的开关不变;
数据面恢复服务后按开关重新写入。

TUN 缺能力 (#51 R5, #71): AppImage 更新后 Mihomo 二进制是新 inode, 没有 setcap 的 CAP_NET_ADMIN, 存储的 TUN
开关却还开着; 原先编译仍写 `tun.enable: true`, Mihomo 建不了 TUN, 等就绪超时, 整个 Apply 回滚到同样带 TUN 的上一版,
用户断网。现在每次编译都复查 (与开 TUN 时的检查同一套逻辑: 外部托管或 root 视为有能力): 缺能力时文档关掉 TUN,
其余端口照常起来, `/api/v1/dataplane/status.tun_withheld` 为 `no_capability`, 开始让出时打一条 warn。
看护发现能力回来 (用户重跑 setcap) 后重做一次 Apply, 计入与 `foreign_tun` 共用的独立窗口, 不做无界重试。
Qt 客户端据此提示重新授权是后续工作。

外来 TUN 后起 (#51 R4, #75): 外来 TUN 原先只在编译时检查; 客户端 TUN 已在跑时 Clash Verge 的 Mihomo 才起 TUN
(设备如 `Meta`), 它的 ip rule 9000 排在我们的 9100 前面接走整机流量, 没人复查。现在看护在数据面健康的那一轮
复查 (`supervisor.go` reconcileWithheldTUNLocked): 被接受的文档跑着客户端 TUN 而 `tunBlocker` 报 `foreign_tun`
时打 warn 列出外来设备并重做 Apply, 编译让出 TUN, `tun_withheld` 为 `foreign_tun`; 外来 TUN 消失后原有的恢复路径
把 TUN 带回来。只看 `foreign_tun`, 不看 `no_capability` (在跑的 TUN 已有能力); 与恢复共用独立窗口, 不做无界重试。

Apply 期间读状态不阻塞 (#51 R15, #77): Apply 与每轮看护持有 `Manager.mu` 最长十几秒 (`mihomo -t` 15s、
就绪等待 8s、回滚), 以前 `Status()` 与 UI 轮询的控制器调用 (代理组、连接、流量、延迟测试、TUNAvailability、
ClientStatus) 也拿这把锁, 桌面 UI 每次 Apply 都卡住。现在每次释放 `m.mu` 都经 `m.unlock()` 把 Status 与被接受
文档的端点/组/规则来源深拷贝发布到 `atomic.Pointer` 快照 (`status_snapshot.go`); 读方锁空闲时 `TryLock` 刷新
进程状态 (与以前一致, 能发现子进程退出), 锁被占时直接读快照, 即 Apply 之前的状态。控制器调用只取 socket 路径
(构造后不变) 后直连 unix socket, 不持锁; `TUNAvailability` 只读构造后不变的字段。Apply、看护、Close、
ValidateClient 仍按 `m.mu` 串行; 报告锁先于 `m.mu` 的锁序不变 (发布只是原子写, 不取锁)。

---

## 5. systemd 服务规范

### 5.1 控制面 Unit

建议关键项：

```ini
[Unit]
Description=HX-Pxy Control Plane
Wants=network-online.target
Wants=hx-pxy-dataplane.service hx-pxy-terminal.service
After=network-online.target hx-pxy-dataplane.service hx-pxy-terminal.service

[Service]
Type=simple
User=hx-pxy
Group=hx-pxy
ExecStart=/usr/local/lib/hx-pxy/current/hx-pxyd \
  --listen 127.0.0.1:19090 \
  --data-dir /var/lib/hx-pxy \
  --config /etc/hx-pxy/config.yaml \
  --web-root /usr/local/lib/hx-pxy/current/web \
  --mihomo /usr/local/lib/hx-pxy/current/mihomo \
  --mihomo-external \
  --terminal-socket /run/hx-pxy/terminal.sock
Restart=on-failure
RestartSec=5s
StartLimitIntervalSec=300
StartLimitBurst=10
TimeoutStartSec=30s
TimeoutStopSec=20s
LimitNOFILE=1048576
NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=strict
ReadWritePaths=/var/lib/hx-pxy
LockPersonality=true
RestrictSUIDSGID=true

[Install]
WantedBy=multi-user.target
```

### 5.2 数据面 Unit

```ini
[Unit]
Description=HX-Pxy Mihomo Data Plane
Wants=network-online.target
After=network-online.target

[Service]
User=hx-pxy
Group=hx-pxy
ExecStartPre=/usr/local/lib/hx-pxy/current/mihomo -t -d /var/lib/hx-pxy/runtime -f /var/lib/hx-pxy/runtime/active.yaml
ExecStart=/usr/local/lib/hx-pxy/current/mihomo -d /var/lib/hx-pxy/runtime -f /var/lib/hx-pxy/runtime/active.yaml
Restart=on-failure
RestartSec=3s
StartLimitIntervalSec=300
StartLimitBurst=20
LimitNOFILE=1048576
NoNewPrivileges=true
PrivateTmp=true
ProtectHome=true
ProtectSystem=strict
ReadWritePaths=/var/lib/hx-pxy/runtime

[Install]
WantedBy=multi-user.target
```

### 5.3 终端 Helper Unit

生产安装额外运行 `hx-pxy-terminal.service`：它以 root 启动同一控制面二进制的
`--terminal-helper` 模式，在 `/run/hx-pxy/terminal.sock` 提供 PTY。Socket 为
`root:hx-pxy`、`0660`，helper 同时通过 Linux `SO_PEERCRED` 校验对端 UID；它不监听
TCP/HTTP，也不承载代理流量。控制面对 helper 和数据面只用 `Wants=` + `After=`（#110）：控制面启动会把它们拉起，
但三者互不连带重启，升级时重启控制面不会切断 helper 上正在进行的 Web 终端（包括发起更新的那个）；
helper 不再 `PartOf=hx-pxy.service`，卸载与 purge 显式停止全部三个单元。
helper 还接受一个与 PTY 帧分离的无参数更新请求；它只在校验 root 所有、不可被组/其他用户写入的
安装器后，通过 `systemd-run` 调度 `/usr/local/sbin/hx-pxy-install upgrade`，不接受浏览器
提供命令、路径或目标版本。更新请求先确认后调度：helper 立即回复 `frameReady`，再在独立 goroutine
中运行 `systemd-run`（30 秒上限），systemd 繁忙不会拖住控制面握手（早期同步实现曾让客户端 5 秒
超时报 `read .../terminal.sock: i/o timeout` 误报更新失败）。同一时刻只允许一个更新在飞：进程内
单飞互斥，配合 `systemctl is-active hx-pxy-update` 覆盖 helper 重启后的重复请求，更新进行中
的再次点击直接返回"更新进行中"错误；`systemd-run` 失败只记日志，不影响已确认的请求。

仓库中的 `deploy/systemd/` 是发布包的权威 unit。控制面和数据面均以非 root 用户运行，管理 API 只监听 `127.0.0.1`，External Controller 使用 Unix Socket，并启用 systemd 文件系统、设备、内核和 capability 沙箱。浏览器终端另有一个 root PTY helper，只监听控制面用户可访问的本机 Unix Socket；它不接收网络流量，终端 WebSocket 仍必须通过管理员登录和 TOTP 2FA。

### 5.4 服务协作

- 数据面必须能独立加载最后有效配置启动。
- 控制面可以检查和修正数据面状态，但不应成为数据面启动的硬前置。
- 安装器切换完整 Release 时会重启控制面、终端 helper 和数据面以保证二进制契约一致；日常配置热重载和控制面自身退出不会停止健康数据面。
- 数据面升级前先验证新二进制和当前配置兼容性。
- systemd 重启次数和最近退出码写入系统状态与告警。
- 客户端形态与 Clash Verge 不共存 (`CLIENT.md` §2)。Verge 的 root 服务 `clash-verge-service.service` (以 `verge-mihomo` 跑内核) 开机自启, 会先于 hx-pxy 占端口和 TUN (`Meta`)。
  #51 R3 只做只读检测: 守护进程启动时发现 unit / 进程 / Verge TUN 打一条 warn, `GET /api/v1/client/status` 的 `foreignProxy` 报告同样内容 (`CLIENT_API.md` §3.1); 不停服务, 不改 unit。
  Qt 一键禁用 (`pkexec systemctl disable --now clash-verge-service`, 并移除 Verge 的开机自启项) 是后续工作。

---

## 6. `install.sh` 规范

### 6.1 基本原则

- [x] 使用 `set -Eeuo pipefail`。
- [x] 安装根目录、配置、数据、日志、unit、Release 源、版本和离线来源均可覆盖。
- [x] 内部不使用 `curl | sh`；先下载固定 Release 包和校验文件，再校验、解包和执行。
- [x] 所有 Release 包校验 SHA-256；额外签名校验尚未实现。
- [x] 使用临时阶段目录、版本目录、原子 `current` 链接和 readiness 失败回滚。
- [x] 切换前离线迁移预检；readiness 之后有观察窗；失败回滚在旧版本用不了新 schema 时连库一起恢复（§14.1）。
- [x] 数据面 / 终端 helper 的二进制与单元没变就不重启（§14.1）。
- [x] 重复执行不会重置数据库、管理员密码、主密钥或用户配置。
- [x] 非交互模式下不读取 stdin。
- [x] 关键步骤输出明确日志，失败时输出双服务状态和最近 journald 日志。

### 6.2 命令

```text
install.sh install   [--version X] [--offline-dir PATH]
install.sh upgrade   [--version X]
install.sh repair
install.sh status
install.sh backup    [--output PATH]
install.sh uninstall
install.sh purge     --confirm-purge
```

当前 `backup` 生成包含配置、数据库、主密钥、运行配置和快照的敏感灾难归档并排除递归备份目录；尚未提供自动 Restore 子命令，恢复仍需人工维护窗口。

### 6.3 安装流程

```text
preflight
 -> detect os/arch/systemd
 -> verify required commands
 -> resolve versions
 -> download artifacts
 -> verify checksums/signatures
 -> stop only services that must stop
 -> create system user/directories
 -> install versioned binaries
 -> install static assets
 -> install/update systemd units
 -> validate new Mihomo against active.yaml
 -> hx-pxyd migrate --check (migrate a copy, quick_check)
 -> plan restarts (sha256 of mihomo / hx-pxyd / units, old vs new)
 -> install/update systemd units
 -> atomically switch current symlinks
 -> daemon-reload
 -> start or restart data plane / terminal helper, restart control plane
    (the control plane migrates the database itself, after a .pre-vN snapshot)
 -> wait for readiness, then observe (default 60 s)
 -> commit installation, write state/last-upgrade.json
```

### 6.4 版本化布局

```text
/usr/local/lib/hx-pxy/
├── versions/
│   ├── 1.0.0/
│   │   ├── hx-pxyd
│   │   ├── mihomo
│   │   └── web/
│   └── 1.0.1/
└── current -> versions/1.0.1
```

使用版本目录和原子符号链接切换，升级失败时恢复旧链接。至少保留上一版可用版本。

稳定 Release 包名为 `hx-pxy_<tag>_linux_<amd64|arm64>.tar.gz`，固定包含 `bin/hx-pxyd`、`bin/mihomo`、`web/`、`deploy/systemd/` 和新版 `install.sh`。升级成功时安装器自身同步更新，因此后续版本继续使用：

```bash
sudo hx-pxy-install upgrade
```

`.github/workflows/release.yml` 是在线发布入口。推送 `v*` tag 后先执行 `go test ./...`、
`go vet ./...`、前端类型检查与构建，再分别构建 Linux amd64/arm64 控制面，下载固定 Mihomo
`v1.19.29`，按发布包契约打包并生成 `SHA256SUMS` 和 `VERSION`，最后创建 GitHub Release。
下载的第三方 Mihomo 文件名与版本固定，不使用浮动 latest 资产。

生产安装的「关于」页可调用 `POST /api/v1/system/update`。接口要求有效管理员 Session、CSRF
和最近完成的 TOTP 2FA step-up，只返回 202 表示升级任务已调度；实际下载、校验、原子切换、
readiness 和失败回滚仍全部由安装器执行。非 systemd 本地开发环境不提供自动更新。

### 6.5 卸载语义

- `uninstall`：停止并移除程序与 systemd unit，保留 `/etc`、数据库和备份。
- `purge`：明确确认后删除全部配置、数据库、凭据和备份。
- 卸载前默认创建一次带时间戳的备份。

### 6.6 自动化恢复证据

- 发布包结构和可复现 SHA-256 由 `TestPackageReleaseBundleContract` 验证。
- 双 unit 的私有监听、独立生命周期和 systemd 沙箱由根包安装测试验证。
- SQLite WAL 在未提交事务中强制终止辅助进程后的恢复由 `internal/store/recovery_test.go` 验证。
- 外部 Mihomo 热重载失败恢复上一版配置，以及控制面关闭不终止数据面，由 `internal/dataplane/mihomo/manager_external_test.go` 验证。
- 真实发行版 VM 安装、整机断电和数据面吞吐仍属于发布前人工/环境测试，见 [`BENCHMARKS.md`](BENCHMARKS.md)。

---

## 7. 数据库可靠性

### 7.1 SQLite 设置

- [ ] `journal_mode=WAL`。
- [ ] `foreign_keys=ON`。
- [ ] 配置合理的 `busy_timeout`。
- [ ] 写操作使用短事务和批量语句。
- [ ] 控制写连接数量；避免多个独立连接池竞争写锁。
- [ ] 按负载执行 passive / truncate checkpoint。
- [ ] 不在长事务中执行网络请求、数据面调用或文件下载。

### 7.2 迁移

- 每个迁移具有单调版本和校验记录。
- 启动时只允许向前迁移。
- 破坏性迁移前自动在线备份。
- 迁移脚本必须在空库、上一正式版本数据库和包含大数据量的数据库上测试。
- 迁移失败时不启动新版本写服务。
- 有待执行的迁移时先 `VACUUM INTO <db>.pre-v<目标版本>` (0600, 保留最近 3 份; 同名快照已存在说明上次迁移中途失败, 保留较旧的那份),
  空库不做快照 (#51 R8)。
- 库版本 (`schema_migrations` 与 `PRAGMA user_version` 取大) 比程序新时不迁移、不退出: 只读安全模式, 管理写请求返回
  503 `schema_newer`, `/api/v1/system/info.schema_newer` 与客户端 `/status.schemaNewer` 为 true, 数据面照常按库编译拉起。
  后台任务 (统计、探测、订阅刷新) 仍会写库, 见 `.agents/notes/implemented/bug-fix/2026-12-20-schema-backup-and-newer-safe-mode.md`。

### 7.3 备份

- 使用 SQLite Online Backup API 或一致性快照方式。
- 备份包含数据库、最小启动配置、有效数据面配置和必要秘密文件清单。
- 敏感备份默认权限 `0600`。
- 备份完成后执行 `integrity_check` 或恢复演练。
- 默认保留最近 7 个日备份和 4 个周备份；用户可调整。
- 备份失败产生告警，但不得阻塞代理数据面。

---

## 8. 资源保护

### 8.1 后台任务

每种任务独立配置：

- 最大并发。
- 队列长度。
- 单任务超时。
- 最大重试。
- 退避策略。
- CPU / 带宽预算。
- 失败熔断。

队列满时必须返回明确的 `busy` 状态或合并重复任务，不得无限创建 goroutine。

hx-pxyd 的常驻后台任务 (scheduler、出口跟随、TUN 绕过等) panic 或提前返回时原地重启,
退避 1s 起翻倍、封顶 1min, 一次运行满 1min 后退避复位; 只在进程收到停止信号时退出,
不会因单个任务出错带走数据面 (#95 R14, `cmd/hx-pxyd/background.go`)。

### 8.2 内存

- 限制订阅响应体、上传文件、日志事件和 SSE 缓冲。
- 大订阅采用流式读取与有界解析；无法流式时至少先做体积限制。
- 节点配置避免同时保留多份深拷贝。
- 统计使用固定窗口或有界 LRU。
- 长任务完成后主动释放大对象引用。
- 基准测试中使用 pprof 检查峰值内存和泄漏。

### 8.3 文件描述符与连接

- Listener 最大连接数可配置。
- 控制面 HTTP Server 设置读写、Header 和 Idle 超时。
- 订阅 Fetcher 设置连接池上限和空闲连接回收。
- SMTP、Geo/IP API 客户端不得创建无界连接池。
- 数据面和控制面分别监控文件描述符使用率。

### 8.4 磁盘

低磁盘空间按阶段降级：

1. 停止非必要测速和调试日志。
2. 提前执行统计聚合和历史清理。
3. 暂停新快照和备份，保留当前代理配置。
4. 数据库不可安全写入时将管理面切为只读并告警。

禁止自动删除当前数据库、最后有效配置和唯一备份。

### 8.5 数据面回环与资源边界

- 宿主机存在外来 TUN 设备时，受管 Mihomo 默认读取 Linux 主路由表的默认出口 (含 Wi-Fi)，并通过全局 `interface-name` 绑定真实网卡，避免上游拨号重新进入 Clash / Mihomo TUN；没有外来 TUN 时不绑定。hx-pxy 自己的 `hx-pxy-tun` 不算外来：它的 `auto-detect-interface` 即时跟随默认网卡，钉死网卡反而让切换网络后最多 10 秒出站失败并触发一次整份 Apply (#51 R10)。
- 外来 TUN 只指接管默认路由的 TUN：它出口的路由在 main 或某条 `ip rule` 查询的表里覆盖 IPv4 或 IPv6 全球单播空间至少一半 (0/0、OpenVPN def1、Mihomo/Verge、Tailscale exit node)。只路由部分网段的 TUN (Tailscale 无 exit node、分流 VPN) 与客户端 TUN 共存，其网段并入 `route-exclude-address`，出口 `auto` 也不因它绑定网卡；路由读不到时一律按冲突处理 (#51 R12)。
- 客户端 TUN 不整块替换 profile 的 `tun`：只覆盖 hx-pxy 必须拥有的键 (`enable`、`device`、`auto-route`、`auto-detect-interface`、`iproute2-*`)，`exclude-*` 与 `route-exclude-address` 取并集，其余 (`mtu`、`stack`、`inet6-address` 等) 沿用 profile；profile 没写 MTU 时用 1500，不落到 sing-tun 的 9000 (#51 R18)。
- `HX_PXY_MIHOMO_EGRESS_INTERFACE` 可指定网卡；有 TUN 时只有显式设置 `off` 才允许数据面跟随宿主机策略路由。
- 编译候选配置时拒绝上游节点直接指向同地址、同端口的受管 Listener。
- Mihomo 默认 `GOMAXPROCS` 不超过 4，可通过 `HX_PXY_MIHOMO_MAX_PROCS` 调整，避免异常连接风暴占满全部 CPU 核。
- `runtime/mihomo.log` 在线轮转，默认单文件 8 MiB、保留 2 份；上限和备份数可通过环境变量调整。
- 自动出口识别失败时控制面保持管理 API 可用并输出结构化告警，不伪装成已完成 TUN 隔离。

---

## 9. 日志与审计

### 9.1 运行日志

- 默认输出结构化日志到 stdout/stderr，由 journald 收集。
- 日志级别：error、warn、info、debug；生产默认 info。
- 每条请求包含 trace ID，不记录完整 Authorization、Cookie 或订阅 URL。
- 高频连接和流量事件采用采样或聚合，不逐连接写 info 日志。
- 支持临时提高单模块日志级别并自动恢复。
- 受管 Mihomo 文件日志必须在线轮转，不得依赖进程重启后清理。Mihomo 直接以 `O_APPEND` 写 `mihomo.log`
  (不经控制面的管道, 控制面退出后它照常写), 控制面在 Apply、看护每个 tick 与拉起时按大小和 24 小时做 copytruncate。

### 9.2 审计日志

至少记录：

- 管理员登录、登出和密码修改。
- 订阅创建、修改、删除和手工刷新。
- 代理组、Listener 和服务器节点配置变更。
- 配置 Apply、Rollback 和数据面升级。
- 订阅 Token 创建、轮换和吊销。
- 备份、恢复和系统更新。

审计记录保存资源 ID、动作、结果、来源 IP、时间、变更摘要和 trace ID，不保存秘密明文。

---

## 10. 认证与秘密管理

### 10.1 管理员密码

- 使用 Argon2id。
- 参数写入密码哈希编码中，便于未来升级。
- 登录成功后按需重新哈希旧参数。
- 密码修改使现有 Session 全部失效。

### 10.2 Session

- 服务端持久化 Session ID 摘要。
- Cookie 设置 `HttpOnly`、`Secure`、`SameSite=Strict` 或经验证的 Lax 策略。
- Session 具有绝对过期和空闲过期。
- 敏感操作要求近期认证或再次输入密码。

管理员 TOTP 的 AEAD 上下文是持久化格式，不随产品显示名改变。读取同时兼容
`hx-pxy/admin-totp/v1` 与改名前的 `hx-proxygroup/admin-totp/v1`，仍要求同一主密钥与
完整的 GCM 认证；不会删除或重置现有 2FA 绑定，也不会在验证时重写密文。
错误验证码、损坏密文或错误主密钥不会获得终端权限。

### 10.3 节点与订阅秘密

节点和订阅凭据需要在重启后重新生成数据面配置，因此不能只保存不可逆哈希。

推荐方案：

- 使用本机主密钥对敏感字段进行 AEAD 加密后存入 SQLite。
- 当前部署将主密钥保存于 `/var/lib/hx-pxy/master.key`，权限 `0600`，由不可登录服务用户独占读取，不进入普通明文 Backup。
- 支持通过 systemd credential 或外部环境注入主密钥。
- 备份时明确包含或单独导出主密钥，否则备份不可恢复。

Listener 用户密码的处理取决于数据面能力：若数据面需要明文配置，则同样加密存储；UI 永远不回显原密码，只允许重置。

### 10.4 Token

- 订阅 Token 使用密码学安全随机数，至少 128 bit 熵。
- 数据库默认保存 Token 哈希和短前缀；确需重新展示时使用加密存储。
- Token 支持轮换、过期、吊销和访问限速。
- URL 日志中只保留 Token 前缀或完全隐藏。

---

## 11. 网络安全

### 11.1 监听默认值

- 管理 API：默认 `127.0.0.1`。
- Mihomo External Controller：只允许环回或 Unix Socket。
- 新建代理 Listener：默认 `127.0.0.1`，用户明确选择后才能公网监听。
- 雷池回源 Listener：固定环回地址。
- 健康检查和指标接口不得暴露秘密或内部版本细节。

### 11.2 SSRF

订阅 URL 和检测目标由管理员配置，但仍需防止误操作和云元数据泄露：

- 默认仅允许 `http`、`https`。
- 解析 DNS 后拒绝环回、链路本地、组播、未指定地址和云元数据网段。
- 重定向后重新执行目标检查。
- 限制重定向次数。
- 可通过明确的高级配置放行私网订阅源。
- IP 质量和 Geo 服务使用固定允许列表或受控 Provider。

### 11.3 反向代理

- 只有来自显式可信代理地址的 `X-Forwarded-For` / `Forwarded` 才可信。
- 管理面与代理节点使用不同域名和路由。
- WebSocket Path 使用不可预测或可轮换值不能替代真实认证。
- Edge Relay 只接受固定 `/__hx-proxy__/` 前缀下的 WebSocket Upgrade，按 Host 和完整路径
  匹配已启用的环回 Mihomo Listener；请求不能提供任意上游地址或查询参数改变目标。
- Edge Relay 活跃连接数有界；控制面重启不会杀掉 Mihomo 数据面，但经 Relay 的新连接需要
  等待控制面 readiness 恢复。
- TLS 终止点、回源协议和客户端生成配置必须一致。
- 不允许将 Mihomo External Controller 直接交给雷池公网转发。

---

## 12. 健康检查

### 12.1 控制面端点

- `/health/live`：进程事件循环可响应。
- `/health/ready`：数据库可访问、迁移完成、Desired State 可读取、数据面协调完成。
- `/health/dataplane`：仅管理员或本机可见，返回数据面详细状态。

公开健康检查只返回有限状态码，不返回版本、节点数量、端口或错误堆栈。

### 12.2 数据面健康

至少检查：

- 进程存在且 PID 与受管实例一致。
- External Controller 可访问。
- 当前配置版本与控制面记录一致。
- 关键 Listener 已监听, 且监听的 socket 属于受管 Mihomo (#51 R2, #67): Linux 上按 `/proc/net/tcp{,6}` 与
  `/proc/<pid>/fd` 核对 (Mihomo 带 setcap 能力时不可 dump, fd 表读不了, 改看监听 socket 的 uid 是否是自己),
  别的进程占着同一端口时拨号能通也不算就绪; 看护重启 Mihomo 前发现端口在别的进程手里,
  改做完整 Apply (按上条降级)。其他平台查不到属主, 仍以能拨通为准。
- 关键代理组存在。
- 最近一段时间没有持续重启。

不使用“访问某一个外部网站失败”作为数据面进程不健康的唯一依据。

### 12.3 状态报事实 (R13)

- `/health/ready` 除启动标记外再看数据面: Manager 状态不是 `idle` (有 Listener / 代理 / TUN 要跑) 而进程没在跑时
  503 `reason=dataplane_not_running`; `idle` 视为就绪。`/health/live` 不变。读的是 Manager `Status()`, 应用中
  (持锁等就绪, 最长约 8 秒) 这次探测会等到应用结束
- 客户端 `/status` 在开关旁边加事实字段: `tun.active` / `tun.activeReason` (数据面在跑 + 文档带 TUN + `hx-pxy-tun` up)、
  `systemProxy.applied` (读回桌面代理); 字段与 code 见 `CLIENT_API.md` §3.1。系统代理读回要起 kreadconfig6 / gsettings
  进程, 缓存 5 秒, 开关变化时清掉

---

## 13. 告警状态机

告警状态：

```text
inactive -> pending -> firing -> acknowledged/silenced -> resolved
```

- 条件首次命中进入 pending，达到持续时间后 firing。
- 瞬时恢复可取消 pending，减少抖动。
- firing 发送一次通知，之后按冷却周期汇总。
- 恢复时发送 resolved 通知。
- 重启后从数据库恢复状态和冷却时间。
- 邮件通道故障不改变原告警状态，只生成通道告警。

---

## 14. 更新策略

### 14.1 控制面更新 (#110 已实现)

`hx-pxy-install upgrade` (含「关于」页与客户端「服务器」页的远程一键更新) 依次:

- 下载新版本并校验 SHA-256, 用新 Mihomo 校验当前 `active.yaml`。
- **离线迁移预检**: 新二进制 `hx-pxyd migrate --check --database /var/lib/hx-pxy/hx-pxy.db`。它只读打开原库,
  `VACUUM INTO` 同目录的临时副本, 在副本上跑完全部迁移和 `PRAGMA quick_check`, 删除副本。迁移失败, 库损坏,
  或者副本会落在兼容窗口外 (把库降级装到太旧的版本) 都直接中止: 不装新版本目录, 不切链接, 不碰服务。
- **只重启变了的东西**: 比较新旧 `mihomo`, `hx-pxyd` 和单元文件的 sha256。Mihomo 与数据面单元都没变时,
  数据面只 `systemctl start` (运行中是空操作), 用户连接 (共享入口, 住宅, docker 入口, TUN) 不断;
  `hx-pxyd` 与终端单元都没变时终端 helper 同理。控制面总是重启, 重启后用 `--mihomo-external` 接上原来的数据面。
- 切换 `current`, 重启控制面。控制面启动时自己迁移数据库, 迁移前留 `<db>.pre-v<N>` 快照 (最多 3 份)。
- **readiness 加观察窗**: 45 s 内三个单元 active 且 `/health/ready` 为 200, 之后再观察
  `HX_UPGRADE_OBSERVE_SECONDS` (默认 60) 秒: 控制面与数据面 active, `/health/ready` 为 200,
  控制面单元配了 `HX_PXY_ENTRY_LISTEN` 时入口端口能连上。连续 3 次不过即判失败。
- **失败回滚**: 切回旧链接和旧单元, 按同一份重启计划重启。如果本次升级推进了 schema, 并且旧版本用不了新库
  (旧 `hx-pxyd` 没有 `migrate` 子命令, 或它支持的最新 schema 低于库的 `compat_from`), 先停控制面,
  用新二进制 `hx-pxyd migrate --restore-snapshot` 把 `<db>.pre-v<N>` 换回来, 失败版本写过的库另存为
  `<db>.failed-<UTC 时间>` (连同 `-wal/-shm`), 再启动旧版本。旧版本在兼容窗口内时保留迁移后的库, 照常读写。
- 每次安装 / 升级写 `/var/lib/hx-pxy/state/last-upgrade.json`:
  `from`, `to`, `result` (`ok` / `rolled_back` / `failed`), `dataplane_restarted`, `terminal_restarted`,
  `schema_before`, `database_restored`, `failed_database`, `finished_at`。

**兼容窗口 (expand/contract)**: 每条迁移标 `expand` (只加表, 可空或带默认值的列, 索引) 或 `contract`
(删, 改名, 重建)。46 及以前一律按 contract 计。`compat_from(V)` 是不超过 V 的最新 contract 版本, 即还能读写
这个 schema 的最老程序版本, 与它对应的库版本一起记在 `system_metadata` (`schema_compat_from`,
`schema_compat_version`), 每条迁移在自己的事务里写。程序比库旧但不低于 `compat_from` 时正常读写; 低于它,
或库没有记录当前版本的窗口, 才进只读安全模式 (`schema_newer`)。contract 只能删除上一个发布已经不再读取的东西,
所以删列 / 删表要分两个发布: 先停止读取 (expand 或不改 schema), 下一版再 contract。lint 测试
(`internal/store/schema_compat_test.go`) 禁止 expand 里出现 DROP / RENAME / 关外键重建 / 不带 DEFAULT 的 NOT NULL 列。

手动工具: `hx-pxyd migrate --status --database <db>` 只读打印 `version`, `supported`, `compat_from`;
`--restore-snapshot [--version N]` 需要控制面已停 (持有 `control-plane.lock` 时拒绝)。

代价与边界:

- 回滚恢复快照会丢掉新版本运行期间 (就绪等待加观察窗, 约 2 分钟内) 的管理面写入, 它们留在 `.failed-<ts>`。
- 控制面仍有一次重启: 管理面中断约为优雅退出 (有 SSE 时最长 15 s) 加启动与迁移时间。
- 回滚到 #110 之前的旧版本时, 判断只能按"旧二进制没有 `migrate`"走恢复快照这条路。

### 14.2 数据面更新

- 新 Mihomo 二进制先执行版本检查和配置校验。
- 使用当前 `active.yaml` 做离线兼容性测试。
- 检查能力集合变化，尤其是协议、Listener 和配置字段。
- 只有兼容检查通过才切换版本。
- 更新后执行 Listener、代理组和真实代理连接冒烟测试。
- 失败立即回滚旧数据面版本。

禁止自动追踪 `latest` 并无校验升级。生产配置必须记录精确控制面和数据面版本。

### 14.3 无损更新 (#61; 覆盖 #51 R14 的"控制面重启带走数据面"与 R19 的"kill -9 后孤儿占端口")

受管 Mihomo (非 `--mihomo-external`) 的数据面比控制面活得久:

- Mihomo 在自己的会话里 (`setsid`), 日志写文件而不是控制面的管道; systemd 用户单元用 `KillMode=process`。
  所以 hx-pxyd 的重启, 崩溃, `kill -9`, run.sh 的 Ctrl+C 都不碰 Mihomo, TUN 与已有连接都在。
- 拉起后写 `<runtimeDir>/mihomo.pid` (`pid`, `start_time`, `binary`, `version`, `config`)。下一个 hx-pxyd 构造
  Manager 时核对 pid 存活, start_time 相同, `/proc/<pid>/exe` 是记录的二进制, 控制 socket 应答 `GET /version`,
  才接管 (`/api/v1/dataplane/status.adopted=true`); 首次 Apply 走 `PUT /configs` 热重载, 端口预检把它的端口当作自己的。
  记录丢失时 (旧版本被 kill -9) 只接管命令行正好是 `-d <runtimeDir> -f <active.yaml>` 的 mihomo。记录无效就删掉,
  照旧拉起。
- hx-pxyd 退出默认留下 Mihomo。只有数据目录里有停止标记 `dataplane.stop-on-exit` 时才连 Mihomo 一起停, 停后删
  标记与记录; 写标记的是 Qt 托盘「退出」, 「启用 TUN 权限」, 客户端单元在注销 / 关机时的 `ExecStop`
  (用户管理器为 `stopping` 时才写, `docs/CLIENT.md` §14), 以及 `run.sh --stop-dataplane`。启动时
  残留的标记作废。
- 配置变更 (规则, 订阅, 监听, 组) 一律热重载, 已建立的连接留在原进程。
- 换 Mihomo 二进制: 接管时记录的二进制路径或版本与当前不同, 或可执行文件已被替换, `pending_restart` 记为
  `binary_updated`; 看护每个 tick 读 `GET /connections`, 连接数为 0 或超过 `--mihomo-drain-timeout`
  (`HX_PXY_MIHOMO_DRAIN_TIMEOUT`, 默认 10m, 0 到 24h) 后才用新二进制重启。Mihomo 不能把监听 fd (SCM_RIGHTS /
  SO_REUSEPORT) 或 TUN 交给另一个进程, 而 AGENTS.md §1 不允许自己写数据转发, 所以这是在不改上游时的诚实做法:
  排空超时后仍开着的连接会断, TUN 会重建。
- 排空的所有权 (#93): 从这个数据目录拉起的每个 Mihomo 任何时刻都有所有者, 不因 hx-pxyd 重启而孤儿化。
  - 带 setcap 能力 (TUN) 的 Mihomo 不可 dump, 同用户也读不了 `/proc/<pid>/exe`; 此时改用 pid + start_time +
    命令行 (`-d <runtimeDir> -f <active.yaml>`) 认它, 不再删记录另起一个。#93 之前正是这样每次重启多留一个旧 Mihomo。
  - 排空开始时间写进 `mihomo.pid` (`drain_reason`, `drain_since`): 排空中重启 hx-pxyd, 下一个按剩余时间继续,
    反复重启不会把截止时间无限推后。
  - 除接管的那一个外, 仍活着的同数据目录 Mihomo 都是"排空中", 记在 `<runtimeDir>/mihomo.draining.json`
    (`pid`, `start_time` 防 pid 复用, `deadline`)。它们的控制 socket 已被后来者占用, 数不了连接, 只能服务到截止时间。
    下一个 hx-pxyd 启动时重新接管记录里的 (保留原截止时间, 已过期的立即停), 扫描到无人认领的 (旧版本留下的)
    给一个完整排空超时并记入; 看护每个 tick 与每次 Apply 停掉过期的 (SIGTERM, 5s 后 SIGKILL), 只在 pid 与
    start_time 仍匹配且非僵尸时发信号。`/api/v1/dataplane/status.draining_pids` 列出它们。
  - 不允许"忘掉"一个还活着的 Mihomo: 拉起新进程时旧的仍在, 或退出监视出错, 都转入排空集合而不是丢弃。
  - 带停止标记的退出连排空中的一起停; 不带标记的退出保留记录给下一个 hx-pxyd。全程不新增 goroutine, 存活靠读 `/proc`。
- 只在 Linux 上接管 (`/proc`, pidfd); 其他平台不接管。

### 14.4 控制面重启无感 (#108)

数据面不动之后, 重启 hx-pxyd 本身也要近乎瞬时, 用户看不出来:

- 关闭不被长流拖住: `http.Server.Shutdown` 不取消请求 context, 所以 `RegisterOnShutdown` 注册的
  `api.Server.BeginShutdown` 结束全部长流。`/api/v1/events` 与 `/client/events` 先发 `event: restarting`
  (`docs/CLIENT_API.md` §4), 其他长流直接结束; 普通请求照旧等它正常结束, 15 s 只是上限。开着两条事件流时
  Shutdown 从 15.0 s 降到毫秒级。
- 重启不碰系统代理: `clientprofile.Service.Shutdown` 只在停止标记 `dataplane.stop-on-exit` 存在时还原系统代理,
  与 Mihomo 的去留一致 (没有标记时 Mihomo 继续服务 mixed 端口, 代理仍然有效)。崩溃或 kill 不经过这里, 照旧由
  `Startup` (开关为关时按恢复记录还原) 与 `FollowDataPlane` (没有数据面在服务时还原) 兜底。
- 启动期间也有回答: `net.Listen` 之后立即 Serve 一个最小 mux (`/health/live` 200, `/health/ready` 503
  `{"status":"not_ready","reason":"starting"}`, 其他 503 `starting` 加 `Retry-After: 1`), 初始化完成后原子换成完整
  handler。以前连接在 backlog 里没有回应, 客户端 1.5 s 探测超时。之后若设了 `NOTIFY_SOCKET`, 发 `sd_notify READY=1`
  (标准库实现, 无新依赖; 启动时从环境里取走, 子进程不继承)。客户端 systemd 用户单元为 `Type=notify`, 所以
  `systemctl --user restart` 返回时 API 已可用; 初始化失败的进程照旧退出, 由 `Restart=on-failure` 处理。服务端
  `hx-pxy.service` 仍是 `Type=simple` (通知被忽略)。
- 统一入口的用量不丢: 以前 `Serve` 里的 `group.Wait` 在 goroutine 里, main 不等它; relay 只随空闲超时结束,
  最后一次 `Flush` 与 `database.Close` 赛跑, 而进程退出时还开着的 relay 未满 256 KiB 的那段字节根本没记。现在
  Start 的 context 结束时关闭全部客户端与上游连接 (`context.AfterFunc`), 每个 pump 返回时记账; `Service.Wait`
  等 Serve 返回与在跑的出口探测 (各有 5 s 上限), 再 Flush 一次 (5 s 上限)。cmd/hx-pxyd 在 `database.Close` 之后
  注册调用 Wait 的 defer, 所以它先于关库执行。已建立的 relay 仍会断, 跨重启存活要 1.5 的监听交接与排空。

---

## 15. 测试矩阵

### 15.1 单元测试

- 节点指纹稳定性和碰撞边界。
- 订阅解析失败保留旧快照。
- 规则流水线顺序、错误隔离和追踪。
- 代理组依赖环检测。
- 配置编译稳定输出。
- 指标过期和评分缺失策略。
- 告警去重、冷却和恢复。
- 统计 counter reset。

### 15.2 集成测试

- SQLite 迁移、WAL、备份和恢复。
- Mihomo 候选配置验证、Apply 和 Rollback。
- Listener 端口冲突。
- 数据面 External Controller 断连重连。
- SMTP 测试服务器。
- 固定前缀 Edge Relay 的 WebSocket Upgrade、Host/Path 路由、未知路径和双向字节转发。
- 反向代理 WebSocket / gRPC。

### 15.3 端到端测试

- 导入真实格式订阅并生成代理组。
- HTTP CONNECT 和 SOCKS5 访问测试目标。
- Sticky Session 在节点健康时保持稳定、失效时切换。
- DIRECT 出口显示服务器公网 IP。
- Clash / V2RayN / sing-box 导出订阅可导入。
- 雷池 443 -> HX `/__hx-proxy__/` Edge Relay -> 本地 WS Listener。
- 服务器重启后所有端口和策略恢复。

### 15.4 故障注入

- 刷新中断电。
- 配置写入前后进程被 kill -9。
- 数据面连续崩溃。
- SQLite 锁竞争和磁盘满。
- DNS 故障和订阅源超时。
- 质量服务返回异常数据。
- 系统时间跳变。

---

## 16. 发布检查表

- [ ] 安装脚本在干净 Debian / Ubuntu VM 上成功。
- [ ] 升级失败可自动回滚 (软链, 单元, 越过 compat_from 时的数据库; 假 systemctl 下已测, 待真机演练)。
- [ ] systemd enable 后重启服务器自动恢复。
- [ ] 管理端口和 External Controller 未公网暴露。
- [ ] 所有秘密日志脱敏测试通过。
- [ ] 数据库备份已真实恢复验证。
- [ ] 订阅失败不会清空节点。
- [ ] 配置失败不会中断上一版代理。
- [ ] Cloudflare / 雷池兼容边界已在 UI 和文档提示。
- [x] 30 天统计清理和聚合测试通过。
- [ ] CPU、RSS、连接数和吞吐基准报告已归档。
- [ ] 至少完成一次控制面崩溃、数据面崩溃和整机重启演练。

## 网络操作与日志保留

网络修复限显式 IPv4 转发开关，要求确认、认证及浏览器 2FA，命令有超时且串行执行。
TUN 权限 drop-in 不随安装自动启用；应用失败保留既有回滚机制。
生产日志使用独立 journald namespace 保留 30 天，不全局清理共享 journal。
文件日志按大小/年龄轮转并定时清理，保护当前实例和其他存活 socket。
范围、部署与无法自动消除的其他 TUN 干扰见 [网络运维](NETWORK_OPERATIONS.md)。

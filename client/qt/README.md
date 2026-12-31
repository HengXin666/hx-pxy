# hx-pxy-client (Qt6)

Linux 桌面客户端, 取代 Clash Verge Rev。它只是 hx-pxyd (`HX_PXY_PROFILE=client`) 的前端, 走
[`docs/CLIENT_API.md`](../../docs/CLIENT_API.md) 的 REST + SSE; 代理状态都在守护进程里, 与 Web 控制台同步。
设计取舍见 `.agents/notes/implemented/feature/2026-12-19-qt-desktop-client.md`。

界面组件全部来自共用组件库 [HX-UI-Qt](https://github.com/HengXin666/HX-UI-Qt) (`import HxUi`: 无边框窗口与侧栏,
卡片, 图表, 节点网格, 表格, 编辑器, 对话框, 自更新器); 本目录只有页面与几个组合视图 (`qml/`)。缺组件时先加进
HX-UI-Qt 再用, 不在这里拷贝 (`.agents/notes/implemented/feature/2026-12-19-client-ui-hx-ui-qt.md`)。

- 托盘: 图标上每秒画上下行速率; 菜单切模式, 系统代理, TUN (不可用时写明原因), 每个手动组的节点,
  复制 `export http_proxy=...`, 「退出」(关掉系统代理与 TUN, 停止客户端托管的守护进程, 再退出)
- 页面 (侧栏一行一个板块, 板块内多页用上方标签切换; 分 常用 / 高级 两组, 高级默认收起; 每页的「这是什么」与术语对照见 `docs/CLIENT.md` §15): 概览 (首次使用清单, 速率图, 当前节点, 出口 IP, 代理开关, 订阅, 代理内核, 端口) / 代理 / 网站测试 / 订阅 (订阅卡片, 增强层编辑, 从 Clash Verge 导入, 拖入文件或订阅链接) / 连接 / 拓扑 / 规则 /
  日志 / 设置 / 节点 (节点池与住宅渠道, 供应商) / 出口 (代理组, 出站网卡, 站点别名) / 中转 (代理服务的局域网开关与复制, 共享入口, 统一入口租户与槽位) / 服务器 (远程 hx-pxyd 的状态灯, 版本,
  数据面, 今日流量; HTTPS + API Key 或 SSH 隧道登记; 「切换到此服务器」把节点, 出口, 中转页换到远程, 顶部横幅「返回本机」,
  远程时隐藏代理与流量两组; 每台远程可「系统更新」(确认后让它自装新版本, 轮询到版本号变化) 与「打开终端」) / 终端 (只在管理远程时出现:
  远程的 shell, 先输入远程自己的 2FA 验证码, 断线自动重连回原目录, 见下文「远程终端」) / 端口映射 (本机 hx-pxyd 替你跑的 SSH 本地转发 `ssh -N -L`: 状态灯 (运行中 / 连接中 / 失败带 ssh 最后一行错误与重试时间 / 已关闭),
  本机地址可复制, 远端地址与经过的 SSH 主机, 开关, 立即重启, 新建 / 编辑, 删除, 已接管的可「交还」给原 systemd 单元; 发现手写的 `ssh -L` systemd 用户单元时
  顶部横幅「一键接管」, 结果与回滚原因写在横幅里; 状态经 SSE `forwards` 实时更新, 只在本机时出现); 页面第一次打开时才加载, 切换时淡入
  (`--page n` 的 n 见 `--help`, 拓扑 7, 测试 8, 节点 9, 出口 10, 中转 11, 服务器 12, 终端 13, 端口映射 14)
- 关闭主窗口 (X, Alt+F4, Ctrl+W) 只是藏到托盘, 第一次会弹一次通知「HX-Pxy 仍在托盘运行, 右键「退出」可停止代理并恢复网络」;
  没有系统托盘时关窗口就等于「退出」。再次启动程序会唤起已有窗口 (单实例)

## 依赖

Arch Linux:

```sh
sudo pacman -S --needed qt6-base qt6-declarative qt6-svg qt6-websockets cmake ninja
# CJK 与 emoji 节点名: noto-fonts-cjk noto-fonts-emoji
```

Qt ≥ 6.8 (Arch 当前 6.12; CI / 本仓库开发容器是 Debian 的 6.8.2)。Debian/Ubuntu:
`qt6-base-dev qt6-declarative-dev qt6-websockets-dev qml6-module-qtquick{,-controls,-layouts,-shapes,-window} qml6-module-qtqml-workerscript`。
Qt WebSockets 只给远程终端用 (守护进程唯一的双向流); CI 的 `install-qt-action` 里它是附加模块 `qtwebsockets`。

## 构建与运行

CMake 用 FetchContent 拉 HX-UI-Qt 的固定标签 (`GIT_TAG v0.17.0`)。本地开发 (或离线) 指向一个 checkout:

```sh
cmake -S client/qt -B build/qt -G Ninja -DFETCHCONTENT_SOURCE_DIR_HXUIQT=$HOME/code/HX-UI-Qt   # 不加则从 GitHub 拉
cmake --build build/qt
./build/qt/hx-pxy-client            # --hidden 只进托盘, --page 3 打开连接页, --theme dark|light
```

构建目录别放在 JuiceFS 等网络文件系统上 (开发容器里用 `/tmp`), 内存小的机器用 `-j2`。

连接哪里:

| 设置 | 顺序 |
|---|---|
| 地址 | `HX_PXY_URL` > 设置页 > `http://127.0.0.1:19090` |
| 令牌 | `HX_PXY_CLIENT_TOKEN_FILE` > 设置页 > `~/.local/share/hx-pxy/client-token` > `$HX_PXY_DATA_DIR/client-token` |

界面偏好存在 `~/.config/HX/hx-pxy-client.conf`; 「登录时启动」写 `~/.config/autostart/hx-pxy-client.desktop`
(以 `--hidden` 启动), 默认开启: 第一次运行 (配置里没有 `autostart/decided`) 时打开并记下, 之后在设置页关掉就一直关着。没有设置地址时, 还可能连到内置守护进程, 见「内置守护进程」。

## 对着 mock 开发

`mock/` 是契约的内存实现 (只用标准库): 中文组与节点, 2000 条滚动的连接, 每秒流量, revision 与
409, 增强文本含 `INVALID` 时 422, 令牌鉴权。

```sh
go run ./client/qt/mock -addr 127.0.0.1:19190 -token-file /tmp/hx-pxy-mock/client-token &   # -version client-v9.9.9 / -schema-newer: 版本横幅
HX_PXY_URL=http://127.0.0.1:19190 HX_PXY_CLIENT_TOKEN_FILE=/tmp/hx-pxy-mock/client-token ./build/qt/hx-pxy-client
```

连接带 `inbound*` (TUN / 混合端口 / 共享入口) 与规则集; `/mock/geoip` (免令牌) 模仿 ip.sb, 用
`HX_PXY_EXIT_IP_URL=http://127.0.0.1:19190/mock/geoip` 让概览的出口 IP 卡查它。 `mock/pool.go` 与 `pool_misc.go` 模仿
节点页与出口页用的服务端路由 (`/api/v1/subscriptions`, `nodes`, `proxy-groups`, `dataplane/status`, `system/network/inspect`,
`routing-rules`, `residential/*`); 新建与配置里的组同名的代理组回 422 `name_conflict`。`mock/relay.go` 模仿中转页的
`listeners` (含共享入口成员与 Docker 入口), `settings`, `docker-access`, `/sub/<token>` 与 `entry/*`; 无认证的监听器开到局域网回 422。`mock/remotes.go` 模仿 `/api/v1/remotes`
(三台远程: 在线, SSH 隧道, 版本过旧) 与它们的 `test`; 在线的远程把透传 `/remotes/{id}/api/...` 交给 mock 自己的服务端路由,
其余回 502 `remote_unreachable`。`mock/terminal.go` 模仿远程终端与系统更新: `remotes/{id}/terminal/session` 只认验证码
`123456`, `terminal/ws` 是最小 RFC 6455 实现的假 shell (`pwd`, `cd`, `ls`, `echo`, `whoami`, `uname`, `clear`, 目录按远程保留),
`POST /mock/terminal/drop` 断开所有终端连接, `POST /mock/terminal/reset` 忘掉会话, 目录与版本; 经透传 `POST system/update` 一秒后
远程版本加一个补丁号。`mock/forwards.go` 模仿端口映射 (`/api/v1/client/forwards` 与 SSE `forwards`): 三条 (运行中, `*.internal` 目标总是失败, 关着),
打开后 1.2 秒到运行中; `import-systemd` 列出两个可接管单元与一个不支持的 (`-D`), 接管时 `pg-tunnel.service` 失败并回滚。`-foreign-tun` 模拟 Verge 的 TUN 还开着 (TUN 不可用 + 概览横幅), `-connections N` 改连接数;
大数据量: `-big-group 6000` 在最前加一个 6000 成员的选择组 `hx-probe` (三分之二不通, 也进 GLOBAL), `-pool 75000` 加三个节点池来源
共 75000 个节点 (大多隔离), 用来量 代理 / 节点 页的切换耗时与委托数, 截图时 stderr 打印每张的 `firstFrame` 与代理页的 `NodeTile` 数。

## 测试

```sh
ctest --test-dir build/qt --output-on-failure
# 含端到端 (Backend 对 mock): 先起 mock, 再
HXPXY_MOCK_URL=http://127.0.0.1:19190 HXPXY_MOCK_TOKEN_FILE=/tmp/hx-pxy-mock/client-token ctest --test-dir build/qt -R backend_live
```

| 测试 | 内容 |
|---|---|
| `api_types` | 各资源的解析 (含 > 2^32 的用量), 错误体两种形式, 路径编码, 令牌查找, 对本地 HTTP 的往返 (Bearer, If-Match, X-HX-Revision, 409) |
| `sse_parser` | 1 到 4096 字节的任意分块, CRLF / CR / 跨块的 `\r\n`, 注释, 多行 data, 700 KB 单事件保持线性, 退避 |
| `connection_model` | diff 只发 删除区间 + 一次 dataChanged + 追加, 不 reset; 持久索引跟随; 排序筛选代理; 2000 行 × 20 tick 的耗时 |
| `tray_icon` | 各尺寸非空, 文字不出界, 深浅面板的明暗, HiDPI, 速率格式 |
| `models_misc` | 代理组原地更新, 日志环形缓冲与批量, 配置角色, 流量窗口, autostart 条目 |
| `daemon_launcher` | 选后端 (地址覆盖不启动, 服务端形态不误用), 启动环境与 systemd 单元, systemd / 脱离进程两条路径, 退出时停止, pkexec setcap (Mihomo 已有能力时只授权并重启 hx-pxyd), bundle 变了重启后等就绪才 ready, 按版本不降级 (replaceRule, schema_newer 不替换) |
| `handover` | 交接文件 (页面, 隐藏, 窗口, 远程目标) 往返, 只读一次, 过期与损坏作废, 自更新重启保留 `--hidden` 去掉 `--page` |
| `single_instance` | 单实例协议 v2: 新 build 接管, 同 build 只拉起, 旧版不替换新版, `--replace`; 真实 local socket 上的握手, v1 对端 (不回复) 与 SO_PEERCRED |
| `soft_restart` | 守护进程发 `restarting` 后保留状态, 250 ms 快速重连; 8 秒仍未回来才清空 |
| `autostart_default` | 登录时启动默认开启只做一次, 设置页关掉后重启仍关 |
| `window_close` | 关窗口: 有托盘藏到托盘 (第一次带通知, 记在设置里), 没托盘等于退出 |
| `daemon_ownership` | 客户端托管 (#87): 19090 空闲时占用它, 从 19390 迁回, 被占用才退到 19390, 托管 / 外部实例的标注, 横幅重试重新拉起单元, 单元的 ExecStop 只在注销 / 关机时写停止标记, `$` 与 `%` 的转义 |
| `round2` | 节点排序与隐藏超时节点, 折叠的规则表 (保留展开组, 丢弃过期应答, 搜索展开命中), 网速测试事件, KDE 小部件安装器的升级 → 安装 |
| `client021` | 流式真延迟 (并发上限, 边测边出, 取消, 致命应答), 流量拆分 (直连 / 代理 / 拒绝的序列与合计), 连接分类与筛选, 隐藏的代理组 |
| `c4_brands_filter` | 节点筛选语法 (文本, 或, 正则, 延迟上下限与状态, 类型, udp, 取反), 主机 / 规则 / 名称的品牌匹配与缓存, 节点标记, 单节点转圈, 跨组共享的测速预算 |
| `topology` | 连接折成 入口 → 规则 → 代理组 → 出口, 连线求和, 入口按 TUN / 端口 / 监听器 / 进程命名, 三种度量, 只在可见且有变化时重建, 2000 条的耗时 |
| `exit_ip` | 出口 IP 经混合端口 (本地 QTcpServer 作 HTTP 代理) 查询, ip.sb 与 ip-api 两种返回, 错误与超时, 打码 |
| `site_test` | 测试页: 本地 QTcpServer 扮演服务器 / HTTP 代理 —— 可达, 拒绝, 超时, HEAD 405 退回 GET, 经代理, 无代理端口, 并发上限, 取消保留旧结果, 测试项的增删改排序与持久化 |
| `server_nodes` | 节点池的行与原地刷新, 来源行带总数 / 可用 / 隔离 (旧守护进程无计数时为 -1), 分页追加, SSH 表单生成的 inline 源 |
| `big_groups` | 机主规模的组 (6235 / 6217 / 2199 / 1537 …): 解析, 首次建模, 原地更新的耗时 (只打印), 大组不自动展开, `rowOf` 供 定位 滚到当前节点 |
| `exit_page` | 出口页: 代理组的来源 / 串联 / 并联 / 检测文案, 成员换成节点名且刷新不丢, 新建与启停的请求体, 与配置重名本地拒绝, 站点别名与只改一项的请求体, 出站网卡; 住宅供应商与渠道的文案 |
| `relay_page` | 中转页: 服务行 (组或钉死节点, 地址, 局域网开关为何锁定), 只改绑定地址的请求体, 无认证时本地拒绝且不发请求, 带分享凭据的 `export` / Docker / Clash 复制, 共享入口的用户名与只改绑定的设置体; 统一入口租户, 槽位, 新密码示例, 未启用 (404); 设了 mock 环境变量时对 mock 跑一遍局域网开关, Docker, 令牌重置, 换槽位 |
| `remotes_page` | 服务器页: 远程行 (状态灯, 地址, 数据面, 今日流量, 掩码 Key, 行里不带 Key), 各失败 code 的文案, 添加表单的校验与请求体, 目标切换只把服务端页挪到 `/api/v1/remotes/{id}/api` 而登记留在本机, 本机令牌不发给远程; 设了 mock 环境变量时对 mock 跑测试, 切换, 经透传读中转页, 添加与删除; 设了 `HXPXY_REMOTES_URL` / `HXPXY_REMOTES_TOKEN_FILE` (真实 hx-pxyd 与它的 API Key, 已登记至少一台可达远程) 时切到真实远程并经守护进程列出节点 |
| `forwards_page` | 端口映射页: 行 (状态与文案, ssh 错误行与纳秒时间的重试时刻, IPv6 地址), 表单校验与请求体, 开关的 PUT 带全部字段, 错误 code 的文案, 可接管单元的筛选与接管结果 (回滚), 原地更新与 SSE 事件 (`state` 只把 revision 往前推); 对本地 QTcpServer: 写带 If-Match, 409 后 revision 前移并重新拉取, 开关停在守护进程的值, 重启与扫描不带 If-Match; 设了 mock 环境变量时对 mock 跑 实时流, 新建到运行中, 本机端口冲突, 接管 (一条回滚) |
| `remote_terminal` | 终端页: 行式渲染 (退格, `ESC[K` / `P` / `@` 等行编辑序列, Tab 只移光标, 颜色与 OSC 丢弃, 跨块的 UTF-8 与转义, 清屏, 通知行, 行数上限), WebSocket 地址, 状态与验证应答 → 输入验证码 / 失败 / 连接; 设了 mock 环境变量时对 mock 跑 错码 → 正确码, 命令与目录回报, 断线自动重连回原目录, 忘记会话后重新要码, 远程系统更新后版本 1.9.0 → 1.9.1 |
| `backend_live` | 模式往返, 过期 revision 被拒并刷新, 选节点, 422 内联且不保存, 连接只在需要时订阅, 整组测速, 导入, 删除使用中配置被拒 |

## 远程终端

终端页是**行式**的, 不是终端仿真器 (`src/models/terminal_buffer.h`): 只把 shell 行编辑用到的 `\r`, 退格, Tab 与 `ESC[` C D G K P @,
2J 作用在最后一行, 颜色, 标题, 光标寻址等转义一律丢弃, 所以 vim, top, less 这类全屏程序不显示 (用 SSH)。输入行按 Enter 整行发送;
Tab 把已输入的部分连同制表符发给远程, 由远程 shell 补全并回显; Ctrl+C 发 `^C`, 空行时 Ctrl+D 发 EOF, ↑ ↓ 翻远程 shell 的历史;
远程关闭回显 (密码提示) 时输入框变成密码框。验证码交给本机守护进程, 它向远程换会话并只在内存保管, 客户端始终只用本机令牌;
断线后按 1 s 起翻倍到 15 s 退避重连, 每次先查状态, 会话过期就回到输入验证码。协议见 `docs/CLIENT_API.md` §7.4,
取舍见 `.agents/notes/implemented/feature/2026-12-20-remote-terminal.md`。

## 截图 (界面检查)

```sh
HX_PXY_URL=... HX_PXY_CLIENT_TOKEN_FILE=... xvfb-run -a ./build/qt/hx-pxy-client \
    --screenshot-dir shots --screenshot-all   # 可选 --screenshot-pages overview,proxies --screenshot-themes dark --screenshot-prefix x-
```

`proxies` 展开所有组, `proxies-folded` 全部收起, `proxies-big` 只展开最大的组, `nodes-open` 展开最大的来源 (配 mock 的 `-big-group` / `-pool` 量大组);
`overview-guide` 显示概览的首次使用清单 (只勾第一步); `overview-checkup` 打开一键诊断 (mock 里一个订阅回 403, 41 个监听器被扣下); `overview-hover` 把速率图的悬停提示钉住; `terminal-code` 与 `terminal` 先切换到第一台远程, 前者让守护进程忘掉 2FA 会话停在验证码,
后者用 mock 的验证码 `123456` 打开并执行几条命令 (所以这两张只在 mock 上有意义)。
用 `xvfb-run` (xcb + OpenGL, 无 GPU 时 Mesa llvmpipe), 别用 `QT_QPA_PLATFORM=offscreen`: 后者是软件场景图, 它画
`Shape` (HX-UI-Qt 的每个 Icon) 时不按 Flickable / ListView 裁剪且留下残影, 截图底边会多出几个图标 (运行时会警告)。

等到有数据后依次切换每一页 (含节点右键菜单, 增强编辑器的编译错误与导入结果), 深浅两套各截一张, 另存 22/24/32 px
的托盘图标样例, 然后退出。

自更新器 (`HxUpdater`) 的测试在 HX-UI-Qt 的 `tst_updater` 里; 这里的配置见 `src/main.cpp`。

## 打包与安装 (AppImage)

发布形态是一个 `HX-Pxy-<version>-x86_64.AppImage`, 和 `/home/hx/Apps/` 里的其他应用一样装与自更新。
里面有客户端, `hx-pxyd` (client 形态) 和固定版本的 Mihomo (`packaging/bundle.lock`)。设计取舍见
`.agents/notes/implemented/feature/2026-12-19-client-appimage.md`。

版本只改 `CMakeLists.txt` 的 `project(hx-pxy-client VERSION x.y.z)`。发布: 推标签 `client-vx.y.z`
(或手动运行 `client-release` 工作流并填同一版本), CI (`.github/workflows/client-release.yml`, ubuntu-24.04,
Qt 6.8) 跑单测, 打包, `--version` 冒烟, 然后建 Release 附上 AppImage 与 `SHA256SUMS`; 这个 Release 不标 latest,
服务端的 `install.sh` 不受影响。

本地打包 (x86_64 机器, 需要 Go, Qt 6.8+, cmake, ninja, curl):

```sh
client/qt/packaging/build-appimage.sh            # -> dist/HX-Pxy-<version>-x86_64.AppImage + dist/SHA256SUMS
HXPXY_APPIMAGE_ARCH=aarch64 client/qt/packaging/build-appimage.sh   # arm64 机器上验证脚本 (不发布)
```

linuxdeploy, linuxdeploy-plugin-qt, appimagetool 与 Mihomo 都按 `bundle.lock` 的版本下载并校验 sha256
(缓存在 `build/appimage/tools`, 可用 `HXPXY_APPIMAGE_TOOLS` 换位置); Qt 取 `QMAKE`, `$QT_ROOT_DIR/bin/qmake` 或 PATH 上的 qmake。

安装:

```sh
client/qt/packaging/install-local.sh dist/HX-Pxy-0.3.11-x86_64.AppImage   # --apps-dir 或 HX_APPS_DIR, 默认 ~/Apps
```

它把文件放进 `~/Apps`, 建稳定入口 `~/Apps/HX-Pxy.AppImage` (软链), 写 `~/.local/share/applications/hx-pxy.desktop`
(Exec 指向软链) 和 `~/.local/share/icons/hicolor/*/apps/hx-pxy.png`, 并把已有的自启动项改指软链。

### 内置守护进程

启动时 (截图模式除外) 客户端这样找后端:

| 情况 | 结果 |
|---|---|
| 设了 `HX_PXY_URL`, 或设置页填了别的地址 | 只用它, 不启动任何东西 (外部实例, 不受客户端管理) |
| `127.0.0.1:19090` 是客户端自己的守护进程 (`client_token_file` 在下面的数据目录里) | 用它 (由客户端托管) |
| `127.0.0.1:19090` 是别的含客户端层的 hx-pxyd | 用它 (外部实例, 不受客户端管理) |
| 19090 空闲 | 启动内置守护进程于 `127.0.0.1:19090`; 上次还在 19390 的会改写单元并无损重启到 19090 |
| 19090 被服务端形态的 hx-pxyd 或别的程序占用 | 退到 `127.0.0.1:19390` |

设置页的连接行与未连接横幅写明是「由客户端托管」还是「外部实例 (不受客户端管理)」; 托管时横幅的「启动并重试」
会在单元没在跑时重新启动它 (`reset-failed` + `restart`), 再重连。

内置守护进程的数据在 `$XDG_DATA_HOME/hx-pxy-client` (默认 `~/.local/share/hx-pxy-client`): `bin/hx-pxyd` 与
`bin/mihomo` 是从 AppImage 复制出来的稳定副本, `client-token` 是令牌。有 systemd --user 时它是
`hx-pxy-client-daemon.service` (`journalctl --user -u hx-pxy-client-daemon` 看日志), 否则是脱离的进程
(日志 `hx-pxyd.log`)。关掉窗口只是藏到托盘, 它继续跑; 托盘「退出」会关掉系统代理与 TUN 并停止它。
注销或关机时 (用户的 systemd 管理器进入 `stopping`), 单元的 `ExecStop` 写停止标记, hx-pxyd 退出时连 Mihomo 一起停,
系统代理与 TUN 随之还原; 普通的 `systemctl --user restart` (无损更新) 不写, Mihomo 继续服务。
`HX_PXY_BUNDLE_DIR=<含 hx-pxyd 与 mihomo 的目录>` 可在源码构建里试这条路径。

TUN 需要 Mihomo 有 CAP_NET_ADMIN: TUN 显示「没有 CAP_NET_ADMIN」时, 托盘或设置页底部点「启用 TUN 权限」,
会运行一次 `pkexec setcap cap_net_admin,cap_net_bind_service=+ep ~/.local/share/hx-pxy-client/bin/mihomo`
并重启守护进程 (家目录挂载为 nosuid 时无效)。

### 自更新

设置页顶部显示版本与更新状态 (HX-UI-Qt 的 `HxUpdater` 与 `UpdateStatus`); 启动 20 秒后检查 (一天最多一次), 也可手动「检查更新」。它列出本仓库的 Release,
取最新的 `client-v*` 正式版, 下载 AppImage 并按 `SHA256SUMS` 校验, 新文件放在旧文件旁边 (旧的留一份在同目录的 `.old/`),
`HX-Pxy.AppImage` 软链与 .desktop 跟着改; 「立即重启」只换界面, 代理不断。只在以 AppImage 运行且目录可写时可用。
`HX_PXY_UPDATE_URL` 可指向假的 Release (测试), `GITHUB_TOKEN` 避开未登录每小时 60 次的限制。偏好存在
`~/.config/HX/hx-pxy-client.conf` 的 `[update]`。

## 主题

颜色, 圆角与字号来自 HX-UI-Qt 的 `Theme` (由 HX-UI 令牌生成), 品牌色是 HX-UI 默认的靛蓝, 下载用青色 (`Theme.chart2`),
与托盘图标一致。默认跟随系统深浅色, 设置页或标题栏的按钮可固定。

## 目录

```
src/api/      ApiClient, SSE 解析与事件流, 令牌查找, typed payloads
src/core/     Backend (给 QML 的唯一对象) 与写操作, 状态, 设置, 自启动, 格式化, 错误文案
src/models/   代理组 / 节点 / 连接 (+ 排序筛选) / 日志 / 规则 / 配置 / 流量窗口
src/tray/     托盘图标渲染与菜单
src/app/      单实例, 截图模式
src/daemon/   选后端与内置守护进程 (systemd --user / 脱离进程, 启用 TUN 权限)
packaging/    AppImage 构建脚本, AppRun, .desktop, bundle.lock, install-local.sh
assets/icons/ 应用图标 (窗口, 托盘离线时, .desktop, .DirIcon)
qml/          页面与组合视图 (通用组件来自 HX-UI-Qt)
mock/         契约的内存实现 (go run ./client/qt/mock)
tests/        Qt Test
```

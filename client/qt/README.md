# hx-pxy-client (Qt6)

Linux 桌面客户端, 取代 Clash Verge Rev。它只是 hx-pxyd (`HX_PXY_PROFILE=client`) 的前端, 走
[`docs/CLIENT_API.md`](../../docs/CLIENT_API.md) 的 REST + SSE; 代理状态都在守护进程里, 与 Web 控制台同步。
设计取舍见 `.agents/notes/implemented/feature/2026-12-19-qt-desktop-client.md`。

- 托盘: 图标上每秒画上下行速率; 菜单切模式, 系统代理, TUN (不可用时写明原因), 每个手动组的节点,
  复制 `export http_proxy=...`, 「退出 (还原代理)」与「关闭界面」
- 页面: 概览 / 代理 / 配置 (订阅, 增强层编辑, 从 Clash Verge 导入) / 连接 / 规则 / 日志 / 设置
- 关闭主窗口只是藏到托盘; 再次启动程序会唤起已有窗口 (单实例)

## 依赖

Arch Linux:

```sh
sudo pacman -S --needed qt6-base qt6-declarative qt6-svg cmake ninja
# CJK 与 emoji 节点名: noto-fonts-cjk noto-fonts-emoji
```

Qt ≥ 6.8 (Arch 当前 6.12; CI / 本仓库开发容器是 Debian 的 6.8.2)。Debian/Ubuntu:
`qt6-base-dev qt6-declarative-dev qml6-module-qtquick{,-controls,-layouts,-shapes,-window} qml6-module-qtqml-workerscript`。

## 构建与运行

```sh
cmake -S client/qt -B build/qt -G Ninja
cmake --build build/qt
./build/qt/hx-pxy-client            # --hidden 只进托盘, --page 3 打开连接页, --theme dark|light
```

连接哪里:

| 设置 | 顺序 |
|---|---|
| 地址 | `HX_PXY_URL` > 设置页 > `http://127.0.0.1:19090` |
| 令牌 | `HX_PXY_CLIENT_TOKEN_FILE` > 设置页 > `~/.local/share/hx-pxy/client-token` > `$HX_PXY_DATA_DIR/client-token` |

界面偏好存在 `~/.config/HX/hx-pxy-client.conf`; 「登录时启动」写 `~/.config/autostart/hx-pxy-client.desktop`
(以 `--hidden` 启动)。没有设置地址时, 还可能连到内置守护进程, 见「内置守护进程」。

## 对着 mock 开发

`mock/mockserver.go` 是契约的内存实现 (只用标准库): 中文组与节点, 2000 条滚动的连接, 每秒流量, revision 与
409, 增强文本含 `INVALID` 时 422, 令牌鉴权。

```sh
go run client/qt/mock/mockserver.go -addr 127.0.0.1:19190 -token-file /tmp/hx-pxy-mock/client-token &
HX_PXY_URL=http://127.0.0.1:19190 HX_PXY_CLIENT_TOKEN_FILE=/tmp/hx-pxy-mock/client-token ./build/qt/hx-pxy-client
```

`-foreign-tun` 模拟 Verge 的 TUN 还开着 (TUN 不可用 + 概览横幅), `-connections N` 改连接数。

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
| `updater` | 假 Release 上的检查与安装: 新版本装好且软链 / .desktop 改指, 校验不符丢弃, 同版本为最新, `client-v` 前缀 (跳过服务端标签与预发布), 缺资产 |
| `daemon_launcher` | 选后端 (地址覆盖不启动, 服务端形态不误用), 启动环境与 systemd 单元, systemd / 脱离进程两条路径, 退出时停止, pkexec setcap |
| `backend_live` | 模式往返, 过期 revision 被拒并刷新, 选节点, 422 内联且不保存, 连接只在需要时订阅, 整组测速, 导入, 删除使用中配置被拒 |

## 截图 (界面检查)

```sh
HX_PXY_URL=... HX_PXY_CLIENT_TOKEN_FILE=... xvfb-run -a ./build/qt/hx-pxy-client \
    --screenshot-dir shots --screenshot-all   # 可选 --screenshot-pages overview,proxies --screenshot-themes dark --screenshot-prefix x-
```

等到有数据后依次切换每一页 (含增强编辑器的编译错误与导入结果), 深浅两套各截一张, 另存 22/24/32 px 的托盘图标样例, 然后退出。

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
client/qt/packaging/install-local.sh dist/HX-Pxy-0.1.0-x86_64.AppImage   # --apps-dir 或 HX_APPS_DIR, 默认 ~/Apps
```

它把文件放进 `~/Apps`, 建稳定入口 `~/Apps/HX-Pxy.AppImage` (软链), 写 `~/.local/share/applications/hx-pxy.desktop`
(Exec 指向软链) 和 `~/.local/share/icons/hicolor/*/apps/hx-pxy.png`, 并把已有的自启动项改指软链。

### 内置守护进程

启动时 (截图模式除外) 客户端这样找后端:

| 情况 | 结果 |
|---|---|
| 设了 `HX_PXY_URL`, 或设置页填了地址 | 只用它, 不启动任何东西 |
| `127.0.0.1:19090` 是 client 形态的 hx-pxyd | 用它 |
| 19090 没有响应, 或是服务端形态 (`/api/v1/client/*` 404) | 启动内置守护进程于 `127.0.0.1:19390` |

内置守护进程的数据在 `$XDG_DATA_HOME/hx-pxy-client` (默认 `~/.local/share/hx-pxy-client`): `bin/hx-pxyd` 与
`bin/mihomo` 是从 AppImage 复制出来的稳定副本, `client-token` 是令牌。有 systemd --user 时它是
`hx-pxy-client-daemon.service` (`journalctl --user -u hx-pxy-client-daemon` 看日志), 否则是脱离的进程
(日志 `hx-pxyd.log`)。关掉界面它继续跑; 托盘「退出 (还原代理)」会关掉系统代理与 TUN 并停止它。
`HX_PXY_BUNDLE_DIR=<含 hx-pxyd 与 mihomo 的目录>` 可在源码构建里试这条路径。

TUN 需要 Mihomo 有 CAP_NET_ADMIN: TUN 显示「没有 CAP_NET_ADMIN」时, 托盘或设置页底部点「启用 TUN 权限」,
会运行一次 `pkexec setcap cap_net_admin,cap_net_bind_service=+ep ~/.local/share/hx-pxy-client/bin/mihomo`
并重启守护进程 (家目录挂载为 nosuid 时无效)。

### 自更新

设置页底部显示版本与更新状态; 启动 20 秒后检查 (一天最多一次), 也可手动「检查更新」。它列出本仓库的 Release,
取最新的 `client-v*` 正式版, 下载 AppImage 并按 `SHA256SUMS` 校验, 新文件放在旧文件旁边 (旧的留一份隐藏的 `.bak`),
`HX-Pxy.AppImage` 软链与 .desktop 跟着改; 「立即重启」只换界面, 代理不断。只在以 AppImage 运行且目录可写时可用。
`HX_PXY_UPDATE_URL` 可指向假的 Release (测试), `GITHUB_TOKEN` 避开未登录每小时 60 次的限制。偏好存在
`~/.config/HX/hx-pxy-client.conf` 的 `[update]`。

## 主题

`qml/Theme.qml` 由 `tools/gen_theme.py` 从 HX-UI 的令牌导出 (`tools/hx-ui-tokens.json`, 即 HX-UI `dist/tokens.json`) 生成, 不要手改:

```sh
python3 client/qt/tools/gen_theme.py
```

默认跟随系统深浅色 (`Qt.styleHints.colorScheme`), 设置页可固定。

## 目录

```
src/api/      ApiClient, SSE 解析与事件流, 令牌查找, typed payloads
src/core/     Backend (给 QML 的唯一对象) 与写操作, 状态, 设置, 自启动, 格式化, 错误文案
src/models/   代理组 / 节点 / 连接 (+ 排序筛选) / 日志 / 规则 / 配置 / 流量窗口
src/tray/     托盘图标渲染与菜单
src/ui/       SpeedChart (QQuickPaintedItem)
src/app/      单实例, 截图模式
src/daemon/   选后端与内置守护进程 (systemd --user / 脱离进程, 启用 TUN 权限)
src/update/   AppImage 自更新 (待迁到 HX-UI-Qt)
packaging/    AppImage 构建脚本, AppRun, .desktop, bundle.lock, install-local.sh
assets/icons/ 应用图标 (窗口, 托盘离线时, .desktop, .DirIcon)
qml/          页面与组件 (HXLoLi-Studio 的组件写法)
mock/         mockserver.go
tests/        Qt Test
```

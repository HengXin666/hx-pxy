# Agent Note: 桌面客户端发成一个 AppImage, 自带 hx-pxyd 与 Mihomo, 从 GitHub Release 自更新

Status: implemented

Decision-ID: client-appimage

## Code

- `client/qt/src/daemon/launch_plan.cpp`

## Problem

用户的桌面应用都在 `/home/hx/Apps/` 下, 每个是一个 `<Name>-<version>-x86_64.AppImage`, 自己从 GitHub Release
更新 (HXLoLi-Studio, HX-Top)。hx-pxy 客户端要同样装: 一个文件, 不依赖系统 Qt, 也不要求先装好 client 形态的
hx-pxyd 与 Mihomo。同一台机器上往往已经跑着服务端形态的 hx-pxyd (`127.0.0.1:19090`), 它的 `/health/live`
照样回 200, 但没有 `/api/v1/client/*`。同一个仓库的 Release 还发服务端, `install.sh` 用 `releases/latest` 找服务端版本。

## Implementation

- `client/qt/src/daemon/launch_plan.h` (用哪个后端, 内置守护进程的环境与 systemd 单元; 纯函数)
- `client/qt/src/daemon/daemon_launcher.h` (探测, 复制, systemd --user / 脱离进程, 退出时停止, 启用 TUN 权限)
- `client/qt/src/main.cpp` (自更新: HX-UI-Qt 的 `HxUpdater` 的配置, 见 `2026-12-19-client-ui-hx-ui-qt.md`)
- `client/qt/packaging/build-appimage.sh`
- `client/qt/packaging/install-local.sh`
- `.github/workflows/client-release.yml`

## Decision

- 版本只在 `client/qt/CMakeLists.txt` 的 `project(VERSION)`, 生成 `hxpxy_version.h`; 构建脚本读同一处, CI 要求
  标签 `client-v<version>` 与它相等。资产名 `HX-Pxy-<version>-x86_64.AppImage` 加 `SHA256SUMS`, 与 Studio 一致。
- AppImage 里有 `hx-pxy-client`, `hx-pxyd` (CGO_ENABLED=0) 和固定版本的 Mihomo (`packaging/bundle.lock`, 与服务端
  Release 的数据面同版本, amd64 用 compatible 构建, 下载后校验 sha256)。linuxdeploy, plugin-qt, appimagetool 也固定版本并校验。
  还带 `usr/share/hx-pxy/geo/` 下四个固定 sha256 的 geo 数据库, 守护进程启动时补进 Mihomo 运行目录
  (`.agents/notes/implemented/bug-fix/2026-12-20-bundled-geo-data.md`)。
- 启动时选后端 (`decide`): `HX_PXY_URL` 或设置页地址 → 只用它, 绝不启动任何东西; 否则同时探测 19090 与 19390,
  探测是 1.5 s 内 `/health/live` 再加不带令牌的 `/api/v1/client/status` (404 即服务端形态, 不能用);
  19090 是 client 形态就用它; 19390 已有内置守护进程就接着用; 否则启动内置的。
- 内置守护进程: 把 `hx-pxyd` 与 `mihomo` 复制到 `$XDG_DATA_HOME/hx-pxy-client/bin` (AppImage 挂载点每次都变,
  更新后旧挂载消失), 内容不同才替换 (rename, 运行中的进程不受影响, 也只有 Mihomo 真变了才丢 setcap);
  环境 `HX_PXY_PROFILE=client`, `HX_PXY_DATA_DIR`, `HX_PXY_LISTEN=127.0.0.1:19390`, `HX_PXY_MIHOMO`, `HX_PXY_CONFIG`,
  `HX_PXY_TERMINAL=0`。有 systemd --user 就写 `hx-pxy-client-daemon.service` 并 `restart` (只 start, 不 enable:
  登录时由客户端的自启动项拉起), 没有就脱离进程启动并记 pid; 子进程去掉 AppRun 的 `LD_LIBRARY_PATH` 等变量。
  客户端以会话覆盖 (不落盘) 指向 19390 与数据目录里的令牌。
- 「关闭界面」不碰守护进程; 「退出 (还原代理)」先关系统代理与 TUN, 再写停止标记 `dataplane.stop-on-exit` 并停内置
  守护进程 (它退出时连 Mihomo 一起停) —— 只要它是我们的内置守护进程 (本次启动的, 或上次启动后留着的), 外部的
  hx-pxyd 从不停。单元带 `KillMode=process`: 换了二进制的 restart 只重启 hx-pxyd, 新的 hx-pxyd 接管在跑的 Mihomo,
  连接不断 (2026-12-20-lossless-update-adopt-dataplane.md)。
- TUN 需要 Mihomo 有 CAP_NET_ADMIN: `/status` 报 `no_capability` 且后端是内置的时, 托盘与设置页给出一次性的
  「启用 TUN 权限」, 执行 `pkexec setcap cap_net_admin,cap_net_bind_service=+ep <数据目录的 mihomo>` 后写停止标记并
  重启守护进程 (Mihomo 要重新 exec 才拿到能力), 再重连 (重读 `/status`); 从不自动执行。
- 自更新 (HX-UI-Qt 的 `HxUpdater`, 已从客户端的近似拷贝迁出): 查 Release 列表而不是 `releases/latest`,
  取非草稿非预发布的 `client-v*` 中最新的一个 (单个对象形状也接受, 供测试); 下载到同目录 `.part`, 按 SHA256SUMS
  校验, 旧文件移进同目录的 `.old/` (只留一份), 新文件按新版本命名; 同目录的 `HX-Pxy.AppImage` 软链原先指向旧文件时
  改指新文件, 自启动项与菜单项里的旧路径换成新路径; 「立即重启」只换界面, 守护进程与代理不断。
  `HX_PXY_UPDATE_URL` 换成假 Release, `GITHUB_TOKEN` / `GH_TOKEN` 只发给 Release API, 限流时退回网页地址。
- Release 不标 latest (`make_latest: false`), 服务端的 `install.sh` 仍拿到服务端版本。
- `install-local.sh` 装到 `~/Apps` (可配), 建 `HX-Pxy.AppImage` 软链, 写 `hx-pxy.desktop` (Exec 指向软链) 与 hicolor 图标。

## Alternatives considered

- **什么都不做: 用户自己装 Qt, 编译客户端, 另装 client 形态的 hx-pxyd 与 Mihomo。** 最强理由: 零打包代码,
  源码构建已经能跑。否决: 与 `/home/hx/Apps` 里其他应用的装法和更新方式不一致, 每次更新都要手工重来, 也容易连到
  19090 上的服务端形态而一直「未连接」
- **只发客户端, 守护进程由用户另装 (deb / install.sh)。** 最强理由: AppImage 小一半, 守护进程的升级与客户端解耦。
  否决: install.sh 装的是系统级服务端形态; client 形态要用户权限 (系统代理写用户的桌面设置), 再造一个安装器不如随包带
- **守护进程直接从 AppImage 挂载点运行。** 最强理由: 不复制文件。否决: 挂载点每次启动都变, 界面关掉或自更新后挂载消失,
  守护进程与 setcap 都跟着失效
- **用 `releases/latest` 查更新 (与 Studio 完全相同)。** 最强理由: 一次请求, 与 Studio 代码一致。否决: 本仓库的 latest
  是服务端 Release; 客户端 Release 若标 latest 又会让 `install.sh` 装错版本
- **AppImageUpdate / zsync 增量更新。** 最强理由: 下载量小。否决: 多一个运行时依赖, 且与 Studio 的做法和将来 HX-UI-Qt
  的共用更新器不一致
- **启动时自动 setcap。** 最强理由: TUN 开箱即用。否决: 每次启动弹 polkit 授权不可接受, 也不该未经同意提权

## Consequences

- 内置守护进程用 19390, 但 Mihomo 的混合端口等由 client 配置决定 (默认 7897 / 7890), 与本机服务端形态的 Mihomo
  可能冲突, 需要在配置里避开
- 家目录挂载为 nosuid 时文件 capability 不生效, 「启用 TUN 权限」之后 TUN 仍不可用
- 升级 Mihomo (改 bundle.lock) 会替换数据目录的副本, 用户需要再授权一次 TUN
- 更新器的改动在 HX-UI-Qt 里做, Studio 与客户端共用

## Testing

`ctest`: 更新器的测试在 HX-UI-Qt 的 `tst_updater` (新版本被发现并装好, 软链与 .desktop 改指; 校验不符丢弃且旧文件不动;
同版本为已是最新; 别的标签前缀与预发布被跳过; 缺资产报错); 客户端的 `daemon_launcher` 注入进程与探测, 覆盖地址覆盖, 服务端形态
不被误用, 启动环境与单元文本, systemd 与脱离进程两条路径, 退出时停止, pkexec setcap。x86_64 AppImage 由
`client-release.yml` 在 ubuntu-24.04 上构建并跑 `--version` 冒烟; 构建脚本可用 `HXPXY_APPIMAGE_ARCH=aarch64` 在 arm64 上验证。

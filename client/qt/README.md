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
(以 `--hidden` 启动)。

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
| `backend_live` | 模式往返, 过期 revision 被拒并刷新, 选节点, 422 内联且不保存, 连接只在需要时订阅, 整组测速, 导入, 删除使用中配置被拒 |

## 截图 (界面检查)

```sh
HX_PXY_URL=... HX_PXY_CLIENT_TOKEN_FILE=... xvfb-run -a ./build/qt/hx-pxy-client \
    --screenshot-dir shots --screenshot-all   # 可选 --screenshot-pages overview,proxies --screenshot-themes dark --screenshot-prefix x-
```

等到有数据后依次切换每一页 (含增强编辑器的编译错误与导入结果), 深浅两套各截一张, 另存 22/24/32 px 的托盘图标样例, 然后退出。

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
qml/          页面与组件 (HXLoLi-Studio 的组件写法)
mock/         mockserver.go
tests/        Qt Test
```

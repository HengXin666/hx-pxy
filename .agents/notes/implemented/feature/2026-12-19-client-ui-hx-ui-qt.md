# Agent Note: 桌面客户端的界面全部用 HX-UI-Qt 组件库, 客户端只留页面

Status: implemented

Decision-ID: client-ui-hx-ui-qt

## Code

- `client/qt/src/main.cpp`

## Problem

第一版客户端 (`2026-12-19-qt-desktop-client.md`) 自带一套 QML 组件 (Card, PillButton, Segmented, Toast, Theme.qml
与 gen_theme.py 的拷贝) 和一份 HXLoLi-Studio 更新器的近似拷贝。用户嫌界面难看, 而且每个 HX 桌面程序各抄一份组件,
改一处要改多处, 观感也各走各的。HX-UI-Qt 已经把 HX-UI 的令牌, Studio 式外壳与更新器做成了共用的 QML 模块。

## Implementation

- `client/qt/CMakeLists.txt` (FetchContent `HxUiQt` v0.17.0 + `hxui_link`)
- `client/qt/qml/Main.qml` (AppWindow, Sidebar, 标题栏的模式与网速)
- `client/qt/qml/*Page.qml`, `GroupCard.qml`, `ProfileRow.qml`, `EnhancementEditor.qml` (只剩页面与组合视图)
- `client/qt/src/main.cpp` (`hxui::init`, `hxui::HxUpdater` 的配置)

## Decision

- 通用组件只来自 HX-UI-Qt (`import HxUi`): 外壳 (AppWindow 无边框 + 标题栏, Sidebar 带应用头像), Page, Card, StatTile,
  AreaChart, SelectableTile, DataTable, SegmentedControl, TabBar, ToggleSwitch, CheckBox, CodeEditor, Banner, Dialog, Menu 等。
  客户端缺的组件或变体先加进 HX-UI-Qt (保持通用, 不含 hx-pxy 的东西), 打标签, 再用; 客户端里不放任何通用组件的拷贝,
  也不再有 Theme.qml / gen_theme.py / speed_chart。
- 依赖方式: FetchContent 钉标签 (`GIT_TAG v0.17.0`, 从不跟分支); 本地开发用 `-DFETCHCONTENT_SOURCE_DIR_HXUIQT=<checkout>`。
- 品牌色用 HX-UI 默认 (靛蓝), 上传 `Theme.chart1` (品牌色), 下载 `Theme.chart2` (青色), 与托盘图标一致。
- 自更新用 HX-UI-Qt 的 `HxUpdater` (C++ 里建, 作为上下文属性 `updater` 给 QML): owner HengXin666, repo hx-pxy,
  tag 前缀 `client-v`, 资产 `HX-Pxy-{version}-x86_64.AppImage`, `HX_PXY_UPDATE_URL`, 稳定软链 `HX-Pxy.AppImage`,
  `.desktop` 为 `{config}/autostart/hx-pxy-client.desktop` 与 `{data}/applications/hx-pxy.desktop`, 偏好在 `[update]`。
  `handleRestart: false`: 先释放单实例的本地套接字, 再 `HxUpdater::startDetachedClean` 启动新文件, 否则新进程会把
  启动请求交给正在退出的旧进程。
- 后端驱动的开关与分段 (系统代理, TUN, 模式, 主题) 在 `onToggled` / `onActivated` 里发请求后立刻把 `checked` /
  `currentIndex` 重新绑回后端状态: 组件点击会覆盖绑定, 请求失败时界面要回到真实状态。
- 节点格 (`NodeTile.qml`) 的未测与超时用 `LatencyPill { quiet: true }` 的灰色描边, 一组几百个死节点不把页面刷红;
  红色超时只留给组的当前节点 (`GroupCard.qml`)。不在客户端手搓灰色 pill
- 连接与规则表用 `DataTable.sourceModel` 直接显示 C++ 的代理模型 (`ListTableModel` 转发增删改), 排序仍在
  `ConnectionFilter` 里做, 不把 2000 行转成 JS 数组。

## Alternatives considered

- **什么都不做, 在客户端里继续打磨自己的组件。** 最强理由: 不依赖另一个仓库, 改界面不用先发库。
  否决: 用户明确要所有组件来自同一个库; Studio 与客户端会继续分叉, 同一个 bug 修两遍
- **git submodule / 拷贝 HX-UI-Qt 源码进 `third_party/`。** 最强理由: 离线构建, 不用发标签。
  否决: 拷贝就是又一份可以被顺手改掉的副本; FetchContent 钉标签加本地源码目录覆盖已经覆盖离线开发
- **在 QML 里声明 `HxUpdater`。** 最强理由: 与 README 示例一致, 少几行 C++。
  否决: 重启要在 `app.exec()` 返回、单实例套接字关闭之后才能启动新文件, 这一步只能在 main.cpp
- **DataTable 继续只吃 JS 数组 (`rows`), 每秒把连接模型转成数组。** 最强理由: 库里不用加 C++ 模型。
  否决: 每秒 2000 个对象的转换与整表 reset 会丢滚动位置并掉帧, 正是第一版用 C++ diff 要避免的

## Consequences

- 改库的组件 (包括为客户端加的) 要在 HX-UI-Qt 提交, 更新 gallery 与 CHANGELOG, 发新标签后改这里的 `GIT_TAG`
- CI (`client-release.yml`) 构建时要能从 GitHub 拉到 HX-UI-Qt 的标签; 标签未推送前只能用本地源码目录构建
- 更新器的测试在 HX-UI-Qt (`tst_updater`: 软链与 .desktop 改指, 经软链启动时解析 `$APPIMAGE`, 同名原地替换, 缺资产,
  `client-v` 这类前缀跳过别的标签与预发布); 客户端只测它自己的部分

## Testing

`ctest --test-dir /tmp/hxpxy-build` (客户端: api_types, sse_parser, connection_model, tray_icon, models_misc,
backend_live, daemon_launcher) 与 HX-UI-Qt 的 `ctest`; 界面对 mock 用 `--screenshot-dir D --screenshot-all`
在 Xvfb 下截每页深浅两套 (含节点右键菜单, 增强层编译错误, 导入结果), 逐张查看。

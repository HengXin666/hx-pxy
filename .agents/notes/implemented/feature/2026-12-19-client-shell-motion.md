# Agent Note: 客户端外壳 — 懒加载页面, 切页动画, 滑动选中条, 短文案

Status: implemented

Decision-ID: client-shell-motion

## Code

- `client/qt/src/models/profile_model.cpp`

## Problem

用户嫌客户端「啰里吧嗦, 不美观, 没有动画和交互, 很多东西莫名其妙」: 页面切换是 StackLayout 的硬切, 所有页面在启动时
一起创建; 设置页每行两三句说明 (环境变量名, 文件路径, 查找顺序); 配置卡片没有到期提醒和更新中的状态; 截图底边
(连接 / 规则 / 设置页) 漏出配置卡片的四个图标。新增的拓扑与测试页也要有入口。

## Implementation

- `client/qt/qml/Main.qml` (`PageHost` 懒加载 + 切页动画, `NavItem` + `navPill` 滑动选中条, 页序表)
- `client/qt/qml/InfoTip.qml` (把说明移进 (i) 悬停提示)
- `client/qt/qml/ProfileRow.qml`, `ProfilesPage.qml` (订阅卡片, 拖入导入)
- `client/qt/src/models/profile_model.cpp` (`replace` 原地更新, `expireDays`, `updating`)
- `client/qt/src/core/backend_actions.cpp` (`refreshProfile` 期间的 `updating`, `addProfileFromFile`)
- `client/qt/qml/SettingsPage.qml`, `LogsPage.qml`

## Decision

- **页序不变, 侧栏顺序另列**: 页面索引 0–6 保持原义 (`navigate(int)`, `--page`, Ctrl+1..4, 截图表都依赖它), 拓扑 = 7,
  测试 = 8 追加在后; 侧栏按 `proxyNav` / `trafficNav` 数组排 (测试在「代理」下, 拓扑在「流量」下)。
- **每页一个 `PageHost` (Loader)**: 第一次进入时加载 (截图模式外 `asynchronous`), 之后保留 (滚动位置与编辑器内容不丢)。
  当前页淡入 + 上移 10 px (`Theme.durBase`), 离开的页淡出 (`durFast`) 后 `visible: false`, 所以按 `visible` 停止轮询的
  页面照旧停止。`Theme.dur*` 在减少动态效果时为 0, 动画随之消失。截图模式同步加载, `prepareShot` 里设完 `page` 就能拿到
  `xxxHost.item`。
- **滑动选中条**: SidebarItem 自带的选中底色和竖条是每行各画各的, 不会移动。`navPill` 是第一行 (概览) 的子项, `z: -1`,
  后面的行都画在它上面; 它的 `y` 跟随 `navTarget` (当前页那一行) 做 `durBase` 动画。滑动期间各行不设 `selected`,
  落定后目标行再取选中样式, 同时 pill 淡出, 避免两层半透明底色叠加。设置在侧栏 footer (另一个父项), 选中时 pill 隐藏,
  由该行自己的 `selected` 表示。
- **截图底边的残留图标不是界面 bug**: 基线截图用 `QT_QPA_PLATFORM=offscreen`, 那是软件场景图; 它画 `Shape`
  (HX-UI-Qt 的 Icon / Spinner) 时忽略 Flickable / ListView 的裁剪, 滚出视口的图标画在窗口底边, 隐藏后还留着残影。
  同一份 QML 用 OpenGL RHI (xvfb + llvmpipe) 渲染时裁剪正确、没有残影 (最小复现: 一个 clip 的 Flickable 里放 Shape,
  滚动后隐藏)。所以截图改用 `xvfb-run`, 截图模式在软件场景图下向 stderr 警告; 只有强制软件渲染的用户会看到, 已作为
  HX-UI-Qt Icon 的问题上报。
- **ProfileModel 原地更新**: 刷新时 id 列表不变就逐行 `dataChanged`, 只有增删配置才 reset, 卡片不再每次重建
  (更新中的转圈, 悬停, 激活动画都保留)。
- **文案**: 页副标题是一行事实 ("3 个配置 · 当前 良心云"); 每个设置行一个标签加至多一句短提示, 环境变量, 路径和
  查找顺序放进 `InfoTip`; 设置分 常规 / 网络 / 外观 / 关于 四组, 带图标的组标题。

## Alternatives considered

- **什么都不做, 保留 StackLayout 硬切和现有说明文字。** 最强理由: 零改动, 不引入动画带来的状态问题.
  否决: 用户明确嫌界面啰嗦, 没有动画, 而且所有页面启动时一起创建会拖慢首屏
- **给新页面重新编号 (按侧栏顺序 0..8)。** 最强理由: 索引与侧栏顺序一致, 读代码直观。否决: 概览的 `navigate(n)`,
  `--page`, 快捷键和截图表都按旧索引写, 并行开发的页面也在用; 重新编号会让它们悄悄跳到错误的页。
- **StackLayout + 每页 `visible` 绑定做动画。** 最强理由: 改动最小。否决: StackLayout 强制非当前页不可见, 无法淡出;
  而且所有页面启动时都创建, 首屏变慢。
- **在 HX-UI-Qt 的 Sidebar 里做滑动指示器。** 最强理由: 通用, 其它应用也能用。否决: 本轮不能改库; 这里的实现只依赖
  公开的 SidebarItem, 以后库里有了可以直接删掉 `navPill`。已作为库的候选改进上报。
- **在客户端绕开残留图标 (隐藏页面时卸载, 或不用 clip)。** 最强理由: offscreen 截图立刻干净。否决: 问题在软件
  场景图对 Shape 的裁剪, 绕开只会把它挪到别的滚动视图里; 真实桌面 (GPU / llvmpipe) 没有这个问题。

## Consequences

- 新页面只要在 `pages` 末尾追加, 在 `proxyNav` / `trafficNav` 里放位置, 再加一个 `PageHost`。
- 页面第一次打开有一帧空白 (异步加载) 后淡入; 已打开过的页面切换没有加载开销。

# HX-Pxy 网速 (KDE Plasma 6 面板小部件)

在面板上用文字显示 hx-pxy 的实时 ↑/↓ 网速。每秒读一次 `GET /api/v1/client/traffic` (带 client-token,
见 `docs/CLIENT_API.md` §3.4), 不依赖客户端窗口是否打开。

- 安装: 客户端 设置 → 桌面 → KDE 面板小部件 → 安装 / 更新 (即 `kpackagetool6 --type Plasma/Applet --install|--upgrade`),
  或手动 `kpackagetool6 -t Plasma/Applet -i client/plasmoid`; 然后在面板上 添加小部件 → 搜索 "HX-Pxy 网速"
- 默认先连 `127.0.0.1:19090` (合并后的 hx-pxyd, 令牌 `~/.local/share/hx-pxy/client-token`), 不通再连客户端内置的
  `127.0.0.1:19390` (令牌 `~/.local/share/hx-pxy-client/client-token`); 小部件设置里可指定地址与令牌文件
- 令牌文件经 Plasma 的 executable 数据引擎 (`sh -c cat`) 读取, QML 本身读不了本地文件; 401 或一轮都失败时重读
- 一行 / 两行布局与刷新间隔在小部件设置里

插件 ID `io.github.hengxin666.hxpxy.speed`。客户端安装时复制到 `share/hx-pxy-client/plasmoid` (AppImage 里同样)。

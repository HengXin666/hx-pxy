# HX-Pxy 网速 (KDE Plasma 6 面板小部件)

在面板上用文字显示 hx-pxy 的实时 ↑/↓ 网速。每秒读一次 `GET /api/v1/client/traffic` (带 client-token,
见 `docs/CLIENT_API.md` §3.4), 不依赖客户端窗口是否打开。

- 安装: 客户端 设置 → 桌面 → KDE 面板小部件 → 安装 / 更新 (即 `kpackagetool6 --type Plasma/Applet --install|--upgrade`),
  或手动 `kpackagetool6 -t Plasma/Applet -i client/plasmoid`; 然后在面板上 添加小部件 → 搜索 "HX-Pxy 网速"
- 默认先连 `127.0.0.1:19090` (合并后的 hx-pxyd, 令牌 `~/.local/share/hx-pxy/client-token`), 不通再连客户端内置的
  `127.0.0.1:19390` (令牌 `~/.local/share/hx-pxy-client/client-token`); 小部件设置里可指定地址与令牌文件
- 读令牌前先对两个端口各发一次免鉴权的 `GET /api/v1/system/info` (超时 0.8 秒, 整轮最多等 1.5 秒), 守护进程在
  `client_token_file` (顶层或 `data` 下) 报出自己的令牌文件; 报出的文件和上面的固定路径一起读, 且排在报出它的那个地址的
  首位, 所以用别的数据目录启动的 hx-pxyd (如 `run.sh`) 也能连上; 自定义令牌文件仍排最前, 自定义地址恰为这两个端口之一时
  其报出的令牌排在自定义令牌之后
- 令牌文件经 Plasma 的 executable 数据引擎 (`sh -c cat`, 路径作为位置参数并做单引号转义) 读取, QML 本身读不了本地文件;
  401 或一轮都失败时重新探测并重读; 令牌不写日志
- 一行 / 两行布局与刷新间隔在小部件设置里

插件 ID `io.github.hengxin666.hxpxy.speed`。客户端安装时复制到 `share/hx-pxy-client/plasmoid` (AppImage 里同样)。

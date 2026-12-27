# HX-Pxy 客户端 v0.3.17

换版不丢 TUN、不断连接, 换坏了自动回滚; 万级节点不卡; 与开着 TUN 的 Clash Verge 并存时不再误报端口、DIRECT 不再超时。

## 换版 (#138, 关闭 #135)

- 新的 hx-pxyd / Mihomo 先暂存为 `.new`, 当前副本硬链接为 `.old` (同一 inode, 保留能力), 再换名就位; 正在运行的进程
  保留旧 inode, 授权验证通过前不重启任何东西。
- 授权命令行与 HX-ArchGuard trust.toml 的两条信任条目逐字相同:
  `pkexec setcap cap_net_admin,cap_net_bind_service=+ep <bin>/mihomo cap_net_admin=+ep <bin>/hx-pxyd` (Mihomo 有变化),
  `pkexec setcap cap_net_admin=+ep <bin>/hx-pxyd` (只有 hx-pxyd 变化)。拒绝, 失败或授权后读不到能力: 换回旧副本, 不重启。
- 新 hx-pxyd 起不来 (unit 重启失败) 时立即换回旧副本并记下 `update-rejected`, 不再留在崩溃循环。
- 换版后看门狗按换前的状态比对 (就绪, Mihomo 运行, TUN 生效, 经代理请求), 变差就回滚并记下该版本, 不再重试。
  已知限制: 看门狗在 GUI 进程里, GUI 中途退出时没有结论, `.old` 留作手动回滚。
- 接管的 Mihomo 的客户端端口算自己的, 重启 hx-pxyd 不再把 mixed 端口挪走 15 秒; hxoad 与 cloudflared 进程规则直连。

## 与别的 TUN 共存 (Clash Verge)

- `/status` 的 `ports.mixed/socks/http` 报数据面实际在听的端口 (被占时挪到的端口), `ports.configured` 报设置值;
  系统代理, 读回, 诊断和换版看门狗都走实际端口。
- 别的 TUN 接管默认路由且我们的 TUN 没开时, Mihomo 出站不绑出口网卡, DNS 改 `redir-host` 并去掉与对方重叠的 fake-ip;
  `dataplane.coexist=foreign_tun`, 日志写明原因。见 `docs/CLIENT.md` §12.1。

## 其他

- 配置生效不随请求取消, 回滚有自己的上下文; 写请求超时放到 95 秒 (#137)。
- 图标换成看板娘 Q 版 (#141)。
- 万级节点时代理页不再卡顿, 隐藏时不收 groups (#142)。
- Mihomo 自测的组默认最多带 200 个订阅节点, 成员按 retain 保持稳定 (#143)。
- 流量标签映射按已接受的配置缓存, 小部件轮询成功时按 DEBUG 记 (#144)。

## 升级

在 设置 → 关于 里检查更新 (换版会弹一次 TUN 授权; 装了带信任条目的 HX-ArchGuard 时自动批准), 或下载
`HX-Pxy-0.3.17-x86_64.AppImage` 用 `client/qt/packaging/install-local.sh` 安装。

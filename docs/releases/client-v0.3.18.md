# HX-Pxy 客户端 v0.3.18

窗口关到托盘时空闲 CPU 不再为没人看的流量图和全量 groups 付钱; 发现 Clash Verge 时接管, 不再让它的 TUN 抢端口。

## 组增量推送, 隐藏时更省 (#151, 关闭 #145)

- hx-pxyd 新 topic `groups.delta`: 流开始发 `groups.snapshot {version, groups}`, 之后只发变化的组与成员;
  老 topic `groups` / `groups.summary` 内容没变就不再重发, 灵动岛等消费者不用改。见 `docs/CLIENT_API.md` §4。
- 客户端连接期间一直订阅增量 (隐藏也订阅, 没变化就没流量), 去掉隐藏时 15 s 一次的全量 `GET /groups`;
  版本断档重连拿快照, 旧守护进程回 400 时退回全量 + 15 s 轮询。
- 窗口不在屏幕上且悬浮网速窗没开时, 网速文字与概览图不随每秒的 `traffic` 重算; 托盘照常。

- 实测 (VM, 2 vCPU, 万级成员组, 60 s): 隐藏空闲 1.0–1.2% -> 0.2% 单核; 隐藏时持续满速测速 1.1% -> 2.6%
  (现在隐藏也收增量, 显示窗口时列表已是新的)。

## 接管 Clash Verge (#150, 关闭 #146)

- 客户端模式启动时发现 Clash Verge: 停掉用户的 GUI 与侧车内核 (SIGTERM, 3 秒后 SIGKILL), 经 clash-verge-service
  的 unix 套接字 `DELETE /clash/stop` 停 root 服务的内核, 给提到 Clash Verge 的自启项 (含改名的 `*.disabled-*`)
  写 `Hidden=true`。每步完成记一条 WARN, 失败只告警。
- `HX_PXY_VERGE_TAKEOVER=off` 退回只告警。见 `docs/CLIENT.md` §16。
- 已知限制: 同一次开机里晚于 hx-pxyd 才启动的 Verge GUI 不会被停; 自启项隐藏后下次开机起不再出现。

## 升级

在 设置 → 关于 里检查更新, 或下载 `HX-Pxy-0.3.18-x86_64.AppImage` 用 `client/qt/packaging/install-local.sh` 安装。

# HX-Pxy 客户端 v0.3.19

## 服务 / 桌面代理两种角色 (#171)

- 新增角色: **服务** 只跑 hx-pxy 自己的监听器, 代理服务和 Agent 接口, 不开 TUN, 不改系统代理和 DNS, 不碰 Clash Verge; **桌面代理** 是原来的完整行为。
  装着 Clash Verge 的机器升级后默认是服务角色; 概览与托盘可切, 切到桌面代理先列出要接管的东西再确认。见 `docs/CLIENT.md` §18。
- 修好停 Clash Verge: 先让 Verge GUI 自己退出 (等 15 秒, 它用自己的会话停内核), 不再每次启动都发会被 clash-verge-service 2.7 拒绝 (422) 的停内核请求。

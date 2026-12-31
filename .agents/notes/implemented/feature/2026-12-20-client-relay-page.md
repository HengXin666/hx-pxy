# Agent Note: 桌面客户端的中转 / 入口页 (U4)

Status: implemented

Decision-ID: client-relay-page

## Code

- `client/qt/src/core/server_relay.cpp`

## Problem

`docs/CLIENT_UNIFY.md` §7 与 §8 U4 要求 Qt 客户端有中转 / 入口页: 代理服务列表 (组 → 监听器, 协议, 端口, 认证,
绑定环回 / 局域网的开关与风险提示), 共享入口 (用户名 → 组, 一条 URL), 统一入口的租户与槽位 (换槽位), 每项能复制
`export http_proxy=…`, Clash 订阅链接, Docker 访问地址, 并能重置分享令牌。数据在守护进程的 `/api/v1/listeners`,
`/settings` 的 `shared_inbound`, `/listeners/{id}/docker-access` 与 `/entry/*` 上, 客户端此前不读它们。

## Implementation

- `client/qt/src/core/server_relay.{h,cpp}` (`serverRelay`): 服务列表, 局域网开关 (`PUT /listeners/{id}`), 共享入口开关
  (`PUT /settings`), 复制 export / 连接 URL / Clash / Docker, Docker 入口的创建计划, 重置分享令牌
- `client/qt/src/core/server_entry.{h,cpp}` (`serverEntry`): 统一入口状态, 租户 (启停, Clash 订阅, 重置密码), 槽位与换出口
- `client/qt/src/models/relay_rows.{h,cpp}`: JSON 到行, 请求体与复制字符串的纯函数
- `client/qt/qml/RelayPage.qml`, `RelayServiceRow.qml`, `EntryCard.qml`; 侧栏「节点与中转」组里的「中转」(页 11)
- `client/qt/mock/relay.go`: 这些路由的内存实现

## Decision

- 开到局域网先在本地判断: VLESS / VMess / Trojan (只能环回), 共享入口成员 (跟随共享入口), Docker 入口, 没有认证的服务
  直接拒绝并说明原因, 不发请求; 守护进程对无认证的非环回监听器同样回 422。能开的先弹确认, 写明暴露的地址与风险
- 局域网开关的请求体只改 `bind_address`, 其余字段按读到的原样带回: 不带 `auth` (守护进程保留已存凭据), 带回 `node_id`
  与 `shared_inbound` (Update 会用请求覆盖它们, 省略就等于清掉钉死节点或退出共享入口)
- 共享入口的 `PUT /settings` 收整份文档, 所以拿 GET 到的整份 JSON 只替换 `shared_inbound.mixed_bind_address`
- 凭据不在监听器 DTO 里, 只在公开分享导出 `/sub/<token>?format=uri` 里; 复制 export, 连接 URL 与 Docker 地址都从它取,
  共享入口成员的用户名也从它取 (用户名 → 组), 缓存到下一次刷新或令牌重置。没有认证的服务复制不带凭据的命令;
  有认证却读不到导出时不复制, 而是提示
- 复制不直接写剪贴板, 而是发 `copy(text, what)` 信号, QML 交给 `backend.copyText`; 测试从信号里读
- Docker 与 Web 同一流程: `GET docker-access`, ready 就用伴生入口的导出凭据拼 URL (http 优先, 只有 SOCKS 时 socks5h);
  needs_entry 弹出计划确认后 `POST` (`plan_id`, `confirm`); 其余写明原因
- 统一入口的分享令牌是租户密码的 HMAC, 所以「重置分享令牌」就是 `rotate_secret`; 新密码只出现在一个对话框里,
  附 export / socks5h / 带 session 的示例。「换槽位」是 `DELETE /entry/slots/{tenant}/{slot}`: 释放绑定, 下一次连接换新出口
- 统一入口没注册时 (`/entry` 404) 卡片写明未启用, 不报错

## Alternatives considered

- **什么都不做, 复用 Web 控制台的中转页。** 最强理由: Web 已能查看服务, 共享入口与租户, 客户端零改动。否决: 主人日常只开
  Qt 客户端, 复制 export, 换槽位, 重置令牌都要切到浏览器; §8 U4 要求客户端自带这一页
- **页面内建表单新建服务与租户。** 最强理由: 与 Web 完全对齐。否决: 服务表单含来源形态, 钉死节点, 公网端点与 WebSocket
  路径, 照搬是一个大而难测的页面; §7 这一行要的是查看, 开关与复制, 新建留在 Web 控制台
- **把凭据存在客户端, 复制时直接拼。** 最强理由: 少一次请求。否决: 守护进程不回明文凭据, 分享导出是唯一来源, 本地存一份
  就是第二个真相
- **局域网开关只靠守护进程的 422。** 最强理由: 一处判定。否决: 开端口前必须先给出风险确认, 本地能判断的拒绝不该
  先弹一个注定失败的确认框

## Consequences

- 中转页的数据都来自服务端路由, 连到 server 形态的守护进程同样可用 (U5)
- 复制 export 时, 绑定 0.0.0.0 或环回的服务按 127.0.0.1 拨, 给本机终端用
- 租户的新建与删除, 服务的新建, 编辑与删除仍在 Web 控制台

## Testing

`ctest -R relay_page`: 服务行与锁定原因, 只改绑定地址的请求体, 无认证本地拒绝且不发请求, export / Clash / 连接 URL 的复制,
Docker 的 ready / 计划 / 原因, 共享入口设置体, 租户与槽位行, 新密码示例, 统一入口 404。设了 `HXPXY_MOCK_URL` 与
`HXPXY_MOCK_TOKEN_FILE` 时同一测试对 mock 跑局域网开关往返, Docker 地址, 分享令牌重置, 换槽位与重置密码。
截图: mock 守护进程上 `--screenshot-pages relay,relay-lan,relay-secret`, 深浅两套。

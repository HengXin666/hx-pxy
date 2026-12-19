# Agent Note: 桌面只有一个 hx-pxyd, client 形态带服务端全部能力

Status: proposed

Decision-ID: client-unify

## Code

- `cmd/hx-pxyd/client.go`

## Problem

Qt 客户端只覆盖 Verge 式订阅代理 (`/api/v1/client/*`)。用户要桌面端也能自己加节点 (协议节点, 住宅, SSH 服务器),
当中转 (监听器, 共享入口, 统一入口, 出口路由), 拥有 Web 控制台的全部功能, 并远程管理服务器上的 hx-pxyd 以取代 SSH。
读代码发现 client 形态的 hx-pxyd 已经装配并注册了全部服务端路由, 缺口是: 本机令牌只放行 `/api/v1/client/*`,
revision / `state` 事件不覆盖服务端资源, Qt 没有对应页面, 没有远程管理, 端口 19090 / 19390 / 27890 落在本机其他应用占用的 18800–30000。

## Decision

- 桌面只跑一个 hx-pxyd: 现有 server 形态守护进程 (127.0.0.1:19090) 加 `HX_PXY_CLIENT_LAYER=1` 客户端层, 不新增 profile
  (2026-12-19 更新; U1 / U2 已实现, 见 `.agents/notes/implemented/architecture/2026-12-19-client-layer-on-server.md`)
- 本机令牌在环回来源上等同本机管理员, 覆盖 `/api/v1/*`; 终端类路由仍要 2FA
- 通用事件流 `/api/v1/events`, `state` 为 `{revision, kind, id}`, api 层中间件让所有成功写操作推进 revision; `system/info` 增加 `profile`, `features`, `revision`
- Qt 新页面 (节点, 中转/入口, 出口, 服务器) 直接调用服务端路由, 同一页面连本机或远程都能用
- 远程服务器由本机守护进程登记 (API Key 用主密钥 AEAD 存储) 并经 `/api/v1/remotes/{id}/api/*` 透传, 传输为 HTTPS 或由守护进程发起的 OpenSSH `-L` 隧道
- 端口不变: 管理口保留 19090 (下游在用, BotArk 冲突已在 BotArk 侧修复); hub / 入口端口撞车时才用环境变量改
- `hx-pxyd adopt --from <内置客户端数据目录>` 以 server 数据目录为基底搬入客户端层, 源目录不变
- 完整设计, 分期与验收见 `docs/CLIENT_UNIFY.md`, 架构图 `docs/img/client-unify.svg`

## Alternatives considered

- **什么都不做 / 复用现有: 让用户在浏览器打开 client 守护进程自带的 Web 控制台做中转。** 最强理由: 后端已是超集, 零代码今天就能用。
  否决: 回到两套界面; 管理员初始化后本机令牌无权访问; Qt 收不到中转变更; 没有远程管理
- **桌面同时跑 server 形态系统服务与 client 形态用户服务, Qt 两头连。** 最强理由: 中转注销不断, 终端 root 助手现成。
  否决: 两个 Mihomo 两个数据面, 正是 `docs/CLIENT.md` §1 的回环根因, 违反 AGENTS.md §8; 两个库, 名字与端口冲突只能运行时发现
- **桌面不做中转, 节点与中转只在远程服务器上。** 最强理由: 桌面最轻, 没有局域网暴露面。
  否决: 不满足需求; 服务器不可达时本机服务失去出口
- **Qt 直接连远程, URL 与 Key 存在 Qt 设置。** 最强理由: 后端不用改。
  否决: Web 控制台无法复用登记; Key 明文落设置文件; SSH 隧道进程要 Qt 自己管
- **为桌面复制一套 `/api/v1/client/nodes` 等路由。** 最强理由: Qt 只认一个前缀, 鉴权不动。
  否决: DTO 与校验分叉, 且 server 形态没有这些路由, 页面无法用于远程
- **QtWebEngine 内嵌 Web 控制台。** 最强理由: 页面一次到齐。否决: 违反 AGENTS.md §2 的 Qt Quick + C++ 约束, AppImage 多出整个 Chromium

## Risks

- 用户服务随注销退出, 中转中断: 提供 `loginctl enable-linger` 开关并写明
- hx-pxy 组名与 Clash profile 名字冲突使整次编译失败: 已有 `name_conflict` 回滚, Qt 侧预检
- 本机令牌权限扩大: 只认环回, 0600, 终端仍要 2FA, 可轮换
- 透传让本机守护进程进入远程管理路径: 只透传 `/api/v1/` 管理请求, 有界, 不碰用户流量, 不透传 `auth/*` 写
- TUN / 系统代理流量不经过 hx-pxy 站点规则 (client 编译只保留入站作用域规则), 需在页面写明

## Consequences

- `docs/CLIENT_API.md` 需新增: 本机令牌作用域, `/api/v1/events`, `system/info` 新字段, `remotes`
- Qt 新增四页与对应 C++ 客户端/模型; Web 控制台后续可复用远程登记
- `docs/CLIENT.md` §7 的 SSH 迁移由本设计的 U5 / U6 落地

## Acceptance criteria

- 19090 上的守护进程同时服务下游与 Qt, 下游无需改地址
- 管理员已初始化时 Qt 用本机令牌访问服务端路由成功, 非环回来源被拒
- Qt 内完成: 粘贴分享链接与添加 SSH 节点 → 建组 → 建监听器 → 真实代理请求成功
- 经 HTTPS + API Key 与经 SSH 隧道各自完整管理一台 server 形态 hx-pxyd, 除终端外不再需要 SSH shell
- adopt 后旧分享令牌仍有效, 失败时源目录逐字节不变

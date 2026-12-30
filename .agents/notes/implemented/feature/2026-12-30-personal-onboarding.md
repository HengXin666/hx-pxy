# Agent Note: 个人订阅开箱即用

Status: implemented

Decision-ID: personal-onboarding

## Code

- `internal/clientprofile/autopick.go`

## Problem

Issue #192 (#169 方向 2「普通订阅代理个人使用」)。按新用户在容器里真用一遍 (真 Mihomo v1.19.29, 本地上游节点,
Clash / base64 / sing-box 三种订阅) 与按机主老库走一遍, 卡点:

- 机场订阅「节点选择」的第一个成员常是维护中或广告行, Mihomo 每个 select 组从第一个成员起: 粘贴订阅并启用后 `curl -x` 000, 界面看不出为什么
- 全局模式下 `GLOBAL` 停在 `DIRECT`, 一个字节都不走代理
- 机主的库停在 `global` 而他没选过, 国内站绕代理, 要自己找到并点「规则」
- 订阅失败是英文技术话 (`direct: subscription server returned HTTP 404; via hx-fastest: ...`)
- 加了订阅还要再点「启用」; 首屏没有引导; 开关只显示意图, 系统代理没写进桌面或 TUN 没起来时没人说

## Implementation

- `autopick.go`: 每次应用 (启用, 刷新, `FollowDataPlane` 里 Mihomo 重新起来) 先恢复记下的选择 (`restoreSelections`), 再查入口组:
  `MATCH` 指向的组 (`matchTarget`), 全局模式下 `GLOBAL`。select 组没有记下的选择且当前成员 3 秒内对 gstatic 204 不回时,
  换到 `GroupDelay` 里延迟最低的成员 (不选 DIRECT / REJECT); 不写进 selections。全局下 `GLOBAL` 在 `DIRECT` 且没选过时指向入口组
- `mode_migrate.go`: `Startup` 在第一次应用前把 `Mode=global && !ModeChosen` 改成 `rule`, 记 `ModeNotice=left_global`;
  `SetMode` 置 `ModeChosen` 并清空提示。`Status.ModeNotice` 上报
- `service_profiles.go`: `CreateProfile` 在没有 active 时顺手 `ActivateProfile`; 启用失败只打 warn, 配置照样保存
- `fetch_plain.go`: 下载失败按加载器原文匹配一张表, 给中文原因与该怎么办, 原文留在括号里; `errNotSubscription` 说明不是订阅的常见原因。
  `fetch_plain_test.go` 用真实加载器的报错钉住每一行, 加载器改了措辞就测试失败
- 客户端 `client_status.cpp` 的 `connectionOf` 从 `/status` 的事实 (`tun.active`, `systemProxy.applied`, `dataplane.running`,
  `lastApplyError`, 角色, 模式) 算出概览顶部一行: code, 色调, 标题, 原因, 一个按钮; 旧守护进程不带事实时按开关读
- 客户端 `FirstRunDialog.qml`: 首次 (没有配置, `UiPrefs.firstRunShown` 未置) 自动开一次: 粘贴订阅 (剪贴板是链接就预填, 名字与间隔交给守护进程)
  → 系统代理或 TUN (服务角色时说明不接管); `OverviewConnectionCard.qml` 显示连接行与 `left_global` 提示 (切回全局 / 关闭即选规则);
  `AddProfileDialog.qml` 间隔改为 跟随订阅 / 每 6 小时 / 每天 / 不自动更新, `Backend::addRemoteProfile` 负数时不带 `autoUpdateMinutes`

## Decision

- 自动换节点只在用户没选过时做, 且不记成选择: 用户的选择永远优先, 自动挑的下次应用再验一遍
- 只查入口组, 不查所有 select 组: 一次应用最多两次 3 秒超时, 节点上千的订阅也不会拖慢应用; 分流组 (Netflix 等) 用户自己选
- 全局改回规则只对「没人选过」的全局, 只一次, 并明说; 选全局的人不受影响
- 「已连接」看事实不看开关, 与 `RELIABILITY.md` §12.3 一致
- 报错翻译放守护进程, 前端原样显示: 托盘, 卡片, 添加框和以后的前端看到同一句话

## Alternatives considered

- **什么都不做, 用户自己选节点和模式。** 最强理由: 不替用户做决定。否决: 新用户看到的是「未连接」而不知道为什么, 正是 #169 方向 2 的抱怨; 用户选过的我们不动
- **复用 Mihomo 的 url-test 组当入口。** 最强理由: Mihomo 自己会挑能通的。否决: 改写订阅的组结构会让机场规则与用户的增强层对不上; 很多订阅的入口组本来就是 select
- **对所有 select 组都自动换。** 最强理由: 分流组也可能停在坏节点。否决: 应用变慢 (组多时几十次超时), 且分流组常故意选某地区, 自动换会改掉意图
- **全局模式一律改回规则。** 最强理由: 规则对绝大多数人更好。否决: 有人确实要全局; 只改没人选过的
- **报错翻译放在 Qt。** 最强理由: 文案属于界面。否决: 加载器的原文只有守护进程看得到全, 且多前端会各翻各的

## Consequences

- `fetchFailureTexts` 跟 `internal/subscription` 的原文绑定, 加载器改措辞要同步改表 (测试会失败提醒)
- 启用第一个配置让 `POST /profiles` 在第一次时多做一次应用, 响应慢一些
- 守护进程重启时若接管了还在跑的 Mihomo, 入口组要到下一次 `FollowDataPlane(serving)` 或应用时才检查
- 首次向导只自动开一次; 之后从概览连接行的「添加订阅」再开

## Testing

`go test ./internal/clientprofile ./internal/api ./cmd/hx-pxyd` (假 dataplane 的延迟与组, 真实加载器报错); 容器里真 Mihomo v1.19.29 + 本地上游节点:
启用后入口组从不通的首个节点换到能通的, `curl -x` 204; 全局下 GLOBAL 指向入口组; 老库 global → rule + `modeNotice`。
客户端 `tests/test_connection_state.cpp` 覆盖 `/status` 新字段解析与每种连接状态

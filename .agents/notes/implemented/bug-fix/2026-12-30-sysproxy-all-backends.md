# Agent Note: 系统代理写入并还原本机存在的全部后端

Status: implemented

Decision-ID: sysproxy-all-backends

## Code

- `internal/sysproxy/backend.go`
- `internal/clientprofile/status_facts.go`

## Problem

#181. 机主 2026-12-30 在 KDE Plasma 上: hx-pxy 只按 `XDG_CURRENT_DESKTOP` 挑一个桌面, 只写 `kioslaverc`.
Firefox, Chromium 和 GTK 应用在任何桌面上都读 GSettings `org.gnome.system.proxy`, 里面留着 0.3.17 共存端口
`127.0.0.1:12334`, 没人在听, Firefox 断网. 这一份 hx-pxy 既不写也不还原. 另: 注销时会话总线先走,
`dbus-send` 通知 KIO 失败, 整次还原被判失败, 恢复记录留下 (#174 附记).

## Decision

- `internal/sysproxy` 是一张后端表 (`kde` kioslaverc, `gsettings` org.gnome.system.proxy, `env`
  environment.d 文件), 每个后端有 present / read / write / value / dropLocal. present 只看工具与 schema
  (`kwriteconfig6`; `gsettings writable org.gnome.system.proxy mode`), 每个 Service 探测一次.
- `Enable` 给恢复记录里还没有的每个存在后端拍快照 (环回代理按 #51 R17 记成未设), 先落盘记录, 再写全部后端;
  一个后端写失败不挡其他后端, 错误合并返回. 记录 v2 按后端名存; v1 (单桌面 + env) 读入时转成 v2,
  所以 0.3.19 留下的只有 KDE 的记录, 下次开启会补拍 GSettings.
- `Disable` 按 kde, gsettings, env 顺序全部还原; 有失败就保留记录 (启动时再还原). 工具已不存在的后端跳过并告警.
- KIO 重载通知失败只告警: 文件已写好, KIO 进程启动时会读.
- gsettings 写 mode 后读回校验: 没有会话总线时 gsettings 写进内存后端并返回成功.
  `ExecRunner` 在环境缺 `DBUS_SESSION_BUS_ADDRESS` 时补 `unix:path=$XDG_RUNTIME_DIR/bus` (缺 XDG_RUNTIME_DIR 时用
  `/run/user/<uid>`, 都只在路径存在时补).
- `ReadAll` 导出每个后端的 `{name, mode, host, port, source, error}`, 5 秒缓存; `/status` 的 `systemProxy.backends`
  原样给出, `systemProxy.applied` 要求全部后端都指向当前端口.
- 服务角色 (#176) 不变: 它从不调 Enable, 只在有记录时 Disable.

## Alternatives considered

- **什么都不做.** 最强理由: 改动面小, 机主可自己在 GNOME 设置里清掉. 否决: KDE 上没有 GSettings 代理的界面,
  Firefox 断网时用户看不出原因; 下一次 hx-pxy 关闭后 GSettings 也会留在 hx-pxy 的死端口.
- **复用现有: 只把 detectDesktop 改成 KDE 时也选 GNOME.** 最强理由: 代码最少. 否决: 单桌面的记录结构只能存一份,
  KDE 与 GSettings 必须同时快照和还原, 改单值等于再写一份后端表.
- **改 Firefox 配置 (policies.json / prefs).** 否决: 动浏览器配置文件超出系统代理的边界, 其他 GTK 应用仍然断网.

## Consequences

- KDE 会话开系统代理时 GSettings 同步写入, 关闭时一起还原; 已有的旧端口值日志里记一条 `backend=gsettings`.
- `/status` 多一个 `systemProxy.backends` 数组; 兄弟 lane (体检死端口, envfix 修复) 基于 `ReadAll`.
- 只有 env 文件的机器 (无 kwriteconfig6 和 gsettings) 行为不变.

## Testing

`internal/sysproxy/backend_test.go`: KDE 与 GSettings 同在 (旧 12334) 写入与还原, v1 记录补拍 GSettings,
KIO 通知失败时 Disable 成功, ReadAll 逐后端值与 applied 需全部一致, gsettings 写不进时报错, 会话总线环境补全.
`internal/clientprofile`: `/status` 带 `systemProxy.backends`.

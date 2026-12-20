# Agent Note: 系统代理恢复记录不得记下指向本机的别家代理

Status: implemented

Decision-ID: sysproxy-restore-skips-local-proxy

## Code

- `internal/sysproxy/foreign.go`

## Problem

#51 R17. `Enable` 第一次开启时把当前 KDE / GNOME 代理值原样写进 `restore.json`, `Disable` 原样写回.
从 Clash Verge 迁过来的用户, 记下的是 Verge 的 `127.0.0.1 7897`; Verge 已经退役, 关掉 hx-pxy 的系统代理后
桌面指向死端口, 所有走系统代理的程序断网. 同理, 恢复记录丢失后再开启, 记下的是 hx-pxy 自己的旧端口, 也是死端口.

## Decision

`capture` 之后由 `dropLocalProxy` 检查: KDE `ProxyType=1` 或 GNOME `mode='manual'`, 且 http / https / socks
任一主机是环回 (`127.0.0.0/8`, `::1`, `localhost`), 就把记录改成 "未设置": KDE `ProxyType=0` 并删除三个代理键
(保留 `NoProxyFor`), GNOME `mode='none'`, 主机置空, 端口置 0. 同时记一条 warn 日志, 标明是别家 (foreign) 还是
hx-pxy 自己的旧值 (stale). 远端代理 (公司代理等) 原样保留.

Issue 原文写 "不是我们端口的本机代理"; 这里连本端口也一起丢弃, 因为指向 hx-pxy 自己端口的旧值在关闭后同样是死端口.

未做: Qt 连不上守护进程 30 秒后自行按 `restore.json` 还原, 以及 KDE / GNOME 默认不写 `environment.d`.
前者在 Qt 侧 (另一个 agent 正在改 `client/qt/src/daemon`), 后者改变默认行为, 需要单独决定.

## Alternatives considered

- **什么都不做.** 最强理由: 原样恢复是最不意外的语义, 用户本地若常驻一个环回代理 (cntlm 之类) 也能回来.
  否决: Verge 迁移是客户端形态的主路径, 原样恢复在这条路径上必然把桌面指向死端口, 而常驻环回代理的用户关掉
  hx-pxy 后自己再设一次即可, 代价不对称.
- **复用现有: 关闭时探测原端口是否在监听, 不在才丢弃.** 最强理由: 能保住常驻环回代理. 否决: 关闭时 Verge
  可能仍在跑 (用户并存过渡), 之后才被卸载; 关闭时的探测结果不代表之后, 而且 `Disable` 在守护进程退出路径上,
  不宜再加网络探测.
- **只丢弃非本端口.** 最强理由: 与 issue 原文一致. 否决: 本端口的旧值在 hx-pxy 关闭后同样无人监听.

## Consequences

- 从 Verge 迁移后关闭系统代理, 桌面回到 "无代理", 日志里有一条 `system proxy restore record treats a local proxy as unset`.
- 常驻本机代理的用户关闭后需要自己重新设置; 日志给出了被丢弃的地址.
- `Config.Logger` 可选, nil 时丢弃日志; `cmd/hx-pxyd/client.go` 传入守护进程 logger.

## Testing

`internal/sysproxy/sysproxy_test.go`: `TestEnableDisableDropsForeignLocalProxy` (KDE 原值 `127.0.0.1 7897`,
Enable 再 Disable 后 `ProxyType=0`, 代理键已删, `NoProxyFor` 保留, 日志含地址), `TestGNOMELocalProxyBecomesNone`,
`TestRemoteProxyIsRestored`.

# Agent Note: 客户端的 Mihomo 从钉住的源码构建, 带一个进程查找补丁, 先查最近命中的进程

Status: implemented

Decision-ID: mihomo-process-lookup-cost

## Code

- `install_test.go`

## Problem

机主机器上客户端的 Mihomo 8.5 小时平均 66% CPU. 客户端层总在规则第二条放
`AND,((PROCESS-NAME,hx-pxyd),(NOT,((IN-NAME,hx-diag)))),DIRECT` (`clientProcessRule` / `diagnoseProcessRule`),
profile 里也有 `PROCESS-NAME,botark,DIRECT` 一类防回环规则, 所以几乎每条新连接都要查一次来源进程.
Mihomo v1.19.29 在 Linux 上的查法 (`component/process/process_linux.go` `resolveProcessNameByProcSearch`):
netlink 拿到 socket 的 uid 与 inode 后, 遍历 `/proc` 里这个 uid 的每个进程, 逐个 `readlink` 它的全部 fd.
机主桌面一个 uid 下约 400 个进程, 3.3 万个 fd, 同样的遍历 Python 实测 67 ms 一次, 新连接约 19 条每秒.
实测 (同一 Mihomo, 运行中用 `PATCH /configs` 切换, 各 40 秒): `find-process-mode: strict` 80% CPU, `off` 5.9%.

## Decision

- `client/qt/packaging/mihomo-patches/0001-process-check-recent-owners-first.patch`: 记住最近 16 个找到过 socket 的
  进程 (最近的在前), 先只查它们的 fd 表, 找不到再按原样遍历 `/proc` (跳过已查过的). 命中判断仍是
  `readlink(fd) == socket:[inode]` 且 uid 相同, 记住的 PID 只是候选: 进程退出或 PID 被复用时只多查一个目录,
  不会误判. 和上游唯一的差别是一个 socket fd 被多个进程共享 (fork 继承) 时, 上游返回 PID 最小的那个,
  补丁返回最近命中过的那个. 发连接最多的进程 (botark, 浏览器, 本机代理客户端) 一次查找从扫几万个 fd 变成
  扫一个进程的 fd. 补丁带单元测试 (列表里有陈旧 PID 时仍找到自己的 socket, 记住自己, 未知 inode 仍报错;
  列表有界, 最近的在前, 不重复) 和基准 `BenchmarkProcSearch`.
- `build-appimage.sh` 的 `build_mihomo` 下载 `bundle.lock` 钉住的上游源码 tarball (sha256 校验), 打上
  `mihomo-patches/` 下全部补丁, 按上游 compatible 版本的方式构建 (`CGO_ENABLED=0`, `GOAMD64=v1`,
  `-tags with_gvisor`), 版本号写成 `v1.19.29-hx`, `bundle.txt` 记下源码 sha256 与补丁名. 补丁打不上就构建失败.
- 服务端 (`release.yml`) 仍用上游发布的二进制: 服务端默认 `find-process-mode: off`, 没有进程规则.

## Alternatives considered

- **什么都不做.** 最强理由: 上游二进制免维护, 补丁要跟着版本重打. 否决: 一个核心长期被占满一大半, 机主明确要求客户端变轻.
- **复用现有: `find-process-mode: off`.** 最强理由: 一行配置, 实测降到 6%. 否决: `PROCESS-NAME` 全部失效,
  hx-pxyd 自己的拨号, botark 内置 Mihomo 这些防回环规则会走进代理组.
- **把进程规则挪到规则表后面.** 最强理由: 只有走到进程规则的连接才查. 否决: 第一条命中即生效, 挪动会改变路由结果;
  只有目标同为 DIRECT 的规则可以安全交换, 走代理的连接照样要查, 用户自己的进程规则也不归控制面重排.
- **按 inode 缓存查找结果.** 最强理由: 实现最简单. 否决: 每条新连接都是新 socket, inode 从未见过, 命中率接近零.
- **等上游.** 最强理由: 不维护分叉. 否决: 上游 Alpha 分支的查法相同, 没有时间表; 补丁很小, 可以之后提给上游, 上游合入后删除补丁即可.

## Consequences

- 客户端 AppImage 里的 Mihomo 不再是上游发布的那个文件, 而是同一 tag 源码加 `mihomo-patches/`; 升级 Mihomo 时
  更新 `MIHOMO_VERSION` 与 `MIHOMO_SOURCE_SHA256`, 补丁打不上要先改补丁.
- 查不到进程的连接 (socket 已关, 别的 uid) 仍然遍历整个 `/proc`, 代价与原来相同.
- 内置启动器按 sha256 复制 `mihomo` 到 `$XDG_DATA_HOME/hx-pxy-client/bin/`, 新文件触发 `binary_updated` 排空后重启.

## Testing

补丁自带 `component/process/process_linux_recent_test.go`, 在 v1.19.29 源码里 `go test ./component/process/` 通过.
同一测试交叉编译为 amd64 在机主机器 (同 uid 393 个进程, 33143 个 fd) 跑基准: 全量遍历 51.5 ms 一次,
命中最近进程 16.5 µs 一次. 查不到进程的连接 (机主当时 136 条里 24 条) 仍走全量遍历.
`build_mihomo` 在容器里单独跑 (linux/amd64 交叉编译) 产出 47.7 MB 的二进制. 机主机器装新版前后用同一脚本
(`/proc/<pid>/stat` 的 utime+stime 差) 量 Mihomo CPU, 数字见 PR.

# 基准测试与故障恢复测试

## 1. 测试环境

- 微基准日期：2026-07-29
- 资源基线日期：2026-07-30
- 系统：Linux amd64
- Go：`go1.26.5-X:nodwarf5`
- CPU：13th Gen Intel Core i9-13980HX，24 核 / 32 逻辑 CPU
- 内存：62 GiB

复现命令：

```bash
go test -run '^$' \
  -bench 'Benchmark(Parse10000MihomoNodes|Compile10000Nodes|TrafficBatchWrite1000|TrafficQuery500Points)$' \
  -benchmem -count=3 \
  ./internal/nodeparse ./internal/dataplane/mihomo ./internal/store
```

## 2. 结果

下表给出 3 次运行的中间值和范围。`B/op` 是单次操作的累计分配量，不等于进程峰值 RSS。

| 场景 | 中间值 | 3 次范围 | B/op | allocs/op |
| --- | ---: | ---: | ---: | ---: |
| 解析 10,000 个 Mihomo 节点 | 87.82 ms | 85.30-89.47 ms | 59,174,174 | 1,180,105 |
| 编译 10,000 个节点的完整配置 | 105.65 ms | 103.63-106.64 ms | 234,183,660 | 760,313 |
| SQLite 批量写入 1,000 个统计资源 | 33.80 ms | 33.65-34.06 ms | 1,040,583 | 30,007 |
| SQLite 查询 500 个统计点 | 1.30 ms | 1.29-1.33 ms | 134,523 | 3,036 |

这些结果证明对应算法和数据库路径已有可重复测量基线，但不代表生产服务器的空闲 RSS、HTTP CONNECT / SOCKS5 吞吐或并发连接能力。

## 3. 故障恢复覆盖

复现命令：

```bash
go test ./internal/store ./internal/dataplane/mihomo
```

自动化测试覆盖：

- SQLite WAL：辅助进程先提交状态，再在未提交写事务中被强制终止；重新打开数据库后，已提交状态保持、未提交状态回滚，`integrity_check` 为 `ok`。
- 数据面热重载失败：外部 Mihomo Controller 返回失败后，控制面恢复 `previous.yaml`，并再次请求加载上一版配置。
- 控制面退出隔离：外部数据面模式下关闭 Manager 不会停止或杀死 Mihomo，数据面生命周期由独立 systemd unit 所有。
- 发布升级：安装器固定 Release 版本并验证 SHA-256；双服务 readiness 失败时原子恢复上一版 `current` 链接并重启旧版本。

## 4. 空闲资源基线

资源基线使用 `-trimpath -ldflags='-s -w'` 生产构建。控制面使用空 SQLite 数据库并提供已构建静态前端，浏览器终端关闭；Mihomo 使用一个绑定 `127.0.0.1` 的 Mixed Listener，规则仅为 `MATCH,DIRECT`。两个进程同时运行，启动完成后采样。

| 进程 / 文件 | 实测值 | 补充信息 |
| --- | ---: | --- |
| `hx-pxyd` RSS | 20,344 KiB（19.9 MiB） | VSZ 1,939,264 KiB，10 threads |
| Mihomo RSS | 44,168 KiB（43.1 MiB） | v1.19.29，VSZ 1,832,844 KiB，8 threads |
| 双进程 RSS 合计 | 64,512 KiB（63.0 MiB） | 空闲基线，不是峰值 |
| 控制面 CPU | 0 tick / 15 秒 | 采样时钟 100 Hz，分辨率约 0.07% 单核 |
| Mihomo CPU | 0 tick / 15 秒 | 同一采样窗口与分辨率 |
| 控制面二进制 | 13,111,561 bytes（12.5 MiB） | stripped Linux amd64 |
| Mihomo 二进制 | 48,338,552 bytes（46.1 MiB） | Linux amd64，`with_gvisor` |
| 静态 Web 资源 | 886,952 bytes（0.85 MiB） | `web/dist` 实际磁盘内容 |

核心复现命令：

```bash
go build -trimpath -ldflags='-s -w' -o /tmp/hx-pxyd ./cmd/hx-pxyd
ps -p <control-pid>,<mihomo-pid> -o pid=,rss=,vsz=,%cpu=,etimes=,nlwp=,comm=
getconf CLK_TCK
stat -c '%n %s bytes' /tmp/hx-pxyd /usr/bin/mihomo
du -sb web/dist
```

CPU 结果通过读取 `/proc/<pid>/stat` 的 `utime + stime`，在 15 秒前后取差值。零 tick 只表示该窗口内低于采样分辨率，不能解释为进程永远不使用 CPU。RSS 不包含页缓存，也不是订阅解析、配置编译、探测或真实转发时的峰值。

VPS 规划还要为内核、systemd、SSH、文件缓存、SQLite WAL、快照、日志和负载峰值预留空间。根据这次 63 MiB 空闲基线，512 MiB 是轻量生产部署的保守起点；大量节点、规则或连接建议 1 GiB 及以上。256 MiB 仅适合在目标机完成峰值实测后的极轻负载。

## 5. 尚未测量

当前环境有 Mihomo v1.19.29，但没有稳定的远端测试链路，因此尚未测量：

- HTTP CONNECT、SOCKS5、Mixed 的真实吞吐和长短连接延迟。
- 100、1,000、10,000 并发连接下的文件描述符与 RSS。
- 数据面直接配置和 HX 管理配置的吞吐差异。
- 整机断电、磁盘满、干净发行版 VM 安装与重启恢复时间。

发布说明不得从上述控制面微基准推导或编造这些数据。

## 6. 七千节点端到端 (#193)

`scripts/perf/run_7k.sh`: 7000 节点 (6000 个经本地上游 ss 真连 gstatic, 1000 个指向 TEST-NET 必超时), 42 组, 约 2000 条规则; 真 Mihomo v1.19.29, CI 出的 AppImage (publish=false)。测试 VM hx-agent-test-1 (Arch + Plasma, 2 vCPU / 4 GB, nice 10), 2026-12-30 前后交替各 3 次, 取中位 (括号内为各次)。前 = e3456aa (只加测量钩子), 后 = 本次三处修复。

| 阶段 | 前 | 后 |
|---|---|---|
| 整组测速 7000 节点 (5 s 超时) | 130.6 s (130.6, 130.5, 138.2) | 80.8 s (83.6, 78.0, 80.8) |
| 切组 PUT /groups | 618 ms (663, 615, 618) | 427 ms (427, 353, 698) |
| 激活订阅 (编译 + mihomo -t + 启动) | 5.7 s (6.5, 2.6, 5.7) | 2.5 s (2.5, 2.3, 2.7) |
| 换内容刷新 (sub1 → sub2) | 5.7 s (4.4, 5.7, 6.8) | 4.9 s (3.3, 4.9, 5.4) |
| 换回 (sub2 → sub1) | 4.5 s (4.5, 5.9, 4.3) | 4.6 s (2.8, 4.6, 6.3) |
| 冷启动到组可读 | 1.9 s (2.1, 1.9, 1.7) | 2.5 s (2.0, 2.7, 2.5) |
| 守护进程 RSS (测速后) | 94 MB | 123 MB |
| Qt 冷启动到代理页可用 | 4.8 s (5.0, 4.8, 3.9) | 5.1 s (5.5, 5.1, 4.7) |
| Qt 切组 3 次 GUI 卡顿合计 | 1024 ms | 1067 ms |
| Qt 空闲 CPU / RSS | 3.4 % / 286 MB | 3.1 % / 286 MB |

- 测速: 6000 个活节点在 64 个并发位上本身约 75 s; 前 50 s 来自 1000 个死节点各占一个位等满 5 s。现在超过 1.5 s 的测试转进 448 位的慢速池。
- 刷新与激活: 订阅 YAML 只解析一次 (内容哈希缓存, 调用方各拿深拷贝), 校验过的合成文档直接给 apply。刷新剩下的时间主要是 `mihomo -t` 与重载, 次间抖动大于这次的差。守护进程常驻多一份解析结果 (约 30 MB)。
- 切组: 只读一个组校验, 切换后读一次全量。
- Qt 数字在噪声内: 三处修复都在守护进程, 代理页的卡顿另开条目。

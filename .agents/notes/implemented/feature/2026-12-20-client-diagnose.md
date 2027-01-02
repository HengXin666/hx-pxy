# Agent Note: 切换节点后断开旧连接; 分阶段诊断慢在哪一段

Status: implemented

Decision-ID: client-diagnose

## Code

- `internal/clientprofile/diagnose.go`
- `internal/dataplane/mihomo/client_diagnose.go`
- `internal/api/client_diagnose.go`
- `cmd/hx-pxyd/diagnose.go`
- `client/qt/src/core/backend.cpp`

## Problem

Issue #53。用户用 hx-pxy 客户端取代 Clash Verge 后反映两件事: 切换节点后有的页面再也连不上 (旧连接还挂在旧节点上,
节点不通时浏览器一直复用它们); 有的页面加载慢, 却分不清是节点慢, 目标网站慢, DNS 慢, 还是 hx-pxy 自己 (守护进程或
Mihomo) 慢。现有工具只有 URL 测试与真延迟, 都只量节点, 不量规则实际选中的出口, 也不量本机这一段。

## Implementation

- 切换断连: `internal/clientprofile/service_runtime.go` 的 `SelectGroup` 记下原成员, 选择成功且成员确实变了, 且设置
  `closeOnSwitch` 为真时调 `closeAfterSwitch` (独立 5 秒时限, 脱离请求取消); `Dataplane.CloseConnectionsVia` 由
  `internal/dataplane/mihomo/client_diagnose.go` 实现: 读一次 `/connections`, 对 `chains` 里该组紧前一项是原成员的逐个
  `DELETE /connections/{id}` (原成员为空时退回 `chains` 含组名), 最多 8 个并发, 404 也算已关。`apply` 恢复选择与测试入口 `hx-probe` 直接调
  `SelectProxy`, 不经过这里
- 设置: `model.go` 的 `Settings.CloseOnSwitch` (默认 true; 旧设置文档按 `DefaultSettings` 解码, 缺字段即 true, 不需要迁移),
  `SetCloseOnSwitch` 只存设置并 `bump`, 不应用; `/status.closeOnSwitch`, `PUT /close-on-switch` (`internal/api/client_diagnose.go`)
- 诊断: `internal/clientprofile/diagnose.go` (阶段编排, 控制器, DNS, 本机端口, 节点 / 直连 URL 测试并发 3 个),
  `diagnose_request.go` (httptrace 计时的一次 GET, 响应体未关时读连接表找到这条请求), `diagnose_verdict.go`
  (纯函数结论与阈值); `Dataplane.DNSQuery` 复用 TUN 绕过的 `resolveBypassDomain`, `Dataplane.ControllerPing` 为 `GET /version`
- 诊断监听器: `internal/dataplane/mihomo/compiler_client_diagnose.go` 在 `Ports.Diagnose` 非零时加 `hx-diag` mixed
  环回监听器 (无 `proxy`, 过规则), 并把 `PROCESS-NAME,hx-pxyd,DIRECT` 换成 `AND,((PROCESS-NAME,hx-pxyd),(NOT,((IN-NAME,hx-diag)))),DIRECT`
- `POST /diagnose`, 409 `diagnose_busy` (`internal/api/client.go`); CLI `hx-pxyd diagnose` (`cmd/hx-pxyd/diagnose.go`,
  经 `system/info` 找守护进程与令牌文件)
- Qt: `client/qt/src/core/backend.cpp` 持有 `Diagnose`; `client/qt/src/core/diagnose.cpp` (请求与解析, `tests/test_diagnose.cpp`), `qml/DiagnoseDialog.qml`, 连接 页「诊断」与右键
  「诊断这个主机」, 设置页「切换后断开旧连接」(`Backend::setCloseOnSwitch`, `api::Status::closeOnSwitch`); `client/qt/mock/diagnose.go`
- 文档: `docs/CLIENT.md` §13, `docs/CLIENT_API.md` §3.1, §3.3, §3.7, §5

- 出口拨号失败 (#53 后续, 0.3.10): 这种请求在 CONNECT 后直接 EOF, 从不进 `/connections`。`Diagnose` 在各阶段之前用
  `Dataplane.OpenConnectionLog` 订阅 Mihomo `/logs?level=info` (`internal/dataplane/mihomo/client_diagnose_log.go` 解析
  `tunnel.go` 的 `logMetadata` / `logMetadataErr` 两种行, 与 `OpenLogStream` 共用 `dialLogSocket`);
  `internal/clientprofile/diagnose_log.go` 用一个 goroutine 收集 (最多保留 256 条, 读 20000 行即停, 请求结束后再等 300 ms
  然后取消), 按本次拨号的本地地址 (`requestTrace.source`) 挑行: 有 match 行取它, 否则取最后一条拨号错误;
  连接表没有时由它补规则与 `chains`, 节点阶段随之照常测这个出口, 拨号错误写进 `request` 阶段与 `diagnoseFacts.DialError`
- 规则与链路在 TLS 握手完成时就从 `/connections` 查 (隧道一定还开着; 返回后立刻关连接的站点如 Google 的 302 在读完正文时已不在表里), 查表时间从首字节与总时长里扣掉; 命令行 `hx-pxyd diagnose` 在打进程日志之前分流, 输出只有诊断表

## Decision

- 断连放在用户可见的 `SelectGroup` 里, 只在成员变化时做: 重复点同一个节点不打断任何东西, 应用配置后的恢复不算切换
- 按 `chains` 里 `原成员, 组` 相邻匹配 (Mihomo 从出口往外排): 经原成员 (节点或子组, 如 节点选择 → 自动 → 节点) 的连接断,
  切换后已走新成员建立的连接不断 (#254: 只按组名匹配会把读表前刚重连到新成员的连接再断一次); 别的组的连接不受影响
- 诊断请求必须按用户的规则走才有意义, 但守护进程自己的外连被 `PROCESS-NAME,hx-pxyd,DIRECT` 送去直连 (Mihomo 对环回
  入站也查进程)。所以加一个按需分配的隐藏监听器, 用 IN-NAME 从这条规则里豁免, 编译与校验都走现有 probe 的路子
- 结论从近到远判断 (拒绝 → 本机 → DNS → 节点 → 目标), 近端的故障解释后面所有的慢; 阈值是导出常量, 表驱动单测
- Mihomo 先应答 CONNECT 再拨号, 所以 `connect` 阶段是本机, 远端耗时都在 `tls` 里; 节点与目标的拆分靠节点 / 直连两组 URL 测试对比
- 请求失败且非 DIRECT 出口有拨号错误 → `node_down`, 排在 DNS 之前 (连出口都拨不通, 目标的 DNS 与目标本身都没试过);
  DIRECT 出口拨号失败 → `target_slow` (目标不可达, 不新增 verdict, 免得前端标签与 API 枚举一起改), 排在 DNS 之后
  (直连拨号失败可能就是 DNS)。Mihomo 的日志订阅收全部级别, 配置的 `log-level` 只过滤它自己的 stdout, 所以不受用户配置影响;
  订阅在 WebSocket 握手之后才登记, 所以流在控制器 / DNS / 本机阶段之前打开
- 出口节点取连接表里这条请求的 `chains[0]` (Mihomo 顺序, §3.4), 不取最后一个元素 (那是规则选中的组)

## Alternatives considered

- **什么都不做, 让用户点 关闭全部 并自己用测速判断。** 最强理由: 零代码, 已有按钮与真延迟。否决: 关闭全部会断掉无关的连接;
  真延迟只量节点, 不量规则实际选中的出口, DNS 与本机, 正是 issue 分不清的那几段
- **复用现有: 断连用 `DELETE /connections` 全部关闭。** 最强理由: Mihomo 一个调用。否决: 直连与其他组的连接 (下载, SSH) 一起断
- **复用现有: 诊断请求走混合端口或测试入口 `hx-probe`。** 最强理由: 不加监听器, 不改进程规则。否决: 混合端口上守护进程的请求
  命中 `PROCESS-NAME,hx-pxyd,DIRECT`, 测的是直连; `hx-probe` 直接指向组, 不过规则, 量不到用户的规则与出口
- **由前端 (Qt / CLI) 自己发诊断请求经混合端口。** 最强理由: 进程名不是 hx-pxyd, 自然过规则。否决: Web 控制台做不到; 连接表,
  DNS 与 URL 测试仍要守护进程, 结论会在两处各算一遍
- **Clash Verge 的做法 (不断连接)。** 最强理由: 与用户熟悉的行为一致。否决: issue 抱怨的就是这一点; 保留为可关的开关

## Consequences

- 第一次诊断分配 `ports.diagnose` 并应用一次配置 (与第一次真延迟相同)
- 诊断监听器存在后, 规则表第一条从 `PROCESS-NAME,hx-pxyd,DIRECT` 变成等价的 AND 规则, 规则 页能看到
- 被 REJECT 的请求可能不进连接表; 拨号失败的请求靠日志补出口, 日志也没有 (流没打开, 行晚于 300 ms) 时 `chains` 为空, 结论按其余阶段给出
- 从日志补的 `chains` 至多两级 (出口与规则目标); 拨号失败时只知道规则目标 (可能是组), 节点阶段测的就是这个组
- 切换后被断开的程序会看到一次连接重置, 需要自己重连 (浏览器会)

## Testing

- `go test ./internal/clientprofile -run 'Diagnose|SelectGroupCloses|RestoredSelections|CloseOnSwitch|FindDiagnose'`
- `go test ./internal/clientprofile -run 'ConnectionLog|DeadExit'` (挑行; 假监听器收下请求即关闭, 假日志按其源端口给拨号错误: 节点出口判 `node_down`, DIRECT 判 `target_slow`)
- `go test ./internal/dataplane/mihomo -run 'CloseConnectionsVia|ChainVia|DiagnoseController|DiagnoseListener|ConnectionLog'` (Mihomo 原格式的 match / dial 行, `level=info` 流)
- `go test ./internal/api -run 'ClientCloseOnSwitch|ClientDiagnose'`, `go test ./cmd/hx-pxyd -run Diagnose`
- Qt: `ctest -R diagnose` (解析, 链路文字, 结论标签, `closeOnSwitch` 缺省为真)

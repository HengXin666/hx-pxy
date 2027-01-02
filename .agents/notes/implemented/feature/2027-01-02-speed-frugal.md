# Agent Note: 测速省流量 (自动抽样默认关, 轻量手动测试, 测速流量账本)

Status: implemented

Decision-ID: speed-frugal

## Code

- `internal/clientprofile/speed_sampler.go`
- `internal/store/client_speed_spend.go`

## Problem

Issue #253, 机主: 「别测太多, 我一个订阅每月才 100 GB 流量, 光测试就用那么多, 本末倒置」。#259 的自动抽样默认开, 每天 300 MB (约 9 GB/月), 每次最多 12 MB;
手动多目的地测试一次最多 32 MB (4 × 8 MB)。被取消的抽样不落库, 也就不算进预算。

## Decision

- 自动抽样默认关。旧设置没改过的 (`dailyMB` 没给或还是旧默认 300, 没有 `chosen`) 读成关; 改过预算的视为用户选过, 保留开关。PUT 会写 `chosen: true`
- 预算按月: 用户的 `monthlyMB` 优先 (算全部自动字节); 否则当前订阅 `subscription-userinfo` 总额的 1% (100 GB → 1 GB/月), 不知道总额 500 MB, 只算该订阅下的自动字节
- 每次抽样一个目的地 (`cloudflare`/`apple` 轮换, 不测视频), ≤ 2 MB / 5 s, 速率稳定提前停; 同一节点 6 h 内不重抽 (看账本, 被取消的也算)
- 手动测试默认 `light`: 两个 CDN, 每个 1 MB, 合计 ≤ 2 MB (请求里更大的上限也压到这), 稳了就停; `full` (含视频, 8 MB/个) 要 `mode=full` 显式给; 结果带 `bytesUsed`
- 记账 (迁移 53): 新表 `client_speed_spend` 记每次测试实际读到的字节 (计数在读 body 的地方, 失败/取消都算), 带当前订阅; `GET /speed/sampler` 的 `traffic` 给日/月/按订阅合计。行保留 62 天
- 延迟测试不变; 抽样 tick 仍是 20 分钟 (智能选配借用这个节奏)

## Alternatives considered

- 只调小默认值不记账: 被取消的抽样仍然不计, 界面也看不到测速花了多少, 否决
- 用 `client_speed_results` 的 `total_bytes` 算预算: 只有跑完的才有行, 而且 `tested_at` 的时间格式 (`speedTimeLayout`) 以星期开头, 丢了小时, 不能按文本比较时间; 新账本用定宽 UTC 时间

## Consequences

- `client_speed_results.tested_at` 的格式问题 (见上) 仍在, 影响 `NodeSpeeds` 的 `testedAt` 与 24 h 刷新判断; 另开修
- 按流量计费仍由用户手动标, 不读系统计量连接状态

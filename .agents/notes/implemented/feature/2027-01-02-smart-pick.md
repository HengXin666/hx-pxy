# Agent Note: 智能选配 v1 (用途 × 地区槽)

Status: implemented

Decision-ID: smart-pick

## Code

- `internal/clientprofile/smartpick/score.go`
- `internal/clientprofile/smart_pick.go`
- `internal/api/client_smart_pick_routes.go`
- `internal/store/client_profiles.go`

## Problem

Issue #254, 机主: 「能不能智能选配?」。延迟 (URL 测试), 网速结果 (#253, 迁移 51) 和纯净档 (#258, 迁移 50, `ipaudit.BandOf`) 都已落库, 但节点仍要用户自己挑;
自动选只有开箱时的 `pickWorkingNodes` (入口组当前节点不通才换最快的), 不看网速和纯净, 也不分地区。

## Decision

- 槽 = 用途 × 地区。用途是已有的 select 组: `default` (MATCH 目标的入口组) 和 IP 验货分类组 (`已污染` 除外); 地区是 `any` 或出口国家, 先看验货国家, 再看节点名 (与看板同口径)。不新建组, 不改规则, 不要迁移; 打开的槽存元数据 `client_smart_pick`
- 一个 select 组只有一个当前成员, 所以同一用途只开一个地区, 开一个关掉同用途其它地区
- 打分在纯包 `smartpick`: 0.35 延迟 (50..1000 ms 线性) + 0.40 网速 (100 KB/s..12.5 MB/s 对数, 没测过 0.5) + 0.25 纯净档 (原生住宅 1 / 干净 0.8 / 一般 0.5 / 未知 0.3 / 污染 0), 总分 0..100; 没响应的不是候选
- 滞回: 同一候选连续 2 轮高至少 20% 才换; 当前节点没响应或不在该地区立即换。重载把组打回第一个成员时直接放回上次的选择
- 手选钉住: 钉住就是已有的「记住的选择」(`client_selections`), 因为每次 apply 都会把它选回去, 智能选配若绕过它, 下次 apply 就被改回, 两边打架。取消钉住删掉这一行 (`DeleteClientSelection`); 换之前在 `s.mu` 下再查一次, 防止用户刚好手选
- 有界: 自己的循环, 节奏借自动抽样的 `sampleTick` (20 分钟 ±25%), 每轮最多 4 个槽轮转, 用户测试时让路; 打开/取消钉住只立即评估那一个槽且挑战者清零, 所以确认换节点总要等一次 tick
- 换节点走 `switchclose` 同一条关闭路径 (原因 `autopick`), 不 bump revision, 只发 groups 事件

## Alternatives considered

- 什么都不做, 让用户看看板自己挑: 看板已经能按速度, 纯净排序, 最强理由是零风险。否决: 机主明确要自动选, 且出口会变差, 人不会每 20 分钟看一次。
- 复用 `pickWorkingNodes` 加打分: 它只在 apply 后跑, 只管入口组, 且故意不记住。否决: 需要周期性, 分地区和钉住, 塞进去会改变开箱行为。
- 每个槽编译一个新 select 组 (如「智选 · AI · 日本」): 同一用途可以多地区并存。否决: 要改编译, 规则要用户手改指向, v1 先在已有组上做。
- 用 Mihomo url-test 组: 只看延迟, 没有网速与纯净, 也没有「手选钉住」。否决。

## Consequences

- 同一用途不能同时开两个地区; 要并存需要上面否决的每槽一组方案
- 每个开着的未钉住槽每轮对组跑一次延迟测试, 大组会多一点测试流量
- Qt 界面尚未接入, 只有 API

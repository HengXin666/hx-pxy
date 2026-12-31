# Agent Note: 改钉先预览再勾选, 无替代的扣下监听器可批量删除

Status: implemented

Decision-ID: repin-preview

## Code

- `internal/api/client_repin.go`
- `client/qt/src/core/listener_repin.cpp`

## Problem

Issue #215。#210 的 `listener.Service.Repin` 只能经体检 `repin_listeners` 一键全改, 看不到改成什么。主人机器约 37 个监听器钉在退休节点上, JP 与裸 IP 的没有同地区替代, 只能去监听器页逐个手动处理。

## Decision

- `Repin(ctx, ids)`: ids 为 nil 时全改 (体检旧动作), 否则只改勾选的行; 计划不变 (`repinPlan`)。
- `DeleteWithheld(ctx, ids)`: 只删"扣下且无替代" (Reason 非空) 的行; 任一 id 不符整批拒绝 (ErrInvalid → 422), 防止客户端旧列表误删能用的监听器。一次 Apply。
- REST: `GET/POST /api/v1/client/listeners/repin`, `POST /api/v1/client/listeners/withheld/delete` (CLIENT_API §3.10.1)。写接口 `ids` 必填, 缺省不当"全部"。
- "未使用"按无替代定义: 被扣下的监听器已被编译器摘除, 本来就不承载流量; 有替代的应改钉而不是删。
- 客户端 `ListenerRepin` 读计划, 有替代的行默认勾上, 无替代的从不默认勾; 两个写各自只发自己那类勾选的 id。`RepinDialog.qml` 分"可改钉 / 没有替代"两段, 每行一个 HX-UI-Qt `CheckBox` (v0.17.0), 段头是三态全选 (部分勾选时显示横杠, 点它全选, 全选时点它全不选); 行按下标取数据, 勾选不重建行, 勾号能画出来; 删除前 ConfirmDialog 列出名字。体检 `repin_listeners` 的按钮改为「预览改钉」打开它; 中转页横幅同样打开它, 只对本机守护进程显示。

## Alternatives considered

- 什么都不做, 保留体检一键全改: 最强理由是零代码且 #210 刚合。否决: 主人看不到改成哪个节点, 无替代的行仍要逐个去监听器页删。
- 复用监听器页逐行编辑: 最强理由是已有界面。否决: 37 行逐个点, 且看不到同地区替代建议。
- 删除接口不传 ids 时删全部无替代行: 否决, 客户端列表过期时会误删; 必须显式勾选。
- 每行沿用 ToggleSwitch, 段头用「全选 / 全不选」按钮: 最强理由是不用等组件库发版。否决: 开关读作"打开某个设置", 不是"把这一行算进去"; 按钮看不出只勾了一部分。CheckBox 先加进 HX-UI-Qt (#41) 再钉标签, 不在本仓库分叉。

## Consequences

- 体检不再盲改, 多一步预览确认。
- 删除是持久改动, 只允许无替代的扣下行, 能用的监听器不会被这个入口删掉。
- mock (`client/qt/mock/repin.go`) 37 行 (30 可改钉, 4 JP 无替代, 3 裸 IP), CI 截图 overview-checkup-repin, relay-repin。

# 改钉先预览再勾选, 无替代的扣下监听器可批量删除 (#215)

## 背景
#210 的 listener.Service.Repin 只能经体检 `repin_listeners` 一键全改, 看不到改成什么。主人机器约 37 个监听器钉在退休节点上, JP 与裸 IP 的没有同地区替代, 只能手动处理。

## 做法
- `Repin(ctx, ids)`: ids 为 nil 时全改 (体检旧动作), 否则只改勾选的行; 计划不变 (repinPlan)。
- `DeleteWithheld(ctx, ids)`: 只删"扣下且无替代" (Reason 非空) 的行; 任一 id 不符整批拒绝 (ErrInvalid → 422), 防止客户端旧列表误删能用的监听器。一次 Apply。
- REST: `GET/POST /api/v1/client/listeners/repin`, `POST /api/v1/client/listeners/withheld/delete` (CLIENT_API §3.10.1)。写接口 `ids` 必填, 缺省不当"全部"。
- "未使用"按无替代定义: 被扣下的监听器已被编译器摘除, 本来就不承载流量, 有替代的应改钉而不是删。

## 验证
internal/listener/repin_test.go, internal/api/client_repin_test.go。

## 客户端
- `ListenerRepin` (src/core/listener_repin.*): 读计划, 有替代的行默认勾上, 无替代的从不默认勾; 两个写各自只发自己那类勾选的 id。
- `RepinDialog.qml`: 分"可改钉 / 没有替代"两段, 每段全选; 删除前 ConfirmDialog 列出名字。体检里 `repin_listeners` 的按钮改为「预览改钉」打开它 (不再盲改); 中转页 (代理服务就是监听器) 横幅同样打开它, 只对本机守护进程显示。
- HX-UI-Qt 没有 CheckBox, 沿用修复环境预览的 ToggleSwitch; 若要真正的复选框应加到 HX-UI-Qt。
- mock: client/qt/mock/repin.go 37 行 (30 可改钉, 4 JP 无替代, 3 裸 IP), 截图 overview-checkup-repin, relay-repin。

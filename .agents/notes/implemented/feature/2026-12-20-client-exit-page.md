# Agent Note: 桌面客户端的出口页与节点页住宅 tab (U3b)

Status: implemented

Decision-ID: client-exit-page

## Code

- `client/qt/src/core/server_groups.cpp`
- `client/qt/src/models/keyed_row_model.cpp`

## Problem

`docs/CLIENT_UNIFY.md` §7 要求 Qt 客户端有出口页 (代理组的成员, 类型, 当前选择, 串联 / 并联, 检测策略; 出站网卡与跟随;
站点别名及其作用域; 与 active profile 重名即时提示) 和节点页的住宅供应商与渠道 tab, 与 Web 控制台对齐。这些数据都在
守护进程的服务端路由 (`/api/v1/proxy-groups`, `/dataplane/status`, `/system/network/inspect`, `/routing-rules`,
`/residential/*`) 上, 客户端此前只读 `/api/v1/client/*` 与节点池。

## Implementation

- `client/qt/src/core/server_groups.{h,cpp}` (`serverGroups`): 组列表, 展开时取 `/members`, 手动组选成员, 新建, 启停, 删除
- `client/qt/src/core/server_egress.{h,cpp}` (`serverEgress`): 出站网卡, 宿主机网卡, 站点别名与启停
- `client/qt/src/core/server_residential.{h,cpp}` (`serverResidential`): 供应商测试, 渠道轮换, 删除
- `client/qt/src/models/exit_rows.{h,cpp}`, `residential_rows.{h,cpp}`: JSON 到行与请求体的纯函数
- `client/qt/src/models/keyed_row_model.{h,cpp}`: 行是 `QVariantMap` 的列表模型, 按 id 原地更新
- `client/qt/qml/ExitPage.qml`, `GroupDialog.qml`, `ResidentialView.qml`; `NodesPage.qml` 加 tab
- `client/qt/mock/pool.go`, `pool_misc.go`: 这些服务端路由的内存实现, 截图与手工检查用

## Decision

- 与节点页一样各用一个前缀为 `/api/v1` 的 `ApiClient`, 地址与令牌每次从主客户端同步; 写操作不带 If-Match
- 服务端 JSON 只在 C++ 里解析和拼装 (`exitrows::*`, `residential::*`), QML 只传 `QVariantMap` 表单; 这些函数是测试的主体
- 列表用一个按 id 的通用行模型: 刷新时 id 顺序不变就逐行 `dataChanged`, 展开后取到的成员 (`patch`) 不被刷新冲掉
- 重名分两层: 输入时用运行中的组与成员名 (`GroupModel::all`, 去掉 hx-pxy 自有组) 即时提示并禁用创建;
  守护进程仍可能回 422 `name_conflict`, 同一处显示, 文案写明数据面保持上一版
- 成员名是 `hx-node-<指纹前 16 位>`, 用 `/nodes` 的指纹换成节点显示名, 选择时仍发原名
- 站点别名页写明只作用于绑定到代理组的入站流量, TUN 与系统代理不受影响 (`CLIENT_UNIFY.md` §1.1-4)
- 住宅只做列表, 测试, 轮换, 删除; 新建与编辑留在 Web 控制台

## Alternatives considered

- **什么都不做, 出口与住宅只在 Web 控制台管理。** 最强理由: 不加代码, Web 已经完整。
  否决: §7 与 §8 U3 把出口页列为桌面验收项, 桌面用户不该为看出口与重名另开浏览器
- **复用 `ServerNodeModel` 的写法, 每种列表一个带枚举角色的模型。** 最强理由: 角色是强类型。
  否决: 五种列表要五套几乎相同的 diff 与角色样板; 类型化的部分放在纯函数里同样可测, 通用模型只管增量更新
- **住宅也做新建表单。** 最强理由: 与 Web 完全对齐。
  否决: 供应商表单含厂商预设, 一次性凭据, 多种轮换模式, 照搬会是一个大而难测的页面; 先交付查看与日常操作
- **重名只靠守护进程的 422。** 最强理由: 只有一处真相。
  否决: §7 要求即时提示; 本地检查只提前提示, 最终仍以 422 为准

## Consequences

- 出口页的数据来自服务端路由, 连到 server 形态的守护进程同样可用
- 站点别名在桌面上只能启停, 匹配项与各组的动作仍在 Web 控制台编辑
- 守护进程的组名规则 (保留名, 分隔符) 只在提交时由 422 报告

## Testing

`ctest -R exit_page`: 组行的来源, 串联, 并联, 检测文案; 成员换成节点名且刷新不丢; 新建与启停的请求体; 与配置重名本地拒绝
且不发请求; 站点别名按优先级, 引用文案与只改一项的请求体; 绑定网卡排前与解绑; 住宅供应商与渠道的文案, 测试结果。
截图: mock 守护进程上 `--screenshot-pages nodes,nodes-residential,exit,exit-dialog`, 深浅两套。

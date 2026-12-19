# Agent Note: 代理页去掉不要的代理组: 隐藏存守护进程, 删除写当前 profile 的 groups 增强层

Status: implemented

Decision-ID: client-group-hide-delete

## Code

- `client/qt/src/core/backend_groups.cpp`
- `internal/api/client.go`
- `internal/clientprofile/group_edit.go`

## Problem

用户原话 (0.2.1 反馈): 「代理」页要能直接去掉自己用不到的代理组。机场订阅动辄十几个组 (流媒体, 各地区, 广告…),
用户只用其中两三个, 其余每次都要滚过去。同一份订阅每次刷新都会把组带回来, 所以只在客户端里删掉列表项没有用;
而真的从配置里拿掉一个仍被规则或别的组引用的组, 会让那些规则静默改走别处 (Mihomo 编译时找不到目标还会整份失败)。

## Implementation

- `internal/clientprofile/group_edit.go` (隐藏列表, `DeleteGroup`)
- `internal/clientprofile/group_refs.go` (`GroupReferences`, `addSeqDelete`)
- `internal/api/client_group_edit.go`, `internal/api/client.go` (`group_referenced` 错误体)
- `docs/CLIENT_API.md` §3.3.1
- `client/qt/qml/GroupCard.qml`, `client/qt/qml/ProxiesPage.qml`, `client/qt/src/core/backend_groups.cpp`
- `client/qt/mock/group_edit.go`

## Decision

- 两种操作, 语义分开:
  - **隐藏分组**: 只是显示偏好, 不改配置不改路由。按 profile 存在守护进程的元数据 `client_hidden_groups`
    (`{"<profile id>":["组名"]}`), 所以重启后还在, Qt 与 Web 看到同一份; `GET /groups` 每组带 `userHidden`
    (配置自身的 `hidden: true` 仍是 `hidden`, 两者不混用)。代理页「显示已隐藏 (N)」临时显示并可逐个恢复。
  - **从配置中删除**: 把组名追加到当前 profile 的 `groups` 增强层 `delete` 列表 (用 yaml.v3 Node 编辑, 保留该层原有
    内容与注释), 再走与保存增强层相同的 编译校验 → 持久化 → 应用 → 失败回滚。订阅刷新后删除仍生效, 用户也能在
    配置 → 增强里看到并撤销。
- 删除前对**当前编译结果**找引用: 规则 (类型之后任一字段等于组名, 覆盖 MATCH, RULE-SET, AND/OR), sub-rules, 别的组的成员,
  节点的 `dialer-proxy`, 监听器的 `proxy`。有引用就 409 `group_referenced` 并列出 (最多 50 条加总数), 什么都不写;
  前端在确认框里把它们列给用户。

## Alternatives considered

- **什么都不做 / 复用现有: 让用户自己去 配置 → 增强 → groups 层手写 `delete`。** 最强理由: 能力已经在了, 零新接口。
  否决: 用户得知道 Verge 增强层语法和组的确切名字 (带 emoji), 也不知道哪些规则还引用它; 反馈说的正是「直接在页面上」。
- **隐藏只存在 Qt 的本地设置里。** 最强理由: 纯 UI 偏好, 不必进守护进程。否决: 用户要求所有前端一致 (Web 控制台,
  托盘菜单, 以后的远程前端), 也要随 profile 走; 守护进程已经按 profile 存了组的选择, 放在同一处最自然。
- **删除时连带修掉引用 (规则改指 DIRECT, 从别的组成员里剔除)。** 最强理由: 一键完成。否决: 这会静默改路由, 用户删的是
  「不需要的组」, 不该让 MATCH 之类的规则因此改走直连; 列出来让用户决定更安全。
- **删除写全局 merge 层或新建专用层。** 最强理由: 不碰用户已写的 groups 层。否决: 组名属于具体订阅, 全局层会误伤别的
  profile; 新层种类要改编译顺序与 Verge 导入兼容。groups 层的 `delete` 本来就是这个语义。

## Consequences

- 删除后的组若还在隐藏列表里, 列表留着那个名字 (无害; 订阅以后又带回同名组时它仍是隐藏的)。
- 隐藏和删除都让 revision +1 并推 `groups` 事件。

## Testing

internal/clientprofile/group_edit_test.go (隐藏按 profile 持久化并跨重启, 引用的各种来源被拒且不写层, 删除保留注释并应用,
`addSeqDelete` 各种层形状); internal/api/client_group_edit_test.go (路由, 409 体里的 references, If-Match)。

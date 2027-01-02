# Agent Note: 纯净档与出口国家筛选

Status: implemented

Decision-ID: purity-bands

## Code

- `internal/ipaudit/band.go`
- `internal/store/client_ip_audit.go`
- `internal/store/migrations.go` (50)
- `internal/clientprofile/board/purity.go`
- `internal/api/client_board.go`
- `client/qt/src/core/node_board_rows.cpp`
- `client/qt/qml/NodeBoardFilters.qml`

## Problem

Issue #253 w2。看板的 `region` 只由节点名认出, 名字写香港的节点出口可能在日本; 也没法按 IP 质量挑出原生住宅或把已污染的筛掉。`internal/ipaudit` 已经有等级, 类型和原生/广播, 但摘要行只存了类型和等级, 国家和 origin 只在报告 JSON 里。

## Decision

- 纯净档 `ipaudit.BandOf(type, origin, grade)`: 住宅/移动 + 原生 + A/B 为 `native-residential`, 其余 A/B 为 `clean`, C `fair`, D/F `polluted`, 没评级 `unknown`。不另算分, 不改分类组; 未知永远不算干净。
- 迁移 50 给 `client_ip_audits` 加 `country`, `origin`, 用 `json_extract` 从自己的报告或出口报告回填; 之后每次写摘要带上。看板每次请求只读摘要列, 不解析报告。
- 看板行加 `exitCountry`, `band` (没验过为 `unknown`), `ip` 里加 `country`, `origin`, `band`; 筛选 `exitCountry` (`-` 为没定位), `band`, `grade` (`unknown` 含没验过); facets 加 `exitCountries`, `bands`, `grades`, 后两者固定顺序。批量的 `filter` 同样认这三个字段。
- Qt 节点看板加「出口 / 纯净 / 等级」三行筛选和每行的纯净档徽章。Web 控制台没有节点看板, 这次不加。

## Alternatives considered

- 每次请求解析报告取国家: 零迁移。否决: 看板每 5 秒拉一次, 几千行时要反复解码大 JSON。
- 用分数阈值另定档: 否决, 会和等级两套口径; 档只是等级, 类型与 origin 的组合。

## Consequences

- 迁移前没有 `country` 的报告 (或报告不可解析) 回填为空, 下一次验货后补上。

# Agent Note: 客户端订阅接受节点列表, 转成带默认组和规则的 Clash 文档

Status: implemented

Decision-ID: convert-node-list-profiles

## Code

- `internal/clientprofile/convert.go`
- `internal/dataplane/mihomo/client_nodes.go`

## Context

issue #161。客户端 profile 原来只认完整 Clash YAML。机场不认 Verge UA 时回 base64 v2ray 链接, 添加时报 `YAML document must be a mapping`;
sing-box JSON 能解析成 mapping 但没有节点和组, 切过去全部直连; 只有 `proxies:` 的 YAML 没有规则, 走 Mihomo 默认 MATCH DIRECT。

## Problem

个人用户粘贴一条订阅链接就该能用, 不该先去找订阅转换。

## Decision

- 保存前 (`CreateProfile`, `RefreshProfile`, 本地内容更新) 调 `prepareContent`: 有 `proxy-groups` / `rules` / `proxy-providers` / `rule-providers`,
  或根本没有节点的文档原样保存; 只有 `proxies` 的 YAML 直接补组和规则; 其余交给注入的 `NodeConverter`。
- `NodeConverter` 的实现在 `dataplane/mihomo` (`ClientNodeConverter`): `nodeparse.Parse` + `convertNodeConfig`, 与服务端节点池是同一个解析器和字段映射,
  不在客户端再解析一遍订阅格式 (AGENTS.md §3)。clientprofile 不能 import mihomo (反向依赖), 所以注入。
- 生成的文档 = 节点 + 「节点选择」(select) + 「自动选择」(url-test) + 五条默认规则, 用 yaml.Marshal 编码 (不拼字符串), 首行注释记来源格式,
  `GET /profiles` 读首行给 `sourceFormat`, 不必为列表解析每份文档。
- DNS 不写进生成的文档: 编译时基础文档的 DNS 来自 systemsettings 默认值, 与服务端一致。

## Alternatives considered

- **什么都不做 / 复用现有 (只认 Clash YAML, 让用户自己找订阅转换)。** 最强理由: Clash Verge Rev 也只认 YAML, 订阅服务端多数按 UA 给 YAML。
  否决: 不认 UA 的机场和自建节点 (分享链接) 用户无路可走; 服务端已经有完整的解析器, 只差接上。
- **编译时 (Compose) 再转换, 存原文。** 最强理由: 原文保真, 规则更新后旧订阅也跟着变。否决: 每次编译都要解析整份节点列表 (机主 6739 个节点),
  且 `GET /profiles/{id}/content` 和增强层看到的不是 Mihomo 真正用的文档。
- **转换搬进 nodeparse。** 最强理由: 不用注入。否决: Mihomo 字段映射依赖 store 的住宅键, 属于数据面; 搬动是大改动。
- **用 subconverter 那样的完整规则模板 (广告, 流媒体分组)。** 最强理由: 更像机场模板。否决: 默认值要少而稳, 自定义走增强层。

## Consequences

- 转换后的订阅用 GEOSITE/GEOIP, 依赖守护进程种下的 geo 数据 (已有 `SeedBundledGeoData`); `mihomo -t` 校验通过 (v1.19.36)。
- 自动更新每次都重新转换, 节点名去重规则稳定, 用户在「节点选择」里的选择按名字保留。

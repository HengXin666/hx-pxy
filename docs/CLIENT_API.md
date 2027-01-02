# 客户端形态 API 契约 (v1)

`docs/CLIENT.md` 的 P0/P1 落地契约。Qt6 客户端与 Web 控制台都只用这里的接口, 两端同步靠 §4 的事件流。
后端在有客户端层时注册这些路由: `HX_PXY_PROFILE=client`, 或 server 形态加 `HX_PXY_CLIENT_LAYER=1` (桌面守护进程,
127.0.0.1:19090, 见 `docs/CLIENT_UNIFY.md`); 没有客户端层的 server 形态不注册 (返回 404)。

## 1. 连接与鉴权

- 地址: 现有管理 API `HX_PXY_LISTEN`, 前缀 `/api/v1/client`。Qt 客户端只用内置守护进程的 `127.0.0.1:19390`
  (除非 `HX_PXY_URL` 或设置页另指地址); `127.0.0.1:19090` 是服务端形态的默认地址, 客户端从不去连
- 鉴权二选一: 现有管理员 Session (Web 控制台), 或本机令牌 `Authorization: Bearer <token>`
- 本机令牌: 客户端层首次启动时生成 32 字节随机值, hex 写入 `$HX_PXY_DATA_DIR/client-token` (权限 0600);
  Qt 客户端按 `HX_PXY_CLIENT_TOKEN_FILE` > `system/info` 公布的 `client_token_file` (§1.1) > `~/.local/share/hx-pxy/client-token` > 数据目录 读取
- **本机令牌 = 本机管理员**: 对全部 `/api/v1/*` 有效 (服务端路由也是), 无需 CSRF, 与 API Key 一样受"API 不得新建组"护栏约束;
  `/api/v1/terminal/*` 不认本机令牌 (仍要管理员会话 + 2FA)
- 只接受**直连环回**: `RemoteAddr` 为环回, 且请求不带 `X-Forwarded-For` / `X-Real-IP` / `Forwarded` / `X-Forwarded-Host`
  (同机反代转进来的请求也是环回地址); 令牌比较用常量时间
- 错误体统一 `{"error":{"code":"<slug>","message":"<人读>"}}`, 前端只看 `code`
- `GET /health/ready` (免鉴权): 200 `{"status":"ready"}`; 未就绪 503 `{"status":"not_ready"}`, 数据面有东西要跑 (状态不是
  `idle`) 却没在跑时 503 `{"status":"not_ready","reason":"dataplane_not_running"}` (R13); `/health/live` 不看数据面
- 启动期间 (监听已绑定, 初始化未完成, #108): `/health/live` 200 `{"status":"live"}`, `/health/ready` 503
  `{"status":"not_ready","reason":"starting"}`, 其他任何路径 503 `{"error":{"code":"starting",…}}`; 两个 503 都带
  `Retry-After: 1`。客户端应把 `starting` 当作「守护进程在, 稍后重试」, 不当作服务端形态或不可用。初始化完成后换成
  完整 API; systemd 以 `NOTIFY_SOCKET` 运行时, 此刻发 `READY=1`

### 1.1 发现: `GET /api/v1/system/info`

本机直连调用免鉴权 (其他来源照常要管理员凭据), 前端在拿到令牌之前用它判断这个守护进程能不能用:
```json
{
  "application": "HX-Pxy", "version": "…", "profile": "server",
  "features": ["auth","client","dataplane","events","listeners","nodes","proxy-groups","settings","subscriptions","…"],
  "revision": 1797663994992,
  "api_level": 2,
  "capabilities": ["client.delay-batch", "client.forwards", "client.restart-event", "handover"],
  "schema_newer": false,
  "schema": {"version": 46, "supported": 46},
  "client_token_file": "/home/hx/…/rundata/client-token",
  "mcp": {"url": "http://127.0.0.1:19390/api/v1/mcp", "auth": "bearer", "tokenFile": "/home/hx/…/rundata/client-token",
          "skill": "https://github.com/HengXin666/hx-pxy/blob/main/skills/hx-pxy/SKILL.md", "lastCallAt": "2026-12-22T07:00:00Z"}
}
```
- `features` 是已注册的服务族, `client` 表示有客户端层, `forwards` 表示有端口映射 (§3.8); 老版本没有 `features` 字段 (前端退回探测 `/api/v1/client/status`, 404 即无客户端层)
- `api_level` (#111): 整数, API 每有前端必须先知道的增改就加一; 没有这个字段的守护进程按 1。当前为 2
- `capabilities` (#111): 比 features 细的能力, 排序。`client.restart-event`: 事件流在关闭前发 `restarting` (§4);
  `handover`: 有客户端层, 重启时接管在跑的 Mihomo 与端口映射, 前端可以重启它而不断流量; `client.forwards`: 有 §3.8; `client.delay-batch`: 有 `POST /proxies/delay` (§3.3)。
  前端按能力而不是 404 判断, 不认识的能力忽略
- `schema` (#111): `version` 是数据库的 schema 版本 (迁移之后; 比程序新时不迁移, 即库自己的), `supported` 是程序认识的
  最新版本; `compat_from` (仍能读写当前库的最老程序版本) 在 store 记录 expand/contract 迁移之前省略。Qt 客户端在
  `schema_newer` 或 `version > supported` 时不替换这个守护进程
- `client_token_file` 只在有客户端层且调用者是本机直连时出现; `revision` 同 §4.1
- `mcp` (§8): 守护进程提供 MCP 工具时出现 (有客户端层或路由规则), 不含任何秘密。`url` 用调用者请求里的 Host 拼出;
  `auth: "bearer"` 即 §1 的本机令牌; `tokenFile` 同 `client_token_file` 的出现条件; `lastCallAt` 是最近一次 `tools/call`
  (RFC 3339, 进程内存, 还没调用过时省略)
- `schema_newer: true`: 数据库由更新版本的 hx-pxy 写过 (降级后运行旧版本), 守护进程不迁移, 以只读安全模式服务:
  读照常, 数据面照常, 除登录 / 登出 / 2FA 校验与远程转发外, 所有 `/api/*` 写请求返回 503 `{"error":{"code":"schema_newer"}}`;
  前端应提示升级. 客户端 `GET /status` 同样带 `schemaNewer`

## 2. 状态版本

- 守护进程维护单调递增的 `revision` (uint64, 进程内存 + 启动时从 0 开始即可, 前端只比较相等)
- 每个会改变 §3 任一资源的写操作成功后 `revision++`, 并在事件流推 `state`
- 写请求可带 `If-Match: <revision>`; 不相等返回 409 `{"error":{"code":"revision_conflict"}}`; 不带则不校验
- 每个响应带头 `X-HX-Revision: <revision>`

## 3. 资源

### 3.1 状态

`GET /status`
```json
{
  "revision": 42,
  "mode": "rule",
  "tun": {"enabled": false, "available": true, "reason": "", "bypassReason": "", "active": false, "activeReason": ""},
  "tunBypass": {"domains": ["wetype.weixin.qq.com"], "cidrs": [], "uids": []},
  "systemProxy": {"enabled": true, "applied": true, "desktop": "kde", "bypass": ["localhost","127.0.0.0/8","::1"]},
  "ports": {"mixed": 7897, "socks": 0, "http": 0, "probe": 0, "fetch": 0, "diagnose": 0, "sharedInbound": 7890, "entry": 7880,
            "configured": {"mixed": 7897, "socks": 0, "http": 0}},
  "activeProfile": "p_良心云",
  "dataplane": {"running": true, "version": "v1.19.29", "lastApplyError": "", "coexist": ""},
  "foreignTun": [],
  "foreignProxy": {"processes": [], "tun": []},
  "closeOnSwitch": true,
  "switchClose": "smart",
  "modeNotice": "",
  "blockPCDN": true,
  "routeGoogleAI": true,
  "schemaNewer": false
}
```
- `mode`: `rule` | `global` | `direct`
- `modeNotice`: 守护进程没问用户就改了什么, 平时为空。`left_global`: 启动时设置里存着 `global` 但从没有人经 `PUT /mode` 选过,
  于是在第一次应用前改回 `rule`, 只做一次 (老库落在全局, 国内站也绕代理)。任何一次 `PUT /mode` (选全局也算) 记下「用户选过」并清空它,
  之后不再改。前端据此提示一次并给「切回全局」(#192)
- 应用一份文档后 (启用, 刷新, Mihomo 重启后跟上) 守护进程检查入口组: `MATCH` 规则指向的组, 全局模式下还有 `GLOBAL`。
  入口组是 select, 用户没选过 (没有记下的选择), 当前成员对 `gstatic 204` 3 秒内不回时, 换到能回的成员里延迟最低的 (DIRECT / REJECT 不选);
  这次换不记成用户选择, 下次应用再查一遍。全局模式下 `GLOBAL` 停在 `DIRECT` 且用户没选过时指向入口组 (否则全局一个字节都不走代理)。
  用户经 `PUT /groups/{name}` 选的成员原样恢复, 不再改 (#192)
- 前端「已连接」看事实不看开关: `tun.enabled && tun.active` 或 `systemProxy.enabled && systemProxy.applied`, 且 `dataplane.running`,
  `lastApplyError` 为空; 否则给出原因 (客户端 `ClientStatus::connectionOf`)
- `ports.mixed` / `socks` / `http` 是数据面**实际在听**的客户端端口: 配置的端口被别的进程 (如旁边的 Clash Verge) 占着时,
  数据面挪到下一个空闲端口 (`/dataplane` 的 `conflicts[].moved_to`), 这里报挪后的端口; 运行的文档没带上的端口为 0。
  数据面没在跑时等于配置值。`ports.configured` 恒为设置里存的值。系统代理, 它的读回 (`systemProxy.applied`) 与诊断都走实际端口
- `dataplane.coexist`: `foreign_tun` 表示别的程序的 TUN 接管着默认路由 (`foreignTun` 非空) 且我们的 TUN 没开,
  运行的文档为它让路: 出站不绑出口网卡 (不写 `interface-name`), DNS 不用 fake-ip (改 `redir-host`, 去掉 `fake-ip-*`),
  跟系统路由走; 平时为空。详见 `CLIENT.md` §12「与别的 TUN 共存」
- `tun.available=false` 时 `reason` 为 code: `no_capability` (Mihomo 没有 CAP_NET_ADMIN) | `foreign_tun` (发现接管默认路由的别的 TUN, 名字在 `foreignTun`; 只路由部分网段的 TUN 如 `tailscale0` 与我们的 TUN 共存, 不算)
- `foreignProxy`: Clash Verge 的残留, 只读检测, 不改系统 (#51 R3)。`processes` 与 `tun` 恒为数组, 什么都没有时两者为空且没有 `service`
  - `service` (只在 `clash-verge-service.service` 这个 system unit 存在时出现): `{"name":"clash-verge-service.service","enabled":true,"active":true,"unitFileState":"enabled","activeState":"active"}`;
    `enabled` = `systemctl is-enabled` 为 `enabled` / `enabled-runtime` / `alias` / `indirect` / `generated` (开机自启), `active` = `is-active` 为 `active` / `activating` / `reloading`; 没有 systemctl 时不出现
  - `processes`: `[{"pid":812,"comm":"verge-mihomo"}]`, 扫 `/proc/*/comm` 里的 `verge-mihomo` / `verge-mihomo-alpha` / `clash-verge` / `clash-verge-service`; `comm` 是内核截断到 15 字符的名字 (如 `clash-verge-ser`)
  - `tun`: `foreignTun` 中算作 Verge 的那些: 名为 `Meta` (Verge Mihomo 默认 TUN 名) 的, 或已发现 Verge unit / 进程时全部外来 TUN
  - unit 与进程的结果缓存 10 秒, 轮询 `/status` 不会每次都跑 systemctl; 守护进程启动时发现残留会打一条 warn 日志
- `systemProxy.desktop`: `kde` | `gnome` | `env` (都不是时只写环境文件)
- `enabled` 是开关 (设置里存的意图), 下面两个是事实 (R13, `RELIABILITY.md` §12.3):
  - `tun.active`: 数据面在跑, 它接受的文档打开了 TUN, 且受管设备 `hx-pxy-tun` 是 up; `tun.activeReason` 只在
    `enabled=true` 且 `active=false` 时非空, 取值 `dataplane_not_running` (数据面没在跑) | `withheld` (文档没带 TUN,
    如编译时有别的 TUN; 原因已知时看 `tun.reason`: `foreign_tun` / `no_capability`) | `device_down` (文档带了, 设备不在或没 up);
    `enabled=false` 时 `active=false`、`activeReason=""`。前端按 code 判断, 不拆字符串
  - `systemProxy.applied`: 桌面当前的代理读回来指向 `127.0.0.1:<mixed>` (KDE: `ProxyType=1` 且 `httpProxy`/`httpsProxy` 指向它;
    GNOME: `mode='manual'` 且 http/https 的 host/port 匹配; `env`: 环境文件里 `http_proxy`/`https_proxy` 匹配);
    `enabled=false` 或读不回来时为 false。用户在桌面设置里改掉后它变 false, KDE/GNOME 的读回缓存 5 秒。
    本机存在多个后端时 (KDE 会话里 kioslaverc 与 GSettings 同在) 要求每个后端都指向它 (#181)
- `systemProxy.backends`: 本机存在的每个代理后端的当前值, 开关开或关都报, 顺序固定 `kde`, `gsettings`, `env`:
  `[{"name":"gsettings","mode":"manual","host":"127.0.0.1","port":12334,"source":"gsettings org.gnome.system.proxy"}]`。
  `mode` 为 `none` | `manual` | `auto` | `other`; `host`/`port` 是 HTTP 代理, 只在 `manual` 时有值; 读失败时带 `error`,
  其余字段为空。与 `applied` 共用 5 秒缓存

- `role`: `{"current":"service","reason":"verge_detected","summary":"服务: ...","takeover":["verge_gui","verge_core","verge_autostart","tun"]}`。
  `current` 为 `service` | `desktop` (`CLIENT.md` §18); `reason` 为 `user` | `verge_detected` | `foreign_tun` | `no_other_proxy`;
  `takeover` 是切到桌面代理会接管的东西, 取值 `verge_gui` `verge_core` `verge_autostart` `foreign_tun` `tun` `system_proxy`, 桌面代理角色里为空数组。
  服务角色里 `tun.enabled` 与 `systemProxy.enabled` 读作 false, `tun.available=false`, `tun.reason=service_role`

`PUT /role` `{"role":"desktop","confirm":true}` → 新的 `/status`; 切到桌面代理且 `role.takeover` 非空而没有 `confirm` 时 409
`{"code":"confirmation_required"}`, 什么都不改; 非法值 400 `invalid_request`。服务角色里 `PUT /tun` / `PUT /system-proxy` 打开时 409 `{"code":"service_role"}`
`PUT /mode` `{"mode":"global"}` → 新的 `/status`; 记下用户选过模式, 清空 `modeNotice`
`PUT /tun` `{"enabled":true}` → 新的 `/status`; 不可用时 409 `{"code":"tun_unavailable"}`
`PUT /tun-bypass` `{"domains":["wetype.weixin.qq.com"],"cidrs":["203.0.113.0/24"],"uids":[1001]}` → 新的 `/status`; 整表替换,
域名按后缀匹配 (含子域), 规范化为小写去重排序; 非法值 400 `invalid_request`。只在 TUN 打开时生效, 见 `CLIENT.md` §12。
`tun.bypassReason` 非空 (`no_capability`) 表示守护进程没有 CAP_NET_ADMIN, 绕过路由没法写
`PUT /system-proxy` `{"enabled":true}` → 新的 `/status`
`PUT /close-on-switch` `{"mode":"smart"}` (或旧的 `{"enabled":false}`) → 新的 `/status`; `switchClose` 为 `all` / `smart` (默认) / `off`,
`closeOnSwitch` 是它不等于 `off` (老前端只读这个)。`{"enabled":true}` 保留已是 `all` / `smart` 的模式, 从 `off` 打开时为 `smart`;
未知模式或两者都没给 400 `invalid_request`。旧设置只有 `closeOnSwitch` 时 true 读作 `smart`, false 读作 `off`。
组换了出口 (用户选择, 自动选, 恢复到不同成员, 住宅轮换, url-test / fallback 自己换, 配置删掉节点) 后关闭链路 (`chains`) 里经原成员到这个组的连接;
`smart` 在原成员还通时保留目的端口 22 与超过 5 分钟仍在走流量的连接, 原成员不通时全部关闭。规则见 `CLIENT.md` §13。
选同一个成员, 恢复到组当前成员, 测试入口 `hx-probe` 都不关。不改数据面文档, 不触发应用
`PUT /block-pcdn` `{"enabled":false}` → 新的 `/status`; `blockPCDN` (默认 true, 旧设置没有这个字段也读作 true; 老守护进程不报这个字段,
前端读作 false): 编译时在订阅与增强层的全部规则之前 REJECT 内置的 PCDN / P2P 名单 (§5), 服务与桌面代理两种角色都生效; 立即应用
`PUT /google-ai-route` `{"enabled":false}` → 新的 `/status`; `routeGoogleAI` (默认 true, 旧设置没有这个字段也读作 true; 老守护进程不报,
前端读作 false): `Gemini 可用` 分类组 (§3.12) 有成员时, 编译时把内置 Google AI 名单在订阅与增强层规则之前送进 url-test 组 `hx-google-ai` (§5, #235); 立即应用

### 3.2 配置 (Clash 订阅 + 增强层)

一个 profile 是一份完整 Clash/Mihomo 配置 (远程订阅或本地文本) 加一串增强层, 语义与 Clash Verge Rev 相同:

| kind | 内容 | 语义 |
|---|---|---|
| `merge` | YAML | 深合并进配置; 支持 `prepend-rules` `append-rules` `prepend-proxies` `append-proxies` `prepend-proxy-groups` `append-proxy-groups` |
| `rules` | YAML `{prepend:[], append:[], delete:[]}` | 规则表前插 / 后插 (在 MATCH 之前) / 删除完全相同的条目 |
| `proxies` | YAML `{prepend:[], append:[], delete:[]}` | 节点; `delete` 按名字 |
| `groups` | YAML `{prepend:[], append:[], delete:[]}` | 代理组; `delete` 按名字 |
| `script` | JS `function main(config, profileName) { return config }` | 最后执行, 2 秒超时 |

编译顺序: 订阅原文 → 本 profile 的 merge → rules → proxies → groups → script → 全局 merge → 全局 script → 客户端覆盖 (§5)。

`GET /profiles`
```json
{"active":"p_1","items":[{"id":"p_1","name":"良心云","type":"remote","urlMasked":"https://example.com/…","updatedAt":"2026-12-18T23:32:00Z",
  "autoUpdateMinutes":1440,"usage":{"upload":12805313808,"download":11086932053,"total":549755813888,"expire":"2027-01-03T00:00:00Z"},
  "lastError":"","nextUpdateAt":"2026-12-19T23:32:00Z","sourceFormat":"clash"}]}
```
- `POST /profiles` `{"name":"vps","type":"remote","url":"https://…","autoUpdateMinutes":1440}` 或 `{"name":"x","type":"local","content":"<yaml>"}` → 新条目
  - 远程订阅的 `name` 可以留空: 依次取响应头 `Profile-Title` (可写成 `base64:<文本>`), `Content-Disposition` 的文件名 (去掉 `.yaml` 等扩展名), 链接的域名 (去掉 `www.`), 与 Clash Verge Rev 相同; 本地配置仍必须给名字
  - 不带 `autoUpdateMinutes` 时远程订阅取响应头 `Profile-Update-Interval` (小时) × 60, 没有就 1440; 显式 `0` 是不自动更新。
    桌面客户端的添加框默认「跟随订阅」(不带这个字段), 另有每 6 小时 / 每天 / 不自动更新
  - 还没有启用的配置时 (`activeProfile` 为空), 新建的第一个配置同时启用, 等于随后 `PUT /profiles/active`; 启用失败时配置照样保存,
    仍不启用, 响应照常 201 (#192)
  - 下载或转换失败的 `message` / `lastError` 是中文的原因加该怎么办, 原文放在末尾括号里, 如
    `订阅服务器找不到这个链接 (404): 链接可能复制错了或已被重置, 去机场网站重新复制 (direct: subscription server returned HTTP 404; …)`;
    既不是 Clash 配置也不是节点列表时说「这不是一份订阅」。前端原样显示, 不拆字符串
  - 内容不必是完整 Clash 配置: 没有 `proxy-groups` / `rules` / `proxy-providers` 的订阅 (base64 v2ray 链接, 一行一个分享链接, sing-box JSON,
    只有 `proxies:` 的 YAML) 用服务端节点池同一个解析器 (`nodeparse`) 转成 Clash 文档再保存: 两个组「节点选择」(select: 自动选择, 全部节点, DIRECT) 与
    「自动选择」(url-test, gstatic 204, 300 s, 容差 50), 规则 `GEOSITE,private` / `GEOIP,private` / `GEOSITE,cn` / `GEOIP,CN` 直连, 其余 `MATCH,节点选择`;
    重名节点改成 `名字 2`。只有 `proxies:` 的 YAML 原样保留节点字段和其他键 (如 `dns`)。转换后一个可用节点都没有时 422 `compile_failed`, 刷新时保留上一份
  - `sourceFormat`: `clash` (原样保存) 或转换来源 `uri-list` / `base64-uri-list` / `sing-box-json` / `clash-proxies`; 存的文本首行 `# hx-pxy: converted from <格式>, <n> nodes`
  - `nextUpdateAt`: `updatedAt + autoUpdateMinutes`, 本地或不自动更新时为 `null`; 上次失败时按 1, 5, 15 分钟重试, 会比它早
- `PUT /profiles/{id}` 改名, 地址, 间隔; `DELETE /profiles/{id}` (不能删 active, 409 `profile_active`)
- `POST /profiles/{id}/refresh` → 条目; 先直连下载, 失败且有 active profile 时经 `hx-fastest` 抓取监听再试一次; 都失败保留上一份, `lastError` 写原因. `autoUpdateMinutes` 到期的自动更新失败后按 1, 5, 15 分钟重试, 之后按间隔
- `PUT /profiles/active` `{"id":"p_2"}` → `/status`; 编译或应用失败回滚并 422 `{"code":"compile_failed","message":"…"}`
- `GET /profiles/{id}/content` → 订阅原文 (text/yaml); 订阅里的密码等原样返回, 只发给已鉴权的本机前端
- `GET /enhancements/{scope}/{kind}` → text; `PUT` 同路径, body 为 text; `scope` 为 profile id 或 `global`
  保存时先编译校验, 失败 422 并不保存; 保存成功且 scope 属于 active profile 或 global 时立即应用
- `POST /import/verge` `{"dir":""}` (空 = `~/.local/share/io.github.clash-verge-rev.clash-verge-rev`) →
  `{"profiles":2,"enhancements":11,"active":"p_1","skipped":["…原因…"]}`; 导入 profiles.yaml 的 remote/local 条目及其 option 链,
  全局 `Merge.yaml` / `Script.js`, 每组已选节点 (`selected`), 以及 verge.yaml 的端口与系统代理开关; 重复导入按 Verge uid 覆盖, 不产生重复

### 3.3 代理组与节点

`GET /groups` (顺序同配置; 含 GLOBAL)
```json
[{"name":"良心云","type":"select","now":"🇺🇸美国洛杉矶01","hidden":false,"icon":"",
  "all":[{"name":"🇺🇸美国洛杉矶01","type":"vless","udp":true,"delay":182,"alive":true,"origin":"proxy","region":"US"}]}]
```
- 成员的 `origin`: `builtin` (DIRECT, REJECT), `group` (订阅的组), `egress` (hx-pxyd 自己的出口组, 整组), `proxy` (订阅节点);
  `region` 是名字认出的 ISO 地区 (与 §3.13 看板同一套, 认不出不给); `placeholder: true` 是订阅塞的信息条 (剩余流量, 套餐到期), 不是能选能测的节点。旧守护进程三个字段都不给
- GLOBAL 由守护进程写进配置 (订阅自带 GLOBAL 时用订阅的): `DIRECT`, `REJECT`, 订阅的组, 出口组整组, 订阅自己的节点 (去掉占位);
  不含出口组里的节点 (`hx-node-*`), 它们只经出口组本身使用
- `type` 用配置里的写法: `select` `url-test` `fallback` `load-balance` `relay` (Mihomo 运行时的 `Selector` 等已换算)
- `PUT /groups/{name}` `{"now":"节点名"}` → 该组; 选择持久化 (按 profile 记住, 切回时恢复); 成员变了时按 `switchClose` 关闭经原成员的连接 (§3.1)
- `POST /groups/{name}/delay` `{"url":"https://www.gstatic.com/generate_204","timeoutMs":5000}` → `{"节点名":182,"另一个":0}` (0 = 超时)
- `POST /proxies/{name}/delay` 同上 → `{"delay":182}`。这两个是 Mihomo 的 URL 测试: 每次新建到节点的连接, 含握手 (Verge 的「延迟」)
- `POST /proxies/delay` `{"names":["a","b"],"url":"…","timeoutMs":5000}` → `application/x-ndjson`, 一行一个结果
  `{"name":"a","delay":182}` (0 = 超时, 未知节点也是 0), 到一个写一个, 顺序不定; 最后一行 `{"done":true}`, 或中途停下时
  `{"error":{"code":"dataplane_not_running","message":"…"}}`。守护进程用 64 个 worker 跑 (所有批次共享), 断开即取消,
  整批结束才推一次 groups。`names` 去重, 1 到 20000 个, body 最大 4 MiB; 开始前的错误照常是 4xx/5xx 错误体。
  能力 `client.delay-batch` (§1.1)
- `POST /proxies/{name}/real-delay` 同上 → `{"node":"🇺🇸美国01","delay":96,"cold":231,"error":""}`: 真延迟。经测试入口 (§3.5)
  对该节点发两次请求, `cold` 是第一次 (握手 + 请求), `delay` 是复用隧道的第二次, 即连上之后的往返; 0 + `error` 为失败。
  `name` 是组时测它当前选中的节点 (`node` 给出实际节点)。同一时刻只跑一个测试, 忙时 409 `probe_busy`
- `POST /groups/{name}/best` 同 delay 的 body, 带 If-Match → `{"group":"节点选择","now":"🇯🇵日本03","delay":89,"delays":{…}}`:
  优选, 测整组后选中最快的可用成员 (并列取靠前的); 全部超时则 `now` 为空且不改选择; 只对 `select` 组, 其余 400

前端的「整组测速 / 优选」在守护进程有 `client.delay-batch` 时一次调用 `POST /proxies/delay`, 否则逐个节点调用
`POST /proxies/{name}/delay` (客户端并发上限 8); 「真延迟整组」逐个调用 `/real-delay` (一次一个); 每个结果一到就更新对应节点; 优选在全部结果回来后由前端 `PUT /groups/{name}` 选中最快者。
`/groups/{name}/delay` 与 `/best` 保留给一次拿全量结果的调用方。

#### 3.3.1 隐藏与删除代理组

- `GET /groups` 每组带 `userHidden`: 用户在 代理 页隐藏了它 (与配置自身的 `hidden: true` 无关)。隐藏只影响显示, 不改配置与路由
- `GET /groups/hidden` → `{"profile":"p_1","names":["多余"]}` (当前 profile 的隐藏列表, 按名字排序)
- `PUT /groups/{name}/hidden` `{"hidden":true}` (带 If-Match) → 同上。按 profile 存在守护进程里 (元数据 `client_hidden_groups`),
  重启后仍在, 所有前端一致; 切换 profile 各有各的列表。隐藏不存在的组 404, 取消隐藏总是成功; 没有 active profile 时 400
- `DELETE /groups/{name}` (带 If-Match) → `{"group":"多余","scope":"p_1","kind":"groups"}`: 把组名加进当前 profile 的 `groups`
  增强层的 `delete` 列表 (保留该层原有内容与注释), 编译校验后应用; 可在 配置 → 增强 里看到并撤销。
  仍被引用时不删, 409:
  ```json
  {"error":{"code":"group_referenced","message":"…","group":"节点选择","total":2,
    "references":[{"kind":"rule","name":"MATCH,节点选择"},{"kind":"group","name":"自动"}]}}
  ```
  `kind`: `rule` (规则的任一目标字段, 含 MATCH, RULE-SET, AND/OR) | `sub-rule` (`<子规则名>: <规则>`) | `group` (别的组的成员) |
  `proxy` (`dialer-proxy`) | `listener` (`proxy`); 最多列 50 条, `total` 为总数。配置里没有的组 (含 GLOBAL) 404

#### 3.3.2 死节点清理 (服务器形态, #254)

客户端形态的节点来自 Clash 配置, 没有这套清理。管理远程服务器 (§7) 的前端走服务器的 `/api/v1/nodes/cleanup-plan`
(`GET` 演练, `POST` 出带 `plan_id` / `expires_at` 的计划), `POST /api/v1/nodes/cleanup/{planId}/confirm`,
`GET /api/v1/nodes/tombstones` 与 `POST /api/v1/nodes/tombstones/{nodeId}/restore`; 字段与状态码见 `docs/SUBSCRIPTIONS.md`。
界面要点: 每条显示 `action` 与 `source_deletable`, 源头删除只对 `source_deletable` 为真的条目给勾选框, 确认后逐条展示 `local` / `source`。

### 3.5 测试入口与网速测试

第一次真延迟或网速测试时, 守护进程挑一个空闲的环回端口存进 `ports.probe`, 并在编译结果里加一个隐藏的 select 组
`hx-probe` (`include-all`, 外加 DIRECT) 与同名的 mixed 监听器 `127.0.0.1:<probe>`, 监听器的 `proxy` 直接指向该组,
不过规则。测试时先在 `hx-probe` 上选中节点, 再经该监听器发请求, 用户自己的组与规则不受影响。`hx-probe` 不出现在
`/groups` (GLOBAL 的成员里也去掉); 订阅里的组或监听器重名时编译失败 `name_conflict`。

`GET /speedtest?proxy=<节点或组>&url=<下载地址>&maxBytes=<字节>&maxSeconds=<秒>` (SSE): 经该节点下载测试文件。
- `url` 默认 `https://speed.cloudflare.com/__down?bytes=25000000`, 只接受 http/https; `maxBytes` 默认 25 MB, 上限 200 MB;
  `maxSeconds` 默认 15, 上限 60; 先到者为止。关闭连接即取消。与真延迟共用一把锁, 忙时 409 `probe_busy`
- 开始前的错误是普通 JSON 错误体; 开始后:

| event | data |
|---|---|
| `start` | `{"node":"🇯🇵日本03","url":"…","maxBytes":25000000,"maxSeconds":15}` (实际节点与生效的上限) |
| `progress` | `{"bytes":4194304,"elapsedMs":750,"bytesPerSec":6291456,"avgBytesPerSec":5592405}` 约每 250 ms, `bytesPerSec` 为最近一段 |
| `done` | `{"node":"…","url":"…","bytes":25000000,"elapsedMs":3100,"ttfbMs":210,"avgBytesPerSec":…,"peakBytesPerSec":…,"reason":"size_cap"}` (`complete` 文件读完, `size_cap`, `time_cap`) |
| `error` | `{"code":"speedtest_failed","message":"HTTP 502"}` (或 `canceled`) |

`GET /speedtest/multi?proxy=<节点或组>&mode=light|full&dest=cloudflare,google,netflix,apple&url=<自定义>&maxBytesPerDest=&maxSecondsPerDest=&maxTotalBytes=` (SSE, #253): 经该节点依次测多个目的地。
- **省流量 (机主订阅按月计流量)**: 默认 `mode=light`: 不给 `dest`/`url` 时只测 `cloudflare` 和 `apple` (不测视频), 每目的地最多 1 MB / 5 s,
  整次最多 2 MB (请求里更大的上限也压到这里), 速率连续 4 个 250 ms 窗口相差不超过 15% (且已测满 1 s) 就提前停 (`reason: stable`)。
  `mode=full` 要显式给: 不给 `dest` 时测四个 (含视频), 每目的地默认 8 MB / 8 s (上限 25 MB / 20 s), 整次默认 32 MB (上限 100 MB); 其他 `mode` 400
- `dest` 内置: `cloudflare` (通用 CDN), `google` (Google 边缘大文件, 近似 YouTube 所在网络, 不是真视频段), `netflix` (运行时经节点从 fast.com 公开页面取令牌再要最近的 Open Connect 地址, 不写死令牌), `apple` (Apple CDN);
  `url` 可重复, 每个是一个自定义 http/https 目的地; 合计最多 8 个, 未知 id 400 `invalid_request`
- 请求带 `Range`, 客户端也按预算截断 (多读不超过 64 KB); 整次预算用完的目的地记 `reason: budget` 不下载;
  与真延迟, 单目的地网速共用一把锁, 忙时 409 `probe_busy`; 关闭连接即取消
- 单个目的地失败 (取不到地址, HTTP 非 200/206, 超时) 只写在该目的地的 `error`, 其余照测
- 每次测试实际下载的字节 (失败, 被取消的也算) 记进测速流量账本 (§3.14 `traffic`); 单目的地 `/speedtest` 同样记账

| event | data |
|---|---|
| `start` | `{"node":"…","mode":"light","destinations":["cloudflare","apple"],"maxBytesPerDest":1000000,"maxSecondsPerDest":5,"maxTotalBytes":2000000}` |
| `destination` | `{"id":"netflix","label":"Netflix Open Connect","kind":"video","url":"https://…oca.nflxvideo.net/speedtest","bytes":8000000,"ttfbMs":180,"elapsedMs":2100,"avgBytesPerSec":…,"peakBytesPerSec":…,"reason":"size_cap","error":""}`; `reason`: `complete` `size_cap` `time_cap` `stable` `budget`; `kind`: `cdn` `video` `custom`; `url` 去掉了查询串 (Open Connect 的签名票据) |
| `done` | `{"node":"…","mode":"light","bytesUsed":1930000,"destinations":[…],"summary":{"tested":3,"failed":1,"totalBytes":…,"medianBytesPerSec":…,"minBytesPerSec":…,"videoMinBytesPerSec":…,"videoBand":"1080p"}}`; `videoBand` 按最慢的视频目的地: `4k` ≥25 Mbps, `1080p` ≥8, `720p` ≥4, `low`, 没测到视频目的地为 `unknown` |
| `error` | `{"code":"canceled","message":"…"}` (或 `internal_error`) |

### 3.4 连接与规则

- `GET /connections` (`chains` 为 Mihomo 顺序: `chains[0]` 是最终出口) → `{"uploadTotal":0,"downloadTotal":0,"items":[{"id":"…","host":"…","destination":"1.2.3.4:443","network":"tcp","process":"firefox","rule":"DOMAIN-SUFFIX","rulePayload":"google.com","chains":["节点","组"],"inbound":"DEFAULT-MIXED","inboundType":"HTTP","inboundPort":7897,"source":"192.168.1.20:51234","upload":0,"download":0,"upSpeed":0,"downSpeed":0,"start":"…"}]}`
  `inbound` / `inboundType` / `inboundPort` (可选, 旧守护进程不给) 是 Mihomo 连接元数据的 `inboundName` / `type` / `inboundPort`: 连接从哪个监听器进来 (如 `DEFAULT-TUN` + `Tun`, `DEFAULT-MIXED` + `HTTP` + 混合端口); 客户端拓扑页据此分入口。
  `processPath` (Mihomo 认出的可执行文件) 与 `inboundUser` (在该监听器上认证用的用户名, 共享入口的槽位) 可选, 没有时不给
- `DELETE /connections/{id}`, `DELETE /connections`
- `GET /rules` → `[{"type":"DOMAIN-SUFFIX","payload":"bilibili.com","proxy":"DIRECT","source":"enhancement:rules"}]` (`source`: `profile` | `enhancement:<kind>` | `global:<kind>` | `client`)
- `GET /rules/groups?by=segment|source|proxy|type&q=<搜索>` → 折叠后的规则表:
  ```json
  {"by":"segment","query":"","total":412,"matched":412,"providers":[…同 /rule-providers…],
   "groups":[{"key":"segment:2","label":"订阅 → DIRECT","source":"profile","proxy":"DIRECT","first":2,"last":311,
              "count":310,"total":310,"ruleSets":1,"coverage":5309,
              "rules":[{"index":2,"type":"DomainSuffix","payload":"bilibili.com","proxy":"DIRECT","source":"profile"},
                       {"index":40,"type":"RuleSet","payload":"cn","proxy":"DIRECT","source":"profile","setBehavior":"Domain","setCount":5000}]}]}
  ```
  `segment` (默认) 把相邻且来源与策略相同的规则并成一段, 段的顺序就是匹配顺序; `source` `proxy` `type` 按该字段归组
  (`proxy` `type` 按条数降序)。`q` 不分大小写匹配类型, 内容, 策略, 来源; `count` 为命中条数, `total` 为该组总条数,
  没有命中的组不返回。`coverage` 把 RULE-SET 按其规则数计 (RULE-SET 行带 `setBehavior` `setCount`); `index` 从 1 起
- `GET /rule-providers` → `[{"name":"cn","behavior":"Domain","format":"YamlRule","vehicleType":"HTTP","ruleCount":5000,"updatedAt":"2026-12-19T06:00:00Z"}]` (按名字排序; `updatedAt` 无法解析时原样给出, 从未下载为空)
- `POST /rule-providers/{name}/refresh` → 该 provider 的新状态; 不改 revision

#### 3.4.1 流量 `GET /traffic`

同 `traffic` 事件, 给读不了事件流的轮询方 (KDE 面板小部件), 每秒一次即可:
```json
{"up":1234,"down":5678,
 "direct":{"up":200,"down":1100},"proxy":{"up":1000,"down":4500},"reject":{"up":0,"down":0},
 "top":[{"node":"🇯🇵日本03","group":"节点选择","class":"proxy","up":900,"down":4000}]}
```
- `up` `down`: 字节/秒, 由 Mihomo 的累计总量相邻两次采样求差 (与以前相同)
- `direct` `proxy` `reject`: 按连接分类求和的速率。分类看最终出口 = Mihomo `chains[0]` (Mihomo 的 chains 由内向外,
  最后一个元素是规则选中的组): `DIRECT` → direct, `REJECT*` → reject, 其他 (任一节点) → proxy。
  两次采样之间开了又关的短连接只计入总量不计入分类, 所以三类之和可能小于 `up` `down`
- `top`: 按 (出口节点, 规则选中的组) 合并, 按 up+down 降序最多 5 条; `class` 同上; 没有流量时为 `[]`
- `GET /connections` 每条连接的 `chains` 同样可以用这条规则在前端分类 (直连 / 代理 / 拒绝)

#### 3.4.2 用量 `GET /usage?window=15m|1h|24h`

谁 (使用者) 经哪个组, 哪个节点用了多少。`window` 默认 `1h`, 其他值 400 `invalid_request`:
```json
{"window":"1h","stepSeconds":60,"sampledAt":"…","total":{"up":1200,"down":98000},
 "series":[{"at":"…","up":20,"down":1600}],
 "consumers":[{"key":"app:/usr/lib/firefox/firefox","kind":"app","label":"Firefox","app":"Firefox","process":"firefox",
               "path":"/usr/lib/firefox/firefox","icon":"firefox","source":"198.18.0.1",
               "bytes":{"up":900,"down":70000},"rate":{"up":10,"down":800},"connections":12,"spark":[0,1600],
               "groups":["节点选择"],"nodes":["🇭🇰香港01"],
               "chains":[{"hops":["节点选择","🇭🇰香港01"],"rule":"Match","connections":12}]}],
 "groups":[{"name":"节点选择","type":"Selector","now":"🇭🇰香港01","icon":"","hidden":false,
            "bytes":{…},"rate":{…},"connections":12,"spark":[…],"consumers":["app:/usr/lib/firefox/firefox"],"nodes":["🇭🇰香港01"],
            "health":{"size":6739,"alive":5100,"dead":900,"untested":739,"aliveRatio":0.85,"p50":180,"p90":620,
                      "latency":[{"max":100,"count":800},{"max":200,"count":2000},{"max":300,"count":1200},
                                 {"max":500,"count":700},{"max":1000,"count":300},{"max":0,"count":100}]}}],
 "nodes":[{"name":"🇭🇰香港01","bytes":{…},"rate":{…},"connections":12,"spark":[…],"consumers":["…"],"groups":["节点选择"]}]}
```
- 使用者 `kind` 与 `key` 的识别顺序: 从 hx-pxy 的 Listener (`hx-in-*`) 进来 → `service`, `label` 为服务名, `user` 为槽位,
  `app` `process` 为背后的进程 (有时); 有进程 → `app`, `label` 取 XDG `.desktop` 的 `Name[zh_CN]` / `Name`, 没有就是进程名;
  来源地址不是本机 → `device`; 其余 → `local` (按入口类型)
- `chains[].hops` 从使用者往外读: 规则选中的组在前, 节点在后 (与 `/connections` 的 `chains` 顺序相反); 只列当前活跃连接的前 3 条
- `bytes` `spark` `series`: 窗口内的字节; `15m` `1h` 每步 1 分钟, `24h` 每步 1 小时。`rate` `connections` `groups` `nodes`
  `chains` 来自最新一次采样, 采样超过 5 秒就为空
- 字节在已有的流量采样里累计 (只在有人订阅 `traffic` 或调用 `/traffic` `/connections` `/usage` 时采样, 托盘一直在订阅),
  只在内存里, 守护进程重启清零; 每步每维最多 128 个键, 多出的并进 `key` 为 `~other` 的「其他」;
  `consumers` `nodes` 最多 100 条, `groups` 全给 (配置顺序, 只有流量知道的组排在后面)
- `health`: `alive` 测过且有延迟, `dead` 上次测失败, `untested` 没测过; `aliveRatio` = alive / (alive + dead);
  `latency` 为存活成员的延迟分布, `max` 为上界毫秒, `0` 表示最后一档 (>1000)


#### 3.4.3 规则路由拓扑 `GET /topology`

当前 profile **编译后**的全部规则, 按匹配顺序, 每条去哪; 不依赖实时连接, 实时连接只叠加命中数 (#252):
```json
{"revision":12,"profile":"p1","allRules":412,"total":412,"offset":0,"limit":200,"hitsKnown":true,"connections":37,
 "kinds":{"group":120,"direct":280,"reject":11,"node":1},
 "rules":[{"index":0,"text":"DOMAIN-SUFFIX,openai.com,AI","type":"DOMAIN-SUFFIX","payload":"openai.com","target":"AI",
           "targetKind":"group","source":"profile","fallback":false,"edited":false,"hits":2,"rate":1200}],
 "groups":{"AI":{"name":"AI","type":"select","now":"US-01","size":8,"user":false,"rules":3}}}
```
- 查询串: `q` (规则文本子串, 不分大小写), `target` (目标名), `kind`, `hit=1` (只看有命中), `edited=1` (只看改过目标的),
  `offset`, `limit` (默认 200, 最多 500, 超出 400 `invalid_request`)
- `targetKind`: `group` | `node` | `direct` | `reject` (含 `REJECT-DROP`) | `sub-rule` | `other` (`PASS` 等) | `missing` (配置里没有这个名字)
- `fallback`: `MATCH` 兜底, 即其余流量; `source` 同 `GET /rules`; `edited`: 目标被 `retarget` 改过
- `hits` / `rate`: 当前连接按 (规则类型, 内容) 归到第一条相同的规则, 类型比较忽略大小写和 `-` (`DOMAIN-SUFFIX` = Mihomo 的 `DomainSuffix`);
  逻辑规则 (AND/OR/NOT) 的内容写法与 Mihomo 报的不同, 不计命中; 读不到连接时 `hitsKnown:false`
- `groups`: 只含本页规则指向的组; `now` 来自运行中的数据面, `user` 为用户自建节点组 (§3.4.4), `rules` 为全表指向它的规则数。
  组的成员用 `GET /groups/{name}/members` 分页取, 切换用 `PUT /groups/{name}`
- hx-pxy 自己在编译末尾加的规则 (严格模式, 屏蔽 PCDN, Google AI 路由) 不在这张表里, 见 `GET /rules`

`PUT /topology/rules/target` body `{"rule":"<topology 给的 text>","target":"<组 | 节点 | DIRECT | REJECT | REJECT-DROP | PASS>"}` (可带 `If-Match`)
→ `{"rule":"新的规则文本","key":"DOMAIN-SUFFIX,openai.com","target":"我的美国","scope":"<profile id>","kind":"rules"}`。
写当前 profile 的 rules 增强层 `retarget` 映射 (键为规则去掉目标后的文本, 保留选项如 `no-resolve`), 规则原位改目标, 顺序不变;
订阅刷新后只要规则还在就仍生效。`target` 为空删除该条映射 (规则回到订阅原目标)。走配置事务: 编译 → 校验 → 持久化 → 热重载,
失败回滚。错误: 规则不存在 404; 目标不存在, `SUB-RULE` / 无目标规则, 或规则来自 rules 层之后的 script / 全局层 400 `invalid_request`
```yaml
# rules 增强层里的样子 (Clash Verge 会忽略这个键)
retarget:
  DOMAIN-SUFFIX,openai.com: 我的美国
```

#### 3.4.4 自建节点组 `/node-groups`

用户自己挑一组节点 (可跨订阅), 由 Mihomo 在组内自动选 (`url-test` 最快, `fallback` 故障转移, `load-balance` 分担) 或手选 (`select`):
- `GET /node-groups` → `[{"name":"我的美国","type":"url-test","proxies":["US-01","US-07"],"url":"https://www.gstatic.com/generate_204","interval":300,"tolerance":50}]`
- `PUT /node-groups/{name}` body `{"type":"fallback","proxies":[…],"url":"…","interval":300,"tolerance":0,"strategy":"…"}` (可带 `If-Match`; body 最多 1 MiB)
  → 规范化后的组。写当前 profile 的 groups 增强层 `prepend` (同名则替换), 走配置事务。规则: 名字 1 到 64 字节无逗号, 不能是内置名;
  成员 1 到 10000 个, 不重复, 不含自己, 必须是配置里已有的节点, 组或 `DIRECT` / `REJECT`; `url` 只收 http(s), 默认 generate_204;
  `interval` 10 到 86400 秒, 默认 300; `tolerance` 只对 `url-test`; `strategy` 只对 `load-balance` (`consistent-hashing` 默认, `round-robin`, `sticky-sessions`)。
  名字已被订阅的组或节点占用 422 `name_conflict`
- `DELETE /node-groups/{name}` → 204。仍被规则, 别的组等引用时 409 `group_referenced` (同 §3.3.1); 不是自建组 404
- 自建组会出现在 `GET /groups`, 可作为 `PUT /topology/rules/target` 的目标

### 3.7 诊断 `POST /diagnose`

`{"url":"https://www.google.com"}` (空 = 这个地址; 没有 scheme 时补 `https://`; 只接受 http/https) → 总时限 20 秒, 一次只跑一个
(忙时 409 `diagnose_busy`), 不带 If-Match, 不改 revision:
```json
{"url":"https://www.google.com","host":"www.google.com","status":200,
 "rule":"DOMAIN-SUFFIX","rulePayload":"google.com","chains":["🇭🇰香港01","节点选择"],"node":"🇭🇰香港01",
 "stages":[{"name":"controller","ms":1,"ok":true,"detail":"Mihomo v1.19.29 · 512 条连接"},
           {"name":"dns","ms":14,"ok":true,"detail":"142.250.72.196"},
           {"name":"local","ms":1,"ok":true,"detail":"127.0.0.1:7897"},
           {"name":"connect","ms":1,"ok":true,"detail":"…"},{"name":"tls","ms":320,"ok":true,"detail":"…"},
           {"name":"first_byte","ms":150,"ok":true,"detail":"…"},{"name":"request","ms":520,"ok":true,"detail":"HTTP 200 · 读了 65536 字节"},
           {"name":"node_204","ms":180,"ok":true,"detail":"…"},{"name":"node_target","ms":260,"ok":true,"detail":"…"},
           {"name":"direct","ms":0,"ok":false,"detail":"DIRECT → …: 超时或失败"}],
 "verdict":"ok","summary":"各段都正常: 本机, DNS, 节点与目标都没有明显变慢"}
```
- 阶段按运行顺序; `ms` 0 = 没跑到或失败, `skipped: true` = 不适用 (IP 不解析, 出口不是节点时不测节点, 混合端口关着)。
  `connect` `tls` 只在 https 时出现。阶段与 `verdict` (`ok` `dns_slow` `local_slow` `node_slow` `node_down` `target_slow`
  `blocked_by_rule`) 的含义与阈值见 `CLIENT.md` §13; 前端只看 `verdict`, `summary` 给人读
- `chains` 同 §3.4 (Mihomo 顺序, `chains[0]` = `node` 是出口); 在连接表里找不到这条请求时按 Mihomo 日志里同一源端口的
  `match`/`dial ... error` 行补 (日志只有规则目标与出口两级; 拨号失败时只有规则目标), 都没有时为 `[]`
- 请求经隐藏环回监听器 `hx-diag` (`ports.diagnose`, 第一次诊断时分配并应用一次), 它照常过规则; 见 §5

### 3.10 一键诊断 `POST /checkup`, `POST /checkup/repair`

`POST /checkup` (无请求体, 不带 If-Match, 不改 revision) 一次查整条链路, 各层同时读、各有时限, 总时限 9 秒;
一次只跑一个 (忙时 409 `checkup_busy`, 修复也算):
```json
{"verdict":"fail","first":"subscriptions","summary":"订阅: 订阅刷新失败, 节点缺失, 41 个监听器被扣下 (pinned_node_unavailable)",
 "at":"2026-12-29T15:00:00Z","durationMs":812,
 "checks":[{"id":"daemon","title":"守护进程","status":"pass","detail":"hx-pxyd 0.3.19 在运行 (client 形态)","repairable":false},
           {"id":"subscriptions","title":"订阅","status":"fail","detail":"41 个监听器被扣下 (pinned_node_unavailable); 刷新失败: 主力 (http_403)",
            "cause":"订阅刷新失败, 节点缺失, ...","fix":"在「订阅」里看失败原因 ...","action":"refresh_sources","repairable":false}, ...]}
```
- `checks` 固定顺序: `daemon` `mihomo` `config` `mode` (全局 / 直连为 `warn` + `rule_mode`) `subscriptions` (服务端订阅 + 客户端 profile, 按原因数被扣下的**启用**监听器: 有订阅在失败时为 `fail` + `refresh_sources`, 订阅都正常时为 `warn`, 写明「N 个监听器钉住的节点已下线 (例: 监听器 → 旧节点)」, 同地区有能用的节点时给 `repin_listeners`;
  `subscription-userinfo` 或订阅里「剩余流量：0 GB」「套餐到期：…」这类信息节点说流量用完或已过期为 `fail`, 三天内到期为 `warn`)
  `conflicts` (Clash Verge, 别的 TUN, 别的 Mihomo, 端口冲突) `system_proxy` (逐个后端: KDE, GSettings, environment.d 的值与端口是否有人听; 任一指向本机没人听的端口为 `fail` + `open_envfix`, 开关开着而指向别的端口为 `warn`) `tun` (开关, 实际生效, `ip route get 1.1.1.1` 的网卡)
  `dns` (系统解析 www.google.com: fake-ip 还是真实地址; /etc/resolv.conf 的 nameserver 在 198.18.0.0/15 而没有 TUN 时为 `fail`)
  `clock` (直连 HTTP 读网站 `Date`: 偏差 30 秒 `warn`, 90 秒 `fail`, 读不到 `skip`) `direct` (DIRECT 测 generate_204)
  `proxy` (规则给 www.google.com 选的出口再测一次; 不通时同组另测最多 8 个成员: 全不通说「节点全部超时」+ `refresh_sources`,
  有通的说同组最快的 + `best_node`) `remote` (hxoad / cloudflared 进程; 设了 `default.target.wants` 却没在跑为 `fail`)
- `system_proxy` 也列 `~/.gitconfig` 与 `$XDG_CONFIG_HOME/git/config` 的 `http(s)[.<url>].proxy`: 指向本机没人听的端口同样 `fail`
- `manual` (可选): 给人复制去跑的命令, 用于 hx-pxy 不替人改的东西 (自己的 git 配置, 要 root 的 resolv.conf 与对时,
  Clash Verge, 不属于 hx-pxy 的桌面代理, 远程隧道单元); 前端一条红线只给一个按钮: `repairable` 时「修复」, 否则有 `manual` 时「复制命令」
- `status`: `pass` | `warn` | `fail` | `skip`; 一层依赖的层失败时它为 `skip`, `detail` 写「先修好「...」」, 所以只有第一处断点是红的;
  `verdict` 是最差的状态 (`ok` | `warn` | `fail`), `first` / `summary` 是链上第一个 `fail` (没有时第一个 `warn`)
- `cause` / `fix` 只在 `warn` / `fail` 时有, 给人读; 前端只看 `id` `status` `action` `repairable`。所有文字已脱敏:
  URL 只留 scheme 与主机, `token=` 之类的值与长十六进制串换成 `***`, 家目录换成 `~`
- 某层读超时为 `warn` (`读取超时`), 不算故障; 没有客户端层的守护进程不挂这两个接口 (404)
- `action` 是修复动作 id, 登记了才 `repairable`: `apply_config` (重新应用当前 profile, 同在「配置」里选它) 与 `refresh_sources`
  (只刷新上次失败的远程 profile 和启用的服务端订阅), `rule_mode` (切回规则模式), `best_node` (对规则给探测地址选的组测速并选最快的,
  同 `POST /groups/{name}/best`), `repin_listeners` (把钉在已退休 / 停用 / 已删除节点上的启用监听器改钉到同地区能用的节点: healthy 先于 degraded, 按延迟,
  不同旧节点尽量分到不同新节点, 同一旧节点的监听器跟同一个新节点; 不挑 quarantined; 只 Apply 一次, 失败整批回滚; 同地区没有能用节点的行原样留着) 由守护进程执行; `open_envfix` (系统代理指向旧端口, 别的 Mihomo, 直连不通时
  可能的 ip rule 残留, resolv.conf 假 DNS) 由客户端执行: 在体检框里就地展开 §3.9 的预览, 由人勾选再改, 只在守护进程挂了 `/envfix` 时登记。Clash Verge 的发现没有动作。
  `POST /checkup/repair` `{"action":"apply_config"}` 跑这个修复, 再查一遍, 回 `{"action","ok","error","report"}`;
  没登记的动作 404 `unknown_action`, `open_envfix` 400 `client_action`
- 命令行: `hx-pxyd diagnose` 不带 URL 跑这个体检, 带 URL 仍是 §3.7

#### 3.10.1 改钉预览 `GET/POST /listeners/repin`, 删除扣下的监听器 `POST /listeners/withheld/delete`

`repin_listeners` 的可选版: 先看再勾。挂在体检旁 (有客户端层才有, 否则 404), 不带 If-Match, 不改 revision。

- `GET /listeners/repin` → 只读, 列出钉在已退休 / 停用 / 已删除节点上的**启用**监听器和打算改钉到哪:
  ```json
  {"items":[{"listener_id":"l-a","listener_name":"pq7965","old_node_id":"n1","old_node_name":"🇺🇸 美国 33","old_state":"retired",
             "region":"US","new_node_id":"n9","new_node_name":"🇺🇸 United States 004"},
            {"listener_id":"l-d","listener_name":"harklane-04","old_node_id":"n2","old_node_name":"🇯🇵 日本 63","old_state":"retired",
             "region":"JP","reason":"no_live_node_in_region"}]}
  ```
  挑节点的规则同 `repin_listeners`。没有 `new_node_id` 的行带 `reason`: `no_live_node_in_region` (同地区没有能用的节点),
  `region_unknown` (旧节点名认不出地区, 裸 IP 或节点行已删)
- `POST /listeners/repin` `{"ids":["l-a"]}` → 只改钉勾选的行 (不在预览里或没有替代的 id 忽略), 一次 Apply, 失败整批回滚;
  回 `{"items":[...]}` 为实际处理的行。`ids` 必填, 缺省 400 (不会当成"全部"); `[]` 什么都不改
- `POST /listeners/withheld/delete` `{"ids":["l-d"]}` → 删除勾选的、**没有替代**的扣下监听器 (这些监听器本来就被编译器摘掉, 不承载流量),
  一次 Apply。只要有一个 id 不是"扣下且无替代" (能改钉的、钉在活节点上的、已不存在的), 整批拒绝 422 `validation_failed`, 什么都不删
- 客户端: 体检里 `repin_listeners` 的「修复」与端口映射页的横幅都打开同一个预览框 (勾选改钉, 无替代的行可勾选批量删除, 删除前二次确认),
  不直接调 `/checkup/repair`; 旧客户端仍可调 `repin_listeners` 一键全改

#### 3.10.2 监听器用量 `GET /listeners/usage`, 删除闲置监听器 `POST /listeners/unused/delete`

中转页的「最近使用 / 从未」与闲置清理。挂在客户端层 (没有时 404), 不带 If-Match, 不改 revision。数据来自 `traffic_totals`
(docs/TRAFFIC_STATS.md「监听器最近使用」): 共享入口的连接按 (入口名, 用户名) 记到成员监听器, 同时记到承载端口的聚合行。

- `GET /listeners/usage` → 每个监听器一行 (含没流量的), 按监听器顺序:
  ```json
  {"shared_member_tracked_since":"2027-01-01T10:00:00Z",
   "items":[{"listener_id":"l-a","upload_bytes":1048576,"download_bytes":8388608,"connections":42,"active_connections":0,
             "last_used_at":"2026-12-30T08:01:00Z","tracked_since":"2026-11-20T03:00:00Z"},
            {"listener_id":"l-b","upload_bytes":0,"download_bytes":0,"connections":0,"active_connections":0,
             "last_used_at":null,"tracked_since":"2027-01-01T10:00:00Z"}]}
  ```
  - `last_used_at`: 最后一个有连接的分钟 (每分钟落库一次, 精度到分钟); `null` = `tracked_since` 之后没有连接, **不是**「从来没用过」
  - `tracked_since`: 这个监听器从什么时候开始记账: 创建时间; 共享入口成员取创建时间与 `shared_member_tracked_since` 的较晚者
    (之前的版本只把共享入口的流量记到聚合行, 成员没有自己的账)
  - `active_connections`: 上一次落库时它上面开着的连接数
  - `consumers`: 守护进程启动以来经它连接过的程序, 最近的在前, 每个监听器最多 16 个 (只在内存, 重启后从新连接重新认):
    `[{"key":"/usr/bin/curl","process":"curl","process_path":"/usr/bin/curl","connections":12,"active":1,"last_seen":"…"}]`;
    认不出进程时 (局域网设备) `key` 为 `ip:<源地址>` 并给 `source_ip`; `active` 是上一次采样 (每秒) 开着的连接数。
    共享入口的连接同时记在成员监听器和聚合行上, 所以出口组的 "谁在用" 取指向它的成员监听器
- `POST /listeners/unused/delete` `{"ids":["l-b"],"idle_days":30}` → 删除勾选的闲置监听器, 一次 Apply, 回 `{"items":[...]}` 为删掉的行。
  `ids` 与 `idle_days` 都必填, 缺一个 400。守护进程逐个复核, 只要有一个不符整批 422 `validation_failed`, 什么都不删:
  - `idle_days` > 0: 最近 `idle_days` 天没有连接, **且**记账满 `idle_days` 天 (`tracked_since` 早于窗口起点)
  - `idle_days` = 0: `tracked_since` 之后从没有连接
  - 此刻有连接的、共享入口的聚合行 (承载端口, 不是服务)、已不存在的 id 都拒绝
- 客户端: 中转页每个服务行显示「最近使用 · N 天前 / 从未 (记账 N 天)」, 可按它排序; 筛选「从未使用 / 30 天未用」后可全选,
  二次确认 (列出名字, 记账不满 7 天的单独提示) 再调删除。只对本机守护进程显示, 经远程服务器时不读

### 3.11 泄露检测 `POST /leak-check` 与严格模式 `PUT /strict-mode`

`POST /leak-check` (无 body) → 总时限 12 秒, 一次只跑一个 (忙时 409 `leak_check_busy`), 不带 If-Match, 不改 revision。
**只读**: 不分配端口, 不应用文档, 不改路由; Clash Verge 一类别的客户端占着 TUN 时照样能跑, 报告的是它的路径。
```json
{"leaking":true,"tunOwner":"hx-pxy","foreignTun":[],"strictMode":{"enabled":false,"ipv6":"block"},"strictActive":false,
 "path":[{"hop":"app","label":"程序","severity":"leak"},{"hop":"tun","label":"hx-pxy TUN","severity":"leak"},
         {"hop":"rule","label":"DomainSuffix claude.ai","severity":"leak"},{"hop":"group","label":"节点选择","severity":"ok"},
         {"hop":"node","label":"日本01","severity":"ok"},{"hop":"exit","label":"203.0.113.9 (JP)","severity":"ok"}],
 "findings":[{"id":"udp_fallback_direct","hop":"rule","severity":"leak","title":"UDP 会落到直连","detail":"…"}],
 "exits":{"self":{"ip":"198.51.100.1","location":"CN","ok":true},"selfIpv6":{…},"selfUdp":{…},
          "proxy":{"ip":"203.0.113.9","location":"JP","ok":true},"dnsResolver":"…"},
 "routes":[{"target":"1.1.1.1:53","source":"198.18.0.1","interface":"hx-pxy-tun"},{…}],
 "locale":{"timeZone":"Asia/Shanghai","country":"CN","language":"zh_CN.UTF-8"},
 "processes":[{"process":"chrome","connections":40,"direct":3,"udpFallback":1}],"checkedAt":"2026-12-29T15:00:00Z"}
```
- `tunOwner`: `hx-pxy` (本机 TUN 在跑), `foreign` (`foreignTun` 里的别的 TUN), `none`; `severity`: `ok` `warn` `leak`;
  前端只看 `id` / `severity` / `hop`, `title` `detail` 给人读。`path` 固定六跳, 每跳是挂在它上面最坏的 finding (dns 的算在 rule 上)
- 静态 finding (读当前 profile 与开关): `tun_off` `udp_fallback_direct` (节点没开 UDP 时 Mihomo 跳过规则, 落到内置 DIRECT)
  `ipv6_bypass` `dns_upstream_direct` `dns_tcp_unhijacked` `match_direct`; 别的 TUN 占着时只留与它无关的几条
- 实测 finding: `route_v4` / `route_v6` (UDP connect 只查内核路由, 不发包), `udp_exit` (守护进程自己的 STUN), `proxy_exit`
  (经 `hx-diag` 取 `claude.ai/cdn-cgi/trace`; 入口没开时 `skipped`, 检查不会去开它), `dns_resolver` (数据面解析器查
  `whoami.akamai.net`), `timezone` (系统时区的国家 vs 出口国家), `process_udp_direct` (连接表里 UDP 落到 DIRECT 的程序)
- hx-pxy 的 TUN 下 hx-pxyd 自己按规则 DIRECT, 所以 `self*` 是真实出口基线; 别的 TUN 下它就是那个客户端给普通程序的路径
- `exits.proxyUdp` (#189): 经 `hx-diag` 的 SOCKS5 UDP ASSOCIATE 向 `stun.cloudflare.com:3478` 发一个 STUN, 与 `proxy` 同条件
  (入口没开时 `skipped`); finding `proxy_udp` (hop `node`): 经节点 `ok` (UDP 与 TCP 出口不同时 `warn`), 落到 DIRECT `leak`
  (节点不支持 UDP 被 Mihomo 跳过), 严格模式拒绝 `ok`, 无应答 `warn`。`hx-diag` 监听为 `udp: true`
- 其余新 finding: `dns_system` (hop `dns`, 系统 resolv.conf 的解析器; hx-pxy TUN 下 53 被劫持为 `ok`, 没有 TUN 时明文直连 `warn`),
  `doh_route` (`dns.google:443` `mozilla.cloudflare-dns.com:443` `1.1.1.1:853` 按规则静态匹配, 有直连的 `warn`),
  `fingerprint` (hop `exit`, 恒为 `ok` 的提示: 经代理时网站看到的 TCP 指纹来自节点, 附 `tun.mtu`)。没有 TUN 时
  `udp_exit` 在 STUN 出口与代理出口不同时为 `leak` (系统代理只管 TCP, WebRTC 直连)
- `protocols` (#189): 固定顺序 `tcp` `udp` `quic` `dns` `doh` (规则表可读时) `ipv6`, 每行
  `{"id","name","rule","chain":[规则目标 … 出口节点],"nodeUdp":true|false (未知省略),"exit","severity","detail"}`;
  `severity` 是这一行相关 finding 中最坏的, `detail` 取它的标题与说明。`quic` 由 UDP 结论推出 (QUIC = UDP 443):
  没有 TUN 时 `ok` (浏览器经系统代理不用 QUIC), 被拒时 `ok` (回落 TCP), 否则同 `udp`

`PUT /strict-mode` `{"enabled":true,"ipv6":"block"|"proxy"}` (`ipv6` 空 = `block`; 其他值 400) → 同 `GET /status`, `status.strictMode`
回显。只在 hx-pxy 自己的 TUN 打开时改编译结果 (§5); TUN 关着, 被别的 TUN 让路, 或 hx-pxy 不当桌面代理时存着不生效, 文档与没有它时逐字节相同:
- `tun.strict-route: true`, `dns-hijack` 加 `tcp://any:53`, 没写 `inet6-address` 时加 `fdfe:dcba:9876::1/126` (IPv6 进 TUN)
- `dns.respect-rules: true` (上游按规则出站), 没有 `proxy-server-nameserver` 时取 `default-nameserver` / `nameserver` / `223.5.5.5, 119.29.29.29`
- 规则表最后 (终结 MATCH 之后) 加 `NETWORK,UDP,REJECT`: 只有被跳过的 UDP 能走到这里, 不再落到内置 DIRECT
- `ipv6: block`: 顶层与 DNS `ipv6: false`, hxoad 规则后插 `IP-CIDR6,::/0,REJECT,no-resolve`; `proxy`: `ipv6: true`, IPv6 照规则走
- `PROCESS-NAME,hx-pxyd` 与 `PROCESS-NAME,hxoad,DIRECT` 仍在最前, 控制面与远程工作区隧道的路径不变

### 3.8 站点出口解释 `GET /explain?host=<主机或 URL>[&probe=0]`

回答 "这个站点现在走哪条规则, 哪个组, 哪个出口节点, 那个节点活不活": 不改任何状态, 不带 If-Match, 不改 revision; 总时限 12 秒。
`host` 收域名, IP, `host:port` 或 http(s) URL (端口缺省 https 443 / http 80); 缺省或非法 400 `invalid_request`。
```json
{"host":"www.example.com","port":443,"mode":"rule","basis":"probe",
 "rule":{"index":12,"type":"DomainSuffix","payload":"example.com","proxy":"节点选择","source":"profile"},
 "uncertain":false,"undecidedRules":0,
 "chain":[{"name":"节点选择","type":"select","now":"自动","members":3,"alive":3},
          {"name":"自动","type":"url-test","now":"🇭🇰香港01","members":40,"alive":31}],
 "exit":"🇭🇰香港01",
 "node":{"name":"🇭🇰香港01","type":"vless","tested":true,"alive":true,"delayMs":182,"cachedDelayMs":175},
 "dns":{"answers":["198.18.0.7"],"fakeIp":true},
 "verdict":"ok","summary":"www.example.com 命中规则 #12 DomainSuffix,example.com → 节点选择 → 自动 → 🇭🇰香港01: 出口节点 🇭🇰香港01 可用, 延迟 182 ms",
 "notes":[]}
```
- `basis` 说明规则与链路从哪来, 依次尝试: `connection` 连接表里到这个主机 (或目标 IP) 最新的一条连接 (测试入口 `hx-probe` 与
  `hx-fastest` 的连接不算, 它们不过规则); `probe` 经诊断监听器 `hx-diag` (§3.7) 发 `CONNECT host:port`, 数据面实际匹配并拨号,
  从连接表 (按本次源端口) 或连接日志 (拨号失败时) 读结果后立即关闭, 不向站点发任何数据, 最多 3 秒; `static` 按 `GET /rules`
  的规则表在守护进程里匹配; `mode` 由模式决定 (global 沿 GLOBAL 组走, direct 直接 DIRECT)
- 探测只在诊断监听器已存在 (`ports.diagnose` 非零, 跑过一次诊断) 且没有诊断在跑时进行, 本接口自己从不分配端口或应用配置;
  没探测时 `notes` 说明原因; `probe=0` 不探测
- `static` 能判断 DOMAIN / DOMAIN-SUFFIX / DOMAIN-KEYWORD / DOMAIN-REGEX / IP-CIDR(6) (主机是 IP 时) / DST-PORT / MATCH;
  PROCESS-* / IN-* / SRC-* / UID 等按调用程序判断的规则当作普通程序不命中; RULE-SET / GEOSITE / GEOIP / AND / OR 等判断不了,
  记入 `undecidedRules`, 命中规则之前有这样的规则时 `uncertain: true`, `summary` 也会写明可能不准
- `rule.index` 从 1 起, 是 `GET /rules` 里的位置; 连接给出的规则在表里找不到时 `index` 为 0; global / direct 模式 `rule` 为 null
- `chain` 是从规则目标到出口的组 (Mihomo `chains` 反过来); `connection` / `probe` 时组的当前选择若指向别的出口, `notes` 说明
- `node`: 出口为节点时现测一次 (Mihomo URL 测试 generate_204, 5 秒超时), `cachedDelayMs` 是组里记录的上次延迟; DIRECT / REJECT / 找不到出口时为 null
- `verdict`: `ok` | `node_down` (现测不通) | `node_slow` (≥ 1000 ms, 同 §3.7 的 `Node204SlowMs`) | `direct` | `rejected` | `unknown`;
  前端只看 `verdict`, `summary` 给人读; `node_down` / `node_slow` 的 `summary` 指出该在哪个 select 组里换节点
- 同一函数也是 MCP 工具 `explain_route` (§8)

### 3.6 最快节点出口 `POST /fetch-proxy`

编译结果总带一个隐藏的 url-test 组 `hx-fastest` (`include-all`, 排除 Direct / Reject, 每 10 分钟测
`https://www.gstatic.com/generate_204`); 订阅没有节点时没有这个组。只需要快速下载, 不在乎走哪个节点的流量经它出去:
hx-pxy 加的规则集 (见下) 与客户端自更新。

`POST /fetch-proxy` → `{"address":"127.0.0.1:41234"}`: 第一次调用时守护进程挑一个空闲环回端口存进 `ports.fetch`, 编译出同名
mixed 监听器, 其 `proxy` 直接指向 `hx-fastest` (无节点时 DIRECT), 不过规则; 监听器就绪后返回。`hx-fastest` 不出现在 `/groups`。

规则集: 在最后的 MATCH 之前插入三条 `source: client` 的规则 (订阅与增强的规则全部优先), 规则集来自 MetaCubeX/meta-rules-dat (每天构建),
mrs 格式, `interval: 86400`, 经 `hx-fastest` 下载:

| provider | 文件 | 规则 |
|---|---|---|
| `hx-private` | `geo/geosite/private.mrs` | `RULE-SET,hx-private,DIRECT` |
| `hx-cn` | `geo/geosite/cn.mrs` | `RULE-SET,hx-cn,DIRECT` |
| `hx-cn-ip` | `geo/geoip/cn.mrs` | `RULE-SET,hx-cn-ip,DIRECT,no-resolve` |

另外默认 `geo-auto-update: true`, `geo-update-interval: 24`, `geox-url` 指向同一仓库的 release, 订阅里的 GEOSITE / GEOIP
规则也每天更新; 订阅自己写了这些键时以订阅为准。订阅里的组, 监听器或规则集与上述名字重名时编译失败 `name_conflict`。

#### 3.3.2 大组: 摘要与成员分页

一个组可以有几千个成员 (节点池, GLOBAL)。只要概况或只看一部分时不必取整组:

- `GET /groups?view=summary` → 每组不带 `all`, 改带计数与当前成员; `view=full` 或不带同 `GET /groups`
  ```json
  [{"name":"hx-probe","type":"select","now":"a","hidden":false,"userHidden":false,"icon":"",
    "size":6217,"alive":1830,"dead":4100,"current":{"name":"a","type":"socks5","udp":false,"delay":96,"alive":true}}]
  ```
  `alive` = 测过且通 (`alive` 且 `delay>0`), `dead` = `alive:false`, 其余为未测
- `GET /groups/{name}/members?q=<搜索>&state=alive|dead&offset=0&limit=200` → `{"items":[…],"total":6217,"offset":0,"limit":200}`:
  成员按配置顺序, `q` 不分大小写匹配名称或协议, `total` 是过滤后的总数; `limit` 1-1000 (默认 200); 未知组 404
- 事件流 topic `groups.summary` (§4) 推同样的摘要

节点库存 (`/api/v1/nodes`, 服务端路由) 也按来源分页:

- `GET /api/v1/nodes/sources` → `{"items":[{"source_id":"sub_1","total":2199,"states":{"healthy":3,"quarantined":2196}}],"total":75062}`:
  每个订阅 (来源) 当前快照里的节点数, 按 `lifecycle_state` 分; 一个节点属于两个来源时两边都计。`total` 是整个库存 (含已退役)
- `GET /api/v1/nodes?source_id=sub_1&view=summary&limit=200&offset=0&with_total=1` 只列这个来源的节点

### 3.8 端口映射 (SSH 本地转发) `/forwards`

守护进程替用户跑 `ssh -N -L`: 每条启用的映射一个 OpenSSH 进程, 由 hx-pxyd 看护; 数据只经 ssh, 控制面不进转发路径。
ssh 用守护进程所属用户的 `~/.ssh/config`, known_hosts 与 agent, 固定参数
`-N -T -o BatchMode=yes -o ExitOnForwardFailure=yes -o ConnectTimeout=10 -o ServerAliveInterval=15 -o ServerAliveCountMax=3`;
ssh 在独立会话里跑, stderr 写数据目录的 `forwards/<id>.log`, 并记 `forwards/<id>.pid`; hx-pxyd 重启或更新时不动它,
新守护进程按 pid, 启动时刻与完整命令行认出并接管, 映射不断 (#100, 同 #61 接管 Mihomo)。停用, 删除, 改了命令行与重启才停 ssh;
托盘「退出」写的停止标记 (`dataplane.stop-on-exit`) 在时随守护进程一起停; 非 Linux 无接管, 守护进程退出即停。
退出后按 1 秒起翻倍到 60 秒退避重启, 连续跑满 30 秒后退避归零; 最多 64 条。

`GET /forwards` → `{"forwards":[…]}`, 每项:
```json
{"id":"pf_3f2a…","name":"开发机 8787","target":"loli@192.0.2.10","identity":"",
 "localHost":"127.0.0.1","localPort":18787,"remoteHost":"127.0.0.1","remotePort":8787,
 "enabled":true,"note":"","adoptedUnit":"vm-fwd-18787.service",
 "createdAt":"…","updatedAt":"…","localAddress":"127.0.0.1:18787",
 "status":{"state":"running","healthy":true,"lastError":"","since":"…","restarts":0}}
```
- `target`: `host`, `user@host`, `user@host:port` 或 `~/.ssh/config` 里的别名; IPv6 写 `[::1]`。`identity` 可空, 否则绝对路径或 `~/` 开头
- `localHost` 默认 `127.0.0.1`, 只接受环回地址 (新监听默认只听环回); `remoteHost` 默认 `127.0.0.1` (开发机自己的端口)
- `status.state`: `stopped` (关着) / `starting` (ssh 在跑, 本地端口还没应答) / `running` (本地端口接受了 TCP 连接) /
  `failed` (ssh 退出了, `lastError` 是 ssh stderr 最后一行, `nextRetryAt` 是下次重试时间);
  `healthy` 是最近一次 (每 10 秒) TCP 连本地端口的结果; `restarts` 是这次守护进程启动以来的重启次数

| 写 | 体 | 回答 | revision |
|---|---|---|---|
| `POST /forwards` | 上面的字段 (`enabled` 省略 = true) | 201 + 一项 | If-Match, ++ |
| `PUT /forwards/{id}` | 全量字段 (`enabled` 省略 = 不变); 命令行变了 ssh 重启 | 200 + 一项 | If-Match, ++ |
| `DELETE /forwards/{id}` | | 204 | If-Match, ++ |
| `POST /forwards/{id}/restart` | 立即重启 ssh, 跳过退避 | 200 + 一项 | 不校验, 不变 |

错误: 同一本地地址已被另一条占用 409 `forward_port_taken`; 超过 64 条 409 `too_many_forwards`; 字段不合法 400 `invalid_request`;
重启关着的映射 400 `invalid_request`。

**接管 systemd 用户单元**:

- `POST /forwards/import-systemd` (不改状态, 不带 If-Match) 扫描 `$XDG_CONFIG_HOME/systemd/user/*.service`
  (默认 `~/.config/systemd/user`), 找 `[Service]` 里 `ExecStart` 为 `ssh … -N … -L …` 的单元, 已被接管的不列:
  `{"actionable":2,"candidates":[{"unit":"vm-fwd-18787.service","path":"…","name":"vm-fwd-18787","target":"loli@192.0.2.10",
  "identity":"","localHost":"127.0.0.1","localPort":18787,"remoteHost":"127.0.0.1","remotePort":8787,
  "active":true,"unitEnabled":true,"supported":true}]}`。`supported: false` 时 `reason` 说明原因 (`-R`/`-D`/`-J`, 多个 `-L`,
  改变去向的 `-o`, 远程命令, 本地地址已有映射, 非环回监听); `actionable` = 支持且 (`active` 或 `unitEnabled`) 的条数
- `POST /forwards/adopt-systemd` `{"units":["vm-fwd-18787.service"]}` (If-Match 先校验; 有一条成功则 revision++) 逐个接管:
  1. 建一条关着的映射占住本地地址 (`adoptedUnit` = 单元名), 2. 单元在跑则 `systemctl --user stop`,
  3. 打开映射, 等 hx-pxyd 报 `running` (最多 20 秒), 4. `systemctl --user disable --now`。
  任一步失败: 删掉这条映射, 单元原来在跑就 `systemctl --user start` 回去。单元文件从不改动。
  回答 `{"results":[{"unit":"…","ok":true,"forwardId":"pf_…"}]}`, 失败项 `{"ok":false,"error":"…","rolledBack":true}`
- `POST /forwards/{id}/release-systemd` (If-Match, revision++) 撤销接管: 关映射, 等端口空出来,
  `systemctl --user enable --now <adoptedUnit>`, 单元起来后删掉映射; 单元起不来则映射恢复原状并返回错误。没有 `adoptedUnit` 时 400

### 3.9 修复环境 `/envfix` (#163)

切换客户端, 崩溃, SIGKILL 或断电后清理 hx-pxy 自己的残留。只改属于 hx-pxy 的东西; 别的程序 (Clash Verge 的端口, ip rule,
TUN, 进程, 自启项) 一律只报告, 不动。

`GET /envfix` 只读, 什么都不改 → `{"actions":[…],"checkedAt":"…"}`, 每项:
```json
{"id":"ip_rule:inet:9100:1a2b3c4d","kind":"ip_rule","privilege":"net_admin","target":"inet priority 9100 table 2468",
 "summary":"hx-pxy 留下的 ip rule (...), 表 2468 已空; 删除","manual":"sudo ip rule del priority 9100","undoable":true}
```
- `kind`: `system_proxy` (某个系统代理后端指向本机没人听的端口; `id` 为 `system_proxy:<kde|gsettings>:<端口>`, `target` 为后端名;
  端口是 hx-pxy 的才可执行: 代理开着改成当前混合端口, 关着改为不用代理; Verge 与未知端口只报告, 见 CLIENT.md §17), `environment_file` (environment.d 里同样的代理变量),
  `ip_rule` (9100-9110 / 表 2468, 8990 协议 161; Clash 的 9000-9010 / 表 2022 只报告), `stale_mihomo` (服务本数据目录,
  不是当前托管也不在排空的 Mihomo), `foreign_port` (hx-pxy 的端口被别人占), `resolv_conf` (没有 TUN 时 nameserver 是 198.18 假 IP)
- `privilege`: `user` 与 `net_admin` 由守护进程自己做 (后者用 TUN 授权时已有的 CAP_NET_ADMIN, 进程内 netlink);
  `root` 只给 `manual` 命令, 从不新增 sudo / pkexec; `report` 只报告
- `id` 对同一机器状态稳定, 预览拿到的 id 可直接执行; 诊断按发现调用单条修复也用它

`POST /envfix/apply` `{"ids":["…"]}` (1 到 256 个, 必填; 只执行确认过的) → `{"backupId":"…","results":[{"id","status","manual?","error?"}]}`;
执行前重新检测, `status`: `done`, `gone` (已不存在), `manual` (root / report 未执行), `no_privilege` (被拒, 附 `manual`), `failed`。
每项改动前先把原值写进数据目录 `envfix/<backupId>.json`; 没有任何改动时不留备份, 不给 `backupId`。

`GET /envfix/backups` → `{"backups":[{"id","createdAt","entries":[…],"undoneAt?"}]}`, 新的在前。
`POST /envfix/backups/{id}/undo` 逆序写回: 文件内容, 桌面代理键, 删掉的 ip rule 原样加回; 结束的进程不能撤销。
未知 id 404 `not_found`; 有项写不回 409 `undo_incomplete` (其余已写回)。

### 3.12 出口 IP 验货 `/ip-audit`

经隐藏测试入口逐个节点验出口, 报告形状与判定见 `docs/IP_QUALITY.md`。一次只跑一批, 节点轮流用测试入口; 跑的时候真延迟和网速测试会等它让出入口。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| POST | `/ip-audit/runs` | `{"group": "节点选择", "proxies": ["香港 01"], "fresh": false}`, 组展开到叶子节点并去重, 跳过 DIRECT 等内置; 最多 500 个; 202 回 run; 已有一批在跑回 409 `ip_audit_busy` |
| GET | `/ip-audit/runs/{id}` | run: `id`, `state` (running, done, canceled), `total`, `done`, `nodes[]` (`node`, `state` pending / running / done / failed, `type`, `grade`, `error`); `id` 可写 `current` |
| DELETE | `/ip-audit/runs/{id}` | 停止; 已完成的节点保留报告 |
| GET | `/ip-audit?tag=ai-clean&class=ai` | 已存的摘要: `node`, `exitIp`, `type`, `grade`, `score`, `tags`, `country` (定位多数, ISO 代码), `origin` (`native` / `broadcast` / `unknown`), `band` (纯净档, 见 `docs/IP_QUALITY.md`「纯净档」), `classes` (所在的自动分类组 id), `checkedAt`; 不带 tag / class 列全部 |
| GET | `/ip-audit/report?node=<名>` | 一个节点的完整验货单; 没有回 404 |
| GET | `/ip-audit/keys` | 哪些密钥已设: `{"abuseipdb": true, "ipinfo": false, ...}`; 键: `ipinfo`, `ip2location`, `proxycheck`, `abuseipdb`, `scamalyticsUser`, `scamalytics`, `cloudflare`, `ipqualityscore`, `ipdata`; 不回密钥本身 |
| PUT | `/ip-audit/keys` | `{"abuseipdb": "...", "clear": ["ipinfo"]}`: 非空字段设置, `clear` 删除, 其余不变 |
| GET | `/ip-audit/auto` | 自动验货: `auto`, `everyHours`, `slots`, `state` (off, idle, running, paused), `pausedFor` (latency_test, manual_run), `error`, `current` / `last` (一遍的计数: `nodes`, `traced`, `traceFailed`, `uniqueExits`, `audited`, `auditFailed`, `cacheHits`, `shared`, `startedAt`, `finishedAt`), `nextAt` |
| PUT | `/ip-audit/auto` | `{"auto": false, "everyHours": 12}`: 缺的字段不变; `everyHours` 1..168, 否则 400; 回同 GET |
| POST | `/ip-audit/auto/run` | 现在就检查一遍到期节点; 202 回同 GET |
| GET | `/ip-audit/classes` | 自动分类组: `[{"id": "ai", "group": "AI 可用", "rule": "...", "count": 12}]`, 顺序固定 |

自动验货 (`docs/IP_QUALITY.md`「自动验货」): 守护进程连上满 2 分钟且 2 分钟内没有测延迟/网速才跑第一遍, 之后每 10 分钟看一次; trace 每分钟最多 120 次; 每个到期节点经 4 个隐藏验货入口 (`hx-audit-1..4`, 与测试入口分开) 之一 trace 一次拿出口 IP, 同一出口只验一次, 新出口先验; 用户测延迟/网速时以及之后 15 s 暂停。分类组 `住宅干净`, `机房干净`, `AI 可用`, `Gemini 可用`, `流媒体可用`, `已污染` 出现在 `/groups` 里, 可以选, 规则可以指向它们; 成员变了才重新应用配置。给看板等前端的稳定字段是分类 `id` (`residential-clean`, `datacenter-clean`, `ai`, `gemini`, `streaming`, `polluted`), 组名只用于显示和规则

### 3.13 节点看板 `/board`

当前配置的每个叶子节点一行 (按配置里第一次出现的顺序, 再接已停用的), 拼上谁在用 (§3.4.2 的使用者), 上次测速, 所在组, IP 验货 (§3.12)
与用户自己的标签; 筛选, 排序, 分页都在守护进程, 客户端一次只拿一页。组列表变了才重建行, 每次请求只拼用量, 验货和标签。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/board/nodes?q=&region=HK&exitCountry=JP&band=clean&grade=A&type=vless&state=alive&tag=&group=&consumer=&inUse=1&sort=delay&offset=0&limit=100&window=1h` | 一页, 见下; `names=1` 时只回 `{"names": [...], "truncated": false}` (最多 20000), 给批量用 |
| GET | `/board/groups?window=1h` | `{"window", "subscription": <§3.1 的订阅视图, 含 nextUpdateAt, 加 lastChange>, "groups": [<§3.4.2 groups[] 的形状>], "consumers": {key: 使用者}}` |
| POST | `/board/batch` | `{"action": "tag" \| "untag" \| "disable" \| "enable" \| "group", "names": [...] 或 "filter": {同 GET 的筛选字段}, "tag": "常用", "group": "常用家宽"}` → `{"action", "changed", "scope", "kind"}` |

```json
{"total":7000,"matched":312,"offset":0,"limit":100,"window":"1h",
 "items":[{"name":"🇭🇰 HK 01","type":"vless","region":"HK","exitCountry":"JP","band":"native-residential","state":"alive","delay":90,"testedAt":"2026-12-30T10:00:00Z",
           "groups":["节点选择","香港"],"groupCount":5,"tags":["常用"],
           "ip":{"exitIp":"198.51.100.4","type":"residential","grade":"A","tags":["住宅","原生"],"country":"JP","origin":"native","band":"native-residential","checkedAt":"…"},
           "connections":4,"rate":{"up":100,"down":1948},"bytes":{"up":1024,"down":90000},
           "consumers":["app:/usr/bin/telegram-desktop"],"recent":["agent:hxe-hub|claude"]}],
 "facets":{"regions":[{"key":"HK","label":"香港","count":1200},{"key":"-","label":"未知","count":40}],
           "types":[{"key":"vless","count":5000}],"states":[{"key":"alive","count":5100}],"tags":[{"key":"常用","count":12}],
           "exitCountries":[{"key":"JP","label":"日本","count":800},{"key":"-","label":"未知","count":3000}],
           "bands":[{"key":"native-residential","label":"原生住宅","count":40},{"key":"unknown","label":"未知","count":3000}],
           "grades":[{"key":"A","label":"A","count":900},{"key":"unknown","label":"未评级","count":3000}],"inUse":9},
 "consumers":{"app:/usr/bin/telegram-desktop":{"key":"…","kind":"app","label":"Telegram","icon":"telegram","process":"telegram-desktop"}}}
```
- `state`: `alive` 测过有延迟, `dead` 上次失败, `untested`, `disabled` (用户停用, 已不在任何组); `region` 由节点名里的地名或旗帜
  认出 (ISO 代码, 认不出为空, 筛选用 `-`); `exitCountry` 是 IP 验货定位的出口国家 (与名字无关, 没验过为空, 筛选用 `-`);
  `band` 纯净档 `native-residential` 原生住宅, `clean` 干净, `fair` 一般, `polluted` 已污染, `unknown` 未知 (没验过或没评级), 规则见
  `docs/IP_QUALITY.md`「纯净档」; `grade` 筛选 `A`..`F` 或 `unknown` (含没验过的); `groups` 最多 4 个, `groupCount` 是全部; GLOBAL 不算组
- `consumers` 是最新一次采样里正在用它的使用者, `recent` 是窗口内用过的 (字节多的在前); 页内引用到的使用者在顶层 `consumers` 里给出
  身份 (`kind`: `app` 桌面程序, `agent` 统一入口与最快出口的调用方, `service` hx-pxy 的代理服务, `device` 局域网设备, `local` 本机)
- `subscription.lastChange`: 上次 **成功** 刷新对节点列表的改动 `{"at", "nodes", "added", "removed", "addedNames": [...], "removedNames": [...]}` (名字各按字典序留前 8 个, 计数精确); 从没成功刷新过时 null。
- `speed`: 最新一次多目的地网速 (§3.14) `{"medianBytesPerSec","minBytesPerSec","videoMinBytesPerSec","videoBand","source":"manual"|"auto","testedAt"}`, 没测过为 null
- `facets` 按整个看板计数, 不随筛选变; `bands` 与 `grades` 按固定顺序 (从纯到未知, A..F 再未评级), 只列有节点的值; `sort`: `name` `delay` (可用的快的在前) `traffic` `tested` (最近测的在前) `speed` (中位数快的在前)
  `video` (视频档 `4k` > `1080p` > `720p` > `low` > `unknown`, 同档按最慢视频目的地), 没测过的排最后; 空 = 此刻在用的按实时速率在前, 其余配置顺序;
  `limit` 默认 100, 最大 500
- 批量: `tag` / `untag` 只改元数据 (按订阅存, 1-32 字), 不动 revision 以外的状态; `disable` / `enable` 改当前订阅 `proxies` 增强层的
  `delete` 列表, `group` 在 `groups` 增强层的 `prepend` 里加 (没有就新建 `select` 组), 都是普通的可见增强, 编译并应用, 带 If-Match;
  `names` 与 `filter` 只能给一个, 最多 20000 个
- 进程识别: hx-pxy 编译客户端配置时把 `find-process-mode` 设为 `always` (原来 `off` 改 `strict`), 否则没有 PROCESS-NAME 规则的
  配置里每个程序都只显示为「本机」; 实测每条新连接多 0.15-0.24 ms CPU, 与 `/proc` 大小无关 (note `2026-12-30-node-board.md`)

### 3.14 网速结果与自动抽样 `/speed` (#253)

`GET /speedtest/multi` (§3.5) 跑完的结果按节点落库 (`source: manual`), 每节点留最近 10 条; 看板 (§3.13) 取最新一条做 `speed` 列。
自动抽样 (`source: auto`) **默认关** (机主订阅每月才 100 GB, 测速不能喧宾夺主)。打开后是服务自己的一个循环: 约每 20 分钟 (±25% 抖动) 最多测一个节点,
候选是最近一次延迟最低的 32 个可用叶子节点里 6 h 内没抽过的 (被取消的也算抽过), 再从中取没测过的, 或最新结果超过 24 h 的 (最旧的先);
每次只测一个目的地 (`cloudflare` / `apple` 轮换, 不测视频), 最多 2 MB / 5 s, 速率稳定提前停。
预算按月 (守护进程本地月): 用户给了 `monthlyMB` 就用它, 算所有自动抽样的字节; 否则是当前订阅 `subscription-userinfo` 总额 (`total`) 的 1%
(100 GB → 1 GB/月), 不知道总额时 500 MB/月, 只算该订阅下的自动抽样字节。字节来自测速流量账本 (迁移 53 `client_speed_spend`, 被取消的也记),
本月已用加上一次抽样 (2 MB) 会超预算就等 (最多等一天再看)。用户的延迟与网速测试开始时先停掉正在跑的抽样 (被停的不落结果, 但字节照记), 之后 2 分钟内不抽。

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/speed/history?node=` | `{"node", "results": [{"node","source","testedAt","totalBytes","medianBytesPerSec","minBytesPerSec","videoMinBytesPerSec","videoBand","tested","failed","destinations":[<§3.5 destination>]}]}`, 新的在前 |
| POST | `/speed/test?node=&mode=light\|full` | 看板的「现在测」: 默认 `light` (≤ 2 MB), `mode=full` 才测视频目的地; 结束时回 §3.5 的 `done` 形状 (含 `bytesUsed`), 并按 `manual` 落库; 测试入口被占时 409 |
| GET | `/speed/sampler` | 见下 |
| PUT | `/speed/sampler` | `{"auto"?: bool, "metered"?: bool, "monthlyMB"?: 0..100000}` (`0` = 回到按订阅额度); 关掉或标成按流量计费时停掉正在跑的抽样 |
| POST | `/speed/sampler/run` | 立即跑一轮 (仍受上面的跳过规则约束) |

`GET /speed/sampler`:
```json
{"auto":false,"metered":false,"monthlyMB":0,"chosen":true,
 "budget":{"bytes":1000000000,"source":"subscription","subscription":"<profile id>","quotaBytes":100000000000},
 "usedMonthBytes":12000000,"usedTodayBytes":2000000,
 "traffic":{"todayBytes":3900000,"monthBytes":40000000,"autoTodayBytes":2000000,"autoMonthBytes":12000000,
            "manualTodayBytes":1900000,"manualMonthBytes":28000000,
            "bySubscription":[{"id":"<profile id>","name":"机场 A","monthBytes":40000000,"quotaBytes":100000000000}]},
 "state":"off","reason":"","current":"","error":"","last":null,"nextAt":"…"}
```
- `budget.source`: `setting` (用户的 `monthlyMB`), `subscription` (订阅总额的 1%), `default` (500 MB); `usedMonthBytes` 是本月记在这份预算上的自动抽样字节
- `traffic` 是所有测速 (自动 + 手动, 含单目的地 `/speedtest`, 含失败与被取消) 本地当天与当月的下载字节; `bySubscription` 按测试时的当前订阅分 (`id` 空 = 当时没有订阅)
- `reason` (`state=waiting`): `metered` 用户标了按流量计费, `budget` 本月预算用完, `user_test` 用户刚测过, `no_candidate` 没有该测的节点, `probe_busy` 测试入口被占
- 默认 `auto: false`; 旧设置里没改过的 (`dailyMB` 没给或还是旧默认 300) 一律读成关, 改过预算的保留开关; `chosen` 表示用户经 PUT 改过。
  按流量计费目前由用户在这里标, 不读系统的计量连接状态

### 3.15 智能选配 `/smart-pick` (#254)

槽 (slot) 是「用途 × 地区」: 用途是 `default` (入口组, MATCH 规则的目标) 或一个 IP 验货分类组 (`residential-clean`, `datacenter-clean`,
`ai`, `gemini`, `streaming`; `已污染` 不算用途); 地区是 `any` 或出口国家 ISO 代码 (先看验货定位的国家, 没验过看节点名, 与看板一致)。
槽 id 为 `<用途>:<地区>`, 如 `ai:JP`。打开的槽让该用途的 select 组停在这个地区里分最高的节点; 一个组只能选一个成员, 所以同一用途同时只开一个地区,
打开一个会关掉同用途的其它地区。默认全关, 只存打开的槽 (元数据 `client_smart_pick`)。

- 节奏: 与自动抽样 (§3.14) 同节奏, 约每 20 分钟 (±25%) 一轮, 每轮最多 4 个槽 (`slotsPerRound`, 轮转); 用户测延迟或网速时让路。每个没钉住的槽每轮对组跑一次延迟测试
- 打分 (0..100) = 100 × (0.35 延迟 + 0.40 网速 + 0.25 纯净), 每项 0..1: 延迟 ≤50 ms 为 1, ≥1000 ms 为 0, 线性; 网速取最新一条结果的中位数,
  ≤100 KB/s 为 0, ≥12.5 MB/s (100 Mbps) 为 1, 对数; 没测过为 0.5; 纯净档 `native-residential` 1, `clean` 0.8, `fair` 0.5, `unknown` 0.3, `polluted` 0。没响应延迟测试的节点不是候选
- 滞回: 同一个候选连续两轮 (`confirmRounds`) 都比当前节点高至少 20% (`switchMargin` 1.2) 才换; 当前节点没响应或不在这个地区时立即换成最高分的。
  数据面重载后组回到第一个成员时, 上一次的选择直接放回 (`restored_pick`)
- 手选钉住: 用户在组上选过的成员 (记住的选择, `PUT /groups/{name}`) 钉住这个组, 智能选配只打分不换, 直到 `unpin`。打开与取消钉住会立即评估该槽一次, 但挑战者从零计数, 所以确认换节点总要等下一轮
- 换节点走同一条关闭路径 (`switchClose`, §3.1), 原因记为 `autopick`

| 方法 | 路径 | 说明 |
| --- | --- | --- |
| GET | `/smart-pick` | `{"weights":{"latency","speed","purity"},"switchMargin","confirmRounds","slotsPerRound","nextAt","slots":[<slot>]}`; 列出运行文档里每个用途的 `any` 和各地区槽, 以及组已不在的已开槽; 不跑测试 |
| PUT | `/smart-pick/slots/{id}` | `{"enabled": bool}` (必填); 回 `<slot>`; 未知用途或地区不是两个字母 400 |
| POST | `/smart-pick/slots/{id}/unpin` | 忘掉用户在该组上的选择, 回 `<slot>`; 运行文档没有该用途的组 404 |

`<slot>`: `{"id","purpose","purposeLabel","region","regionLabel","group","enabled","pinned","current","candidates","reason","score"?,"best"?,"pending"?:{"node","rounds"},"lastSwitch"?:{"from","to","reason","at"},"roundAt"?}`;
`score` (当前节点) 与 `best` 为 `{"node","delayMs","medianBytesPerSec","speedKnown","band","latency","speed","purity","total"}`。

- `reason`: `disabled`, `waiting` (还没评估), `pinned`, `no_group` (运行文档没有该用途的 select 组), `no_candidates`, `keep_best`, `within_margin`,
  `confirming`, `switched_better`, `switched_current_gone`, `restored_pick`, `switch_failed`

## 4. 事件流

`GET /events?topics=state,traffic,connections,logs,forwards` (SSE, 默认 `state,traffic`), 15 秒心跳注释行

| event | data | 频率 |
|---|---|---|
| `state` | 完整 `/status` | 每次 revision 变化; 连接建立时先发一次 |
| `traffic` | 同 `GET /traffic` (§3.4.1, 含 `direct` `proxy` `reject` `top`) | 每秒 |
| `connections` | 同 `GET /connections` | 每秒, 只在订阅了该 topic 时 |
| `groups` | `GET /groups` | 选择或延迟变化时; 内容和这条流上一份相同就不发 |
| `groups.summary` | `GET /groups?view=summary` (§3.3.2) | 同 `groups`, 只在订阅了该 topic 时 |
| `groups.snapshot` | `{"version":1,"groups":[…同 GET /groups…]}` | 订阅了 `groups.delta` 时, 连接建立后先发一次 |
| `groups.delta` | 见下 | 同 `groups`, 只发变化, 只在订阅了该 topic 时 |
| `log` | `{"time":"…","level":"info","source":"dataplane","message":"…"}` | 实时, 只在订阅时 |
| `forwards` | 同 `GET /forwards` (§3.8, 含每条 `status`) | 连接建立时一次, 之后映射或其状态变化时, 只在订阅时 |
| `restarting` | `{"reason":"shutdown"}` | 守护进程开始停止时发一次, 随后服务端关闭这条流; 不论订阅了哪些 topic |

前端收到 `state` 时用 `revision` 判断本地缓存是否过期; 收到 `groups` 直接替换。

`groups.delta` (#145): 上万成员的组每次测速一份完整 `groups` 有几 MB, 增量只带变化:
```json
{"from":4,"version":5,
 "order":["节点选择","hx-probe","GLOBAL"],
 "groups":[{"name":"hx-probe","members":[{"name":"a","type":"vless","udp":true,"delay":96,"alive":true}]},
           {"name":"节点选择","head":{"type":"select","now":"b","hidden":false,"userHidden":false,"icon":""}},
           {"name":"新组","head":{…},"all":[…]}]}
```
- `version` 是这条流自己的序号, 快照为 1, 每个增量加 1; `from` 是它所基于的版本。`from` 和本地不一致 (中间丢了) 就重连这条流拿新快照
- `groups` 只列新出现或有变化的组: `head` (组的其他字段) 变了才带; 成员名或顺序变了 (新组也是) 带完整的 `all`;
  否则 `members` 只列值变了的成员, 按 `name` 替换
- `order` 只在组的集合或顺序变了时带, 是全部组名; 不在里面的组已删除
- 应用配置 (切换 profile, 改规则或订阅) 后总会推一次; Mihomo 自己的 url-test 健康检查改的延迟不触发推送 (同 `groups`)
- 不认识这个 topic 的旧守护进程回 400 `invalid_request`, 客户端退回订阅 `groups`

收到 `restarting` 表示守护进程正在退出, 通常是重启 (更新, `systemctl restart`)。客户端应进入「重连中」而不是
「断开」, 保留最后一次 state, 按短的固定间隔重连 (新进程初始化期间答 503 `starting`, 见 §1)。服务端不再等这条流自己结束, 所以重启不会被开着的事件流
拖住。不认识这个事件的旧客户端照常把流结束当作断线处理。Qt 客户端 (#109): 收到后 20 次重连固定 250 ms, 再回到指数
退避; 页面保留最后的数值并置灰, 8 秒仍未连上才清空并显示「未连接」。

### 4.1 全局事件流 `GET /api/v1/events`

两种形态都有, 鉴权同任一 `/api/v1/*` (会话, API Key, 或 §1 的本机令牌)。SSE, 15 秒心跳注释行, 只有一种业务事件:

`event: state` / `data: {"revision": 1797663994993, "kind": "listeners", "id": "abc"}`

守护进程停止时与 §4 相同, 先发 `event: restarting` 再关闭流。其他长流 (`overview/stream`, `logs/stream`,
`terminal/metrics`, `client/speedtest`, 远程透传的 SSE) 在停止时直接结束, 不发这个事件。

- `/api/v1/*` 上每个被接纳且返回 2xx 的非 GET 请求让全局 `revision` +1 并推一条; 失败或被拒的写不计; `auth/*`, `terminal/*`, `mcp` 不计
- `kind` 为路由首段 (`nodes`, `subscriptions`, `proxy-groups`, `listeners`, `settings` …); `client`, `residential`, `fleet`, `entry`,
  `system`, `dataplane` 下取前两段 (`client/profiles`, `residential/channels`); `id` 为其后一段, 可能为空
- `kind: "*"` = 全量重载: 连接建立时的第一条, 以及读得太慢丢了积压 (每流缓冲 64) 时的补发
- 全局 `revision` 起点为启动时的毫秒时间戳, 重启不回退; 与 §2 的客户端层 `revision` 是两个计数器。GET 响应带 `X-HX-State-Revision`
- 同时最多 32 个流, 超出 429 `too_many_streams`; 后台变更 (定时刷新, 检测) 暂不推送

## 5. 客户端覆盖 (编译最后一步)

- `mixed-port` 等入站端口取客户端设置 (导入时取自 Verge), `allow-lan` 默认 false
- `external-controller` 只由控制面管理 (Unix Socket), 订阅里的值丢弃; 前端不直连
- `mode` 取 §3.1
- TUN 开: hx-pxy 拥有 `enable=true, device=hx-pxy-tun, auto-route=true, auto-detect-interface=true` 与 `iproute2-*` (表 2468 / 规则 9100);
  `route-exclude-address`, `exclude-interface`, `exclude-uid`, `dns-hijack` 取 profile 与 hx-pxy 的并集 (至少 `any:53`, 私有网段, libvirt, 共存 TUN 的网段);
  `strict-route` 固定为 false; 其余键 (`mtu`, `stack`, `auto-redirect`, `inet6-address`, `route-address` ...) 沿用 profile 的 `tun`,
  没写时 `mtu=1500, stack=system, auto-redirect=false`; 不加 `sniffer`, 订阅写了才有
- 规则表最前插入 `PROCESS-NAME,hx-pxyd,DIRECT` (控制面自己的外连不进代理) 与 `PROCESS-NAME,hxoad,DIRECT`; 有诊断监听器 (§3.7) 时为
  `AND,((PROCESS-NAME,hx-pxyd),(NOT,((IN-NAME,hx-diag)))),DIRECT`, 诊断请求照常过规则
- `blockPCDN` (§3.1) 开时, 紧跟在这些客户端规则 (进程, TUN 绕过, 自有入站) 之后插入 `RULE-SET,hx-pcdn,REJECT`, 规则集是 inline
  `classical`, 内容是随客户端发布的 `internal/dataplane/mihomo/pcdn.list` (只收纯 PCDN / P2P / STUN 域名, 不收主 CDN);
  它排在订阅与增强层的 DIRECT 之前, 所以订阅把 `bilivideo.com` 写成 DIRECT 也挡得住 PCDN 边缘。订阅里有同名规则集时 `name_conflict`
- `routeGoogleAI` (§3.1) 开且文档里 `Gemini 可用` 组有 REJECT 以外的成员时, 同一位置插入 `RULE-SET,hx-google-ai,hx-google-ai`:
  inline `classical` 规则集是 `internal/dataplane/mihomo/google-ai.list` (Code Assist / Antigravity, Gemini API 与网页, AI Studio,
  Vertex, NotebookLM, Google 登录 accounts.google.com / oauth2.googleapis.com), 隐藏 url-test 组 `hx-google-ai` 的成员同 `Gemini 可用` (provider 成员沿用它的 filter), `generate_204` 健康检查
  300 s。订阅的 `DOMAIN-KEYWORD,google` 这类规则因此挡不住它; 分类组为空时不插, 由订阅照旧决定。同名组或规则集 `name_conflict`
- hx-pxy 自有的监听器, 共享入口, 统一入口 hub 与它们的 `sub-rules` 原样保留, 与 profile 合并;
  profile 里的节点或组与 hx-pxy 自有名字冲突时编译失败 (`name_conflict`), 不静默覆盖
- server 形态 + `HX_PXY_CLIENT_LAYER=1` 时客户端层可选: 已落库的合并失败让数据面退回纯服务端文档 (下游监听器不断),
  原因在 `/status.dataplane.lastApplyError` 与 `/api/v1/dataplane/status.client_layer_error`; 客户端写操作的预校验仍直接返回 `name_conflict`
- `/api/v1/dataplane/status.adopted`: 在跑的 Mihomo 是上一个 hx-pxyd 拉起, 本进程接管的; `pending_restart`: 非空
  (`binary_updated`) 表示它跑的是旧二进制, 连接排空后会被重启 (`docs/RELIABILITY.md` §14.3); 两者缺省为 false / 空
- `/api/v1/dataplane/status.draining_pids`: 同数据目录里除在跑者外仍在排空旧连接的 Mihomo, 到截止时间由本进程停掉
  (#93, `docs/RELIABILITY.md` §14.3); 缺省省略
- `/api/v1/dataplane/status.conflicts`: 上次 Apply 时被别的进程占着的端口, 数据面绕开它们照常运行; 每项
  `{endpoint, bind_address, port, pid?, comm?, moved_to?}`: 客户端 mixed / socks / http 端口挪到 `moved_to`,
  其余监听器暂不提供; `pid` / `comm` 是占用进程 (查不到时缺省, 例如 root 的服务)。端口空出后看护自动收回,
  该字段随之消失; 没有冲突时缺省 (`docs/RELIABILITY.md` §4.2)
- `/api/v1/dataplane/status.degraded`: `last_known_good` 表示本进程还没有任何配置被接受 (启动时编译或 `mihomo -t`
  失败), 数据面跑的是上一次留在磁盘上的 `active.yaml`; 此时 `running` 为 true, `last_error` 是那次 Apply 的错误。
  看护每轮重做完整 Apply (计入熔断), 成功后该字段消失; 正常时缺省。兜底也起不来时没有数据面, 守护进程把桌面系统代理
  恢复成原值 (存储的开关不变), 数据面恢复服务后按开关重新写入 (`docs/RELIABILITY.md` §4.2)
- `/api/v1/dataplane/status.tun_withheld`: 存储的 TUN 开关是开的, 但在跑的文档把 TUN 让出了, 值为原因 code:
  `foreign_tun` (发现别的 TUN) | `no_capability` (Mihomo 二进制没有 CAP_NET_ADMIN, 典型是 AppImage 更新后新二进制
  丢了 setcap); 其余端口照常服务。原因消失后看护重做一次 Apply 让 TUN 回来 (独立窗口, 有界); 没有让出时缺省
  (`docs/RELIABILITY.md` §4.2)。Qt 客户端据此提示重新授权是后续工作

## 6. 系统代理

- 开: 本机存在的每个后端, 恢复记录里还没有的先记下当前值 (`$XDG_STATE_HOME/hx-pxy/restore.json`, version 2 按后端名存;
  version 1 的单桌面记录读入时转换, 缺的后端在下次开启时补记), 再全部写入 `127.0.0.1:<mixed>`; 关: 按记录逐后端写回,
  有后端写失败就保留记录 (下次关或启动时再还原)
- `kde` (有 `kwriteconfig6`): `kwriteconfig6 --file kioslaverc --group 'Proxy Settings'` + `dbus-send --type=signal /KIO/Scheduler org.kde.KIO.Scheduler.reparseSlaveConfiguration string:''`;
  通知失败 (注销时会话总线已走) 只记 warn, 不算还原失败
- `gsettings` (有 `gsettings` 且 `gsettings writable org.gnome.system.proxy mode` 成功): `gsettings set org.gnome.system.proxy mode manual`
  及 http/https/socks 子键, mode 最后写并读回核对 (没有会话总线时 gsettings 写进内存后端也返回成功, 读回不一致即报错)
- `env` (恒有): `~/.config/environment.d/90-hx-pxy.conf` 写 `http_proxy` 等 (新登录生效)
- 守护进程环境缺 `DBUS_SESSION_BUS_ADDRESS` 时, 这些命令补 `unix:path=$XDG_RUNTIME_DIR/bus` (路径存在才补)
- 守护进程启动时若存在 restore.json 而系统代理开关为关, 先按它还原 (上次崩溃)

## 7. 远程服务器 `/api/v1/remotes` (U5)

两种形态都有 (`system/info.features` 含 `remotes`), 鉴权同任一 `/api/v1/*`。本机守护进程登记远程 hx-pxyd 并转发管理请求,
不转用户流量; 远程的 API Key 用主密钥封存, 读出只有 `api_key_masked` (`hxk_****9f2c`)。

- `GET /remotes` → `{"items":[{"id":"remote-…","name":"东京 VPS","transport":"https","url":"https://…","api_key_masked":"hxk_****9f2c","created_at":"…","updated_at":"…","last_test":{…}}]}`;
  `last_test` 是本次守护进程运行里最近一次 `test` 的结果 (见下), 没测过时不出现
- `POST /remotes` → 201 条目。`https`: `{"name","transport":"https","url","api_key"}`, 明文 `http://` 只允许环回主机;
  `ssh`: `{"name","transport":"ssh","api_key","ssh":{"host","port":22,"user","identity_file","remote_port":19090}}`,
  用系统 OpenSSH 开 `-L` 隧道 (读 `~/.ssh/config` 与 agent), 闲置 10 分钟关闭; ssh 字段不能以 `-` 开头
- `GET/PUT/DELETE /remotes/{id}`: PUT 不带 `api_key` 保留原 Key, `""` 清空; DELETE → 204 并关掉它的隧道
- `POST /remotes/{id}/test` → 已知远程总是 200, 失败也是结果:
  `{"ok":true,"latency_ms":48,"version":"1.9.0","profile":"server","features":[…],"dataplane":{"state":"running","running":true,"version":"v1.19.29"},"today":{"upload_bytes":…,"download_bytes":…},"tested_at":"…"}`;
  失败时 `ok:false` 与 `code`: `unreachable` (ssh 的报错尾部在 `message`), `tls_error`, `unauthorized` (远程不认 Key),
  `version_skew` (远程没有 `features`, 即 U1 之前或不是 hx-pxyd)。结果留在内存, 列表以 `last_test` 带出, 状态灯读它
- `ANY /remotes/{id}/api/{path...}` 透传到远程 `/api/v1/{path...}`, 查询串原样; 出站去掉本机的 `Authorization`, `Cookie`,
  `X-CSRF-Token`, `X-API-Key`, `Origin` 与转发头, 只带远程 Key (`terminal/*` 改带 2FA 会话, 见 §7.4), 回来的 `Set-Cookie` 丢掉; `text/event-stream` 逐事件流式, 不经本机 gzip;
  透传写不改本机 `revision` (远程的事件流经透传读 `events`); 请求体 ≤ 4 MiB, 普通应答 30 s

错误体 (`{"error":{"code","message","request_id"}}`):

| 状态 | `code` | 何时 |
| --- | --- | --- |
| 404 | `not_found` | 未知远程 |
| 409 | `conflict` | 重名 |
| 422 | `validation_failed` | 登记字段不合法 |
| 400 | `invalid_remote_path` | 透传路径含编码的点段或 `%2F` |
| 403 | `remote_auth_write_denied` | 透传 `auth/*` 的写 |
| 413 | `body_too_large` | 请求体超过 4 MiB |
| 501 | `remote_upgrade_unsupported` | `terminal/ws` 以外的 WebSocket 升级 (终端见 §7.4) |
| 502 | `remote_unreachable`, `remote_tls_error`, `remote_unauthorized` | 连不上远程; 远程回 401 也改写为 502 `remote_unauthorized` |
| 504 | `remote_timeout` | 远程 30 s 内没应答 |

本机的 401 只表示调用者自己的本机凭据错了: 客户端不能因为远程 Key 被拒就丢掉本机令牌, 所以连接类 code 一律带 `remote_` 前缀;
`test` 结果里的 `code` 是结果字段, 用不带前缀的原名。远程自己的其他错误 (4xx/5xx) 原样透过。

### 7.4 远程终端与系统更新 (U6)

远程的终端路由只认通过了远程自己 2FA 的会话, 不认 API Key。本机守护进程用 API Key + 用户输入的验证码向远程换一个会话,
留在内存 (重启即失效, 远程改动或删除时丢弃), 只用于透传 `terminal/*`; 会话与 Key 都不回给客户端。

- `POST /remotes/{id}/terminal/session {"code":"123456"}` → 200 `{"status":"verified","expires_at":"…"}`。码交给远程的
  `POST /api/v1/auth/2fa/session` (只收 API Key 调用者, 回 201 `{"token","csrf_token","expires_at"}`, 会话绝对上限 12 h,
  2FA 窗口按远程设置过期, 打开的终端续期); 重复验证时注销旧会话
- `DELETE /remotes/{id}/terminal/session` → 204, 忘掉会话并尽力在远程 `auth/logout`; 下次打开要求新码
- 透传 `remotes/{id}/api/terminal/*` (如 `terminal/status`) 带持有的会话 (写请求加它的 `X-CSRF-Token`), 不带 API Key; 没有会话或
  远程回 401 (会话过期, 随即丢弃) 都回本机 403 `remote_terminal_requires_two_factor_verification`
- `GET remotes/{id}/api/terminal/ws` (WebSocket): 唯一放行的升级; `Origin` 缺省 (桌面客户端) 或等于本机守护进程, 否则 403
  `origin_mismatch`; 出站去掉 `Origin`; 101 后双向转发, 不受 30 s 应答计时。帧沿用远程终端协议: 二进制帧是 PTY 输出,
  文本帧是 JSON (`input`, `resize`, `ping` / `pong`, `cwd`, `mode`); 客户端把远程报来的 `cwd` 回送, 重连回到原目录
- 系统更新没有新路由: `POST remotes/{id}/api/system/update` 经透传到远程 (API Key 不要 2FA step-up), 202 `{"accepted":true}`;
  远程安装后重启, 客户端轮询 `POST remotes/{id}/test` 直到 `version` 变化。远程不能自动更新时回 503 `update_unavailable`

| 状态 | `code` | 何时 |
| --- | --- | --- |
| 422 | `invalid_two_factor_code` | 远程不认这个码 (远程原样回) |
| 409 | `two_factor_not_enabled` | 远程没开 2FA; 终端在远程开启 2FA 前不开 |
| 429 | `two_factor_locked_out` | 错码过多, 稍后再试 |
| 403 | `remote_terminal_requires_two_factor_verification` | `terminal/*` 没有持有的会话, 或远程结束了它 |
| 403 | `origin_mismatch` | WebSocket 的 `Origin` 不是本机守护进程 |
| 502 | `remote_terminal_unsupported` | 远程版本没有 `auth/2fa/session`; 先系统更新 |
| 502 | `remote_bad_reply` | 远程回了 201 却没有会话 |

连接类错误同 §7 (`remote_unreachable`, `remote_tls_error`, `remote_unauthorized`, `remote_timeout`)。

## 8. MCP `POST /api/v1/mcp`

给 Agent 用的 MCP 端点 (streamable HTTP, 每个 POST 一条 JSON-RPC 2.0 请求, 应答是普通 JSON; GET 回 405, 没有服务端推送)。
鉴权同任一 `/api/v1/*`: 本机令牌 (§1, 只收直连环回), 管理员会话或 API Key; 例外: 有客户端层时, 管理员还没建好 (`/api/v1/*`
在环回上暂时开放) 也只收本机令牌, 无令牌 401, 与 `/api/v1/client/*` 一致, 免得能访问环回的网页替机主切节点或改模式; 请求体上限 64 KiB。入口由 `system/info.mcp` 公布 (§1.1),
给 Agent 的说明在仓库 `skills/hx-pxy/SKILL.md`。

- `initialize`: `protocolVersion` 取调用方给的 `2024-11-05` / `2025-03-26` / `2025-06-18` 之一, 否则 `2024-11-05`;
  有客户端层时带一段中文 `instructions`; 另有 `ping`, `tools/list`, `tools/call`; 没有 `id` 的通知回 202
- `tools/list` 每个工具带 `inputSchema` 与 `annotations.readOnlyHint`; 描述以 `[只读]` 或 `[写入: …]` 开头
- `tools/call` 的结果是一段 `text` (JSON), 超过 48 KiB 截断并注明; 失败为 `isError: true`, 文字以错误 code 开头
  (`invalid_request`, `not_found`, `revision_conflict`, `probe_busy`, `diagnose_busy`, `dataplane_not_running`, `request_timeout`, …);
  未分类的内部错误只回 `operation failed`, 原因写进日志
- `tools/call` 成功或失败都记为最近一次调用 (`system/info.mcp.lastCallAt`); MCP 请求不推全局事件 (§4.1), 客户端层的写照常推 `state`

客户端工具 (有客户端层时):

| 工具 | 读/写 | 参数 | 回答 |
|---|---|---|---|
| `status` | 只读 | - | `version` `revision` `mode` `activeProfile` `tun{enabled,active,available,reason,activeReason}` `systemProxy{enabled,applied}` `dataplane{serving,version,lastApplyError}` `mixedPort` `closeOnSwitch` `switchClose` |
| `explain_route` | 只读 | `host`, `probe` (默认 true) | §3.8 |
| `list_groups` | 只读 | `q`, `limit` (默认 100, 最多 300) | `{total, matched, items:[{name,type,now,members,alive,hidden}], truncated?}`, 不列成员 |
| `group_members` | 只读 | `name`, `q`, `alive_only`, `sort` (`config` / `delay`), `limit` (默认 50, 最多 200), `cursor` | `{group,type,now,total,matched,items:[{name,type,udp,delay,alive}],next_cursor?}` |
| `select` | 写 | `group`, `node`, `revision?` | `{group, now, revision}`; 同 `PUT /groups/{name}` (含 switchClose) |
| `set_mode` | 写 | `mode` (`rule` / `global` / `direct`), `revision?` | `{mode, revision}`; 同 `PUT /mode` |
| `test_delay` | 只读 | `node` 或 `group` (二选一), `url`, `timeout_ms` (默认 5000, 最多 30000) | 节点 `{node, delayMs, alive}`; 组 `{group, tested, alive, dead, fastest:[最快 10 个]}` |
| `connections` | 只读 | `host` (主机 / 目标 / 进程包含), `limit` (默认 20, 最多 100) | 新的在前 `{total, matched, items, truncated?}` |
| `diagnose` | 只读 | `url` | §3.7 |

- `revision` 即 §2 的 If-Match: 给了且不等于当前 revision 时 `revision_conflict`, 不给不校验
- 路由工具 (有路由规则时, 两种形态都有): `apply_rules {yaml}` (写), `routing_groups`, `get_rules`; 没有客户端层时 `list_groups`
  仍是 `routing_groups` 的旧名, 有客户端层时这个名字归上表

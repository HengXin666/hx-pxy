# HX-Pxy 客户端 v0.3.25

0.3.24 之后合入的三个 PR: Google AI (Antigravity / Gemini Code Assist, Gemini, AI Studio) 自动走 Gemini 认可地区的出口,
验货按 Gemini 报出的地区判可用; Google 登录域名也走这条分流; 共享入口按成员记账, 中转页显示最近使用并能批量删闲置监听器

## 升级后会变什么 (先看这里)

- 新自动分类组「Gemini 可用」: 验货里 Gemini 可用且 Gemini 报出的地区受支持 (中国大陆, 香港, 澳门等不算) 的出口
- 内置「Google AI 分流」默认开: Code Assist / Antigravity, Gemini API 与网页, AI Studio, Vertex, NotebookLM, 以及 Google 登录
  (`accounts.google.com`, `oauth2.googleapis.com`) 在订阅规则之前走隐藏的 url-test 组 `hx-google-ai` (成员 = 「Gemini 可用」)
- 「Gemini 可用」在升级后的下一遍验货才有成员 (手动验货立即); 没成员之前不加规则, 行为同旧版
- 以前判成 Gemini 可用的香港出口, 重新验货后改判不可用
- 中转页每个服务行显示「最近使用 · N 天前 / 从未」, 可筛选「从未使用 / 30 天未用」后批量删除
- 数据库迁移一步 (`traffic_totals.last_used_at`), 装上后不能直接换回 0.3.24 及以前的守护进程

## Google AI 走 Gemini 认可地区的出口 (#236, 关闭 #235)

- 起因: 机场的新加坡出口被 Google 定位到 CN, Antigravity 报 `not currently available in your location`; 订阅把全部 Google 流量按关键字交给一个通用组
- 验货按 Gemini 网页报出的地区判定, 受支持时打 `gemini-region` 标签; 分类组 `Gemini 可用` 要等级 A..C 且有该标签
- 编译时把 `google-ai.list` 编成 inline 规则集, 插在开头的客户端规则之后、订阅规则之前; 搜索, YouTube 仍听订阅
- `PUT /api/v1/client/google-ai-route` 开关, `/status.routeGoogleAI`; Qt 设置页暂无开关

## Google 登录也走 Google AI 分流 (#238, 关闭 #237)

- 名单加 `accounts.google.com`, `oauth2.googleapis.com`: Antigravity 登录, 刷新令牌与 Code Assist 从同一地区出去
- 浏览器里的 Google 账号登录也因此走「Gemini 可用」的出口

## 共享入口按成员记账, 闲置监听器批量删除 (#232, 关闭 #231)

- 共享入口的连接按 (入口名, 用户名) 记到成员监听器, `traffic_totals` 加 `last_used_at`
- `GET /listeners/usage`, `POST /listeners/unused/delete` (逐个复核, 有一个不符整批拒绝)
- 中转页显示最近使用, 筛选后二次确认再删

## 升级

在 设置 → 关于 里检查更新, 或下载 `HX-Pxy-0.3.25-x86_64.AppImage` 用 `client/qt/packaging/install-local.sh` 安装

## 本版合入

| PR | 合入提交 |
| --- | --- |
| #238 Google 登录域名也走内置 Google AI 分流 | 3933158 |
| #236 Google AI 走 Gemini 认可地区的出口 | c1586fe |
| #232 共享入口按成员记账, 中转页最近使用与闲置批量删除 | c0d6fe3 |

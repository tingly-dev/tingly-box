# Web Tool 只在 rule flag 上：选择与就地配置

> 状态：已实现（PR #2885，2026-12-02；决定见 TEP #2889）。运行时语义权威：
> `rule-flags.md` §4.1。相关：`mcp.md` §6、`arch/web-server-tools-arch.md`、
> `deepseek.md`、`ux-principles.md` §2/§11/§12。截图在 `pr-assets` 分支的 `pr2885/`。

## 1. 问题

内置网页工具（`mcp_web_search` / `mcp_web_fetch`）是否可用曾由三处决定：Server Tools 页的
全局开关、Agent 的 Web Tool 开关、rule 的 `web_tool` flag。用户要回答“Web Tool 开没开”
得看三个地方，违背 SSOT。另外它要的 key 只能在 Server Tools 页的抽屉里填：rule 弹窗只有两个
复选框，不提示需要 key；没有 token 的 DeepSeek 还显示 `Configuration ready`，用户只能等模型
调用失败才发现。`GET /mcp/config` 还会把 key 明文下发。

旧路径（约 10 步，跨 2 个页面）：rule `⋯` → Plugins → Tools → 勾选 → Save → 离开到
Power-ups → Server Tools → Web tool settings → 选来源、粘贴 token → Save → 回 Agent 页。

![旧：rule 弹窗只有复选框](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/before-rule-catalog.png)

![旧：key 在另一个页面的抽屉里填，没 token 也显示 ready](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/before-server-tools.png)

## 2. 决定（TEP #2889）

**Web Tool 是一个 rule flag**；实现上仍是 Server Tool（`server-webtools` source，stdio 子进程），
但界面和启用入口统一到 flag：

- **启用**只看 flag：rule 自己的 `web_tool`，否则 Agent 的 Web Tool 开关（该 flag 的 scenario
  默认值），否则不提供；`none` 让 rule 退出。
- **去掉全局开关**，不做迁移（破坏性；原全局开关属实验功能）。升级后，没选的 rule 在 Agent
  开关关着时不再得到网页工具。
- **Server Tools 页不再列出 Web Tool**（只剩 Advisor）。来源和 key 在 rule 的 Web Tool 行里
  就地编辑，Agent 的 Web Tool 行也能打开同一组行。
- **直连 `/v1/tools/*`** 不属于任何 rule：所选后端是 DeepSeek 且 token 已配置即可用（仍只接受
  owner key、共享限流）。也就是说，为某条 rule 保存的 DeepSeek token 也能被直连接口使用。
- Advisor 不变。

key 的存放：**全局一份**（`server-webtools` 的 env），不按 rule 存（secret 会进 rule JSON、
运行时要按 rule 换 stdio 子进程、同一账号复制 N 份），也不从模型 provider 取（#2862 刚因
“confusing”删掉，且 Serper 没有对应 provider）。

## 3. 界面

### 3.1 rule 的 Web Tool：每个工具一行

```
[✓] Web Search  [DeepSeek ▾]  [sk-…3f9a · saved   ×]  Ready      Test
[ ] Web Fetch   [DeepSeek ▾]  [sk-…3f9a · saved   ×]             Test
    Chosen for this rule only.  Follow the agent again
    Source and token are shared by every rule and agent. Save applies both.
```

- **勾选**：始终显示这条 rule 实际拿到的工具。rule 没选且 Agent 开关开着时，勾选是灰色的，
  说明“跟随这个 Agent 的 Web Tool 开关”。第一次改动先把继承来的集合复制成 rule 自己的选择
  再应用这次点击（看到什么存什么），之后出现“仅对这条规则生效 · 恢复跟随 Agent”。取消最后一个
  勾：Agent 开着时存 `none`（rule 退出），否则存空。
- **来源**：Search `DeepSeek / Serper / Keenable / DuckDuckGo`，Fetch `DeepSeek / Jina Reader`；全局一份。
  下拉里免 key 的来源（DuckDuckGo）标“No key”，key 可选的（Jina Reader）标“Key optional”。
- **Token**：绑定所选来源需要的 key（DeepSeek → `DEEPSEEK_API_KEY`，Serper →
  `SERPER_API_KEY`，Keenable → `KEENABLE_API_KEY`，Jina → `JINA_API_KEY`（可选），DuckDuckGo 不需要）。已存的 key 只显示 hint；两行都用 DeepSeek 时是同一个
  token。输入即替换；清空输入 = 不变；`×` = 保存时删除。
- **状态**：按草稿计算，`Ready` / `Needs key` / `Invalid source`；只对 rule 实际用到的工具显示。
- **Test**：用这一行当前（可未保存）的来源和 key 真实调用一次，结果显示在下方；保存时不自动
  调用（会计费）。
- **保存**：弹窗的一个 Save。先写共享的来源 / key，成功后再写 rule；共享设置失败则 rule 也
  不写。Cancel 什么都不写。

![rule 没选时跟随 Agent：灰色勾，缺 key 照样提示](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/after-10-rule-follows-agent.png)

![取消一个勾后变成仅此 rule，可恢复跟随 Agent](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/after-11-rule-only.png)

![粘贴 token 后 Ready，Test 结果就地显示](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/after-14-typed-tested.png)

![另一条 rule：已存 token 只显示 hint](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/after-15-saved-hint.png)

新路径：rule `⋯` → Plugins → Tools → 勾选 → 粘贴 token（可 Test）→ Save，5 步、一个弹窗。

### 3.2 Agent 的 Web Tool 行与 Server Tools 页

Agent 的 Web Tool 只有一个入口：点 Plugins 行里的 Web Tool chip（或面板里的 Web Tool 行）
直接打开一个弹窗，里面是开关 + 同一组行（不带勾选列），一个 Save 先写来源 / key、再写开关。
不再有单独的 Off/On 下拉和齿轮按钮（以前要先找到齿轮才能配置，容易只开开关、没配
可用来源）。

- 打开开关时，若有工具的来源还缺 key（或来源无效），弹窗里立即列出缺什么，并提示无需 key 的
  来源（Search → DuckDuckGo，Fetch → Jina Reader）；补齐前 Save 不可点。关闭开关不需要来源。
- chip 一眼看出状态：关 = `Web Tool: Off`；开 = `Web Tool: DuckDuckGo / Jina Reader`（已存
  的来源）；开但来源缺 key = 黄色 `Web Tool: Needs key`。

Server Tools 页只剩 Advisor。下面 PR #2885 的截图是旧的 Off/On + 齿轮版本。

![Agent 的 Web Tool 行](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/after-8-agent-toggle.png)

![Agent 行就地打开来源与 token](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/after-9-agent-setup.png)

![Server Tools 页不再列出 Web Tool](https://raw.githubusercontent.com/tingly-dev/tingly-box/pr-assets/pr2885/after-12-server-tools.png)

### 3.3 代理

网页工具的请求从 tingly-box 所在机器发出（`mcp-builtin` stdio 子进程调 DeepSeek / Serper /
Keenable / Jina），模型只处理结果。所以机器本身连不上后端时（例如所在网络访问不到这些站点），
工具调用会失败；这时需要给它一个代理。代理和来源、key 一样全局一份，放在 Web Tool 行下面：

```
Proxy  [ None | Quick proxy | Custom ]                         Test connection
       [http://alice:***@proxy.lan:7890     ] [localhost, .corp.example ]
       ✓ Reached https://example.com/ via http://alice:***@proxy.lan:7890 in 318 ms (HTTP 200)
```

- **None**（默认）：行为和以前一样，直连；服务器进程环境里的 `HTTP_PROXY` / `HTTPS_PROXY` /
  `NO_PROXY` 仍然生效。
- **Quick proxy**：跟随 System 设置里的常用代理（`http_transport.global_proxy_url`，界面叫
  Quick Proxy / 常用代理，沿用这个词）。界面显示它的具体地址（密码为 `***`）。不复制到 Web Tool
  的配置里：启动子进程时由 runtime 注入，改了常用代理，下一次调用就换新的。常用代理没设时提示，
  调用返回“没有设置常用代理”的错误，**不回退直连**。
- **Custom**：`http://`、`https://`、`socks5://`、`socks5h://`，可带 `user:pass@`；不能有路径。
  Quick proxy 和 Custom 都可以填 no-proxy 列表（`NO_PROXY` 语法，逗号分隔）；与 `NO_PROXY` 一样，
  localhost / 回环地址总是直连。
- **Test connection**：用（可未保存的）选择、和工具相同的 transport 去取 `https://example.com/`，
  任何 HTTP 响应都算代理通了，显示状态码、耗时和经由的代理。工具行的 Test 也带上未保存的代理。
- **凭据**：已存的代理地址只以 `***` 密码返回；原样（或只改主机/端口）发回时保留原密码。
  `GET /mcp/config` 中带密码的 `WEB_PROXY_URL` 换成 `__set__`；错误信息里的密码替换成 `***`。
  正在输入的地址是明文显示的（和其他代理 URL 输入框一致），保存后只显示 `***`。

Claude Code 线程（Projects）自己的 WebFetch 也在本机抓取，但它们继承的是 tingly-box 进程的
`HTTP(S)_PROXY` 环境变量（沙箱也保留这些变量），**不**使用这里的设置：这个代理只管 Web Tool。

## 4. 后端

### 4.1 运行时（`internal/mcp/runtime`）

- `serverWebtoolEligible`：rule 选中且后端就绪才提供；不再读 `server-webtools` 的 `enabled`
  和工具 policy。没选（含 `none`）就不注入、不执行；没有 rule 的调用（`POST /mcp/tools/call`）
  被拒绝。
- `HasBuiltinServerTools` 不再计入网页工具（只 Advisor）。一次请求是否进入 Server Tool 流程
  （加入工具定义、由网关执行调用）由 `ProtocolHandler.serverToolsActive` 按 rule 的选择（或已就绪的 Advisor）决定；`none`
  不进入。MCP 已不存在任何功能开关，代码沿用 MCP 模块的命名只是实现细节。
- `IsBuiltinServerToolAvailable` = 已配置（直连 `/v1/tools/*` 的门槛）。
- `typ.WebToolNone`（`none`，只能单独出现）：改动只在 `ValidateWebTool`。

### 4.2 Web Tool 设置 API（`/api/v1/webtool/*`，`internal/server/module/mcp/webtool_setup.go`）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/webtool/setup` | 每个工具的 `backend` / `backends` / `state`，每个 key 的 `set` / `hint`；不返回 key |
| PUT | `/api/v1/webtool/setup` | `{backends, keys}`：缺省不变，key 为 `""` 删除；key trim 后不得含空白、≤ 512 |
| POST | `/api/v1/webtool/test` | `{tool, backend?, key?, proxy?}`：用候选配置调用一次，不保存；错误里出现的 key 替换为 `***` |
| POST | `/api/v1/webtool/proxy/test` | `{proxy?}`：经候选代理取一个已知 URL，不保存；返回 `url` / `via`（脱敏）/ `status_code` / `error` |

- setup 的 `proxy` 是 `{mode, url?, no_proxy?, global_url?}`（URL 密码为 `***`）；PUT 的 `proxy`
  字段缺省不变，`url` / `no_proxy` 为 `""` 清除。
- 代理存在 `server-webtools` 的 env：`WEB_PROXY_MODE`（none | global | custom）、`WEB_PROXY_URL`、
  `WEB_NO_PROXY`；`WEB_GLOBAL_PROXY_URL` 只在 global 模式下由 runtime 启动子进程时注入
  （`Runtime.SetWebToolGlobalProxy`，属于连接键，所以常用代理变了会重启子进程），从不存储。
  选择与 transport 在 `internal/webtools/webproxy`：所有后端（含 `/v1/tools/*` 直连接口的
  DeepSeek）共用；选了代理但不可用时报错，不悄悄直连。

- `state` 由 `webtools.KeyState` 计算：DeepSeek 无 token 是 `needs_key`（注入仍用
  `webtools.Ready`，不挡；调用时返回可读错误）。`GET /mcp/catalog` 的展示用 `ready` 同样改为
  两者都满足。
- hint = 前 3 + `…` + 后 4；key 短于 12 字符或是 `${VAR}` 引用时不给。
- 写入走 `UpdateMCPRuntimeConfig`，之后照常 `configChanged → Reconcile`。

### 4.3 脱敏

- `GET /mcp/config` 及所有 `MCPRuntimeConfigResponse` 把 `server-webtools` 的
  `DEEPSEEK_API_KEY` / `SERPER_API_KEY` 换成 `__set__`（`${VAR}` 引用原样保留）。
- `PATCH /mcp/sources/server-webtools`、`PUT /mcp/config` 收到 `__set__` 时保留原值（原来没有
  就丢弃）。rule 上没有 secret，rule 导出、Probe overlay 不受影响。

### 4.4 Jina Reader 的可选 key

Jina Reader 不带 key 也能用（匿名，按 IP 限流，官网写 20 RPM）；带 key（`Authorization: Bearer`）后按 key
限流（免费 key 500 RPM）。所以 `JINA_API_KEY` 是**可选** key（`webtools.KeyOptional`）：没有 key 时状态
仍是 Ready，key 输入框可填、占位写“Jina API key (optional)”；存法、脱敏、hint、Test 用候选 key 与其他
key 相同。匿名调用遇到 429 时错误里提示“加 Jina API key 可提高限额”。

### 4.5 DuckDuckGo 搜索（`internal/webtools/duckduckgo`）

免 key、只做 Search、只在显式选择时生效（`WEB_SEARCH_BACKEND=duckduckgo`），与 Keenable 一样。

- **为什么抓 HTML**：DuckDuckGo 没有完整网页搜索 API，`api.duckduckgo.com` 只返回 Instant Answer。
  免 key 的做法只能是解析无 JS 页面。选 `html.duckduckgo.com/html/`（POST `q`、`kl=wt-wt`）而非
  `lite.duckduckgo.com`：前者结果块带稳定的 `result` / `result__a` / `result__snippet` class，后者是按
  位置排的表格行。安全搜索用 DuckDuckGo 默认（moderate）；地区固定为全部地区——只有在界面上给出入口
  才值得做成可选，目前没有。
- **反爬**：HTTP 202/403/429 或页面含 `challenge-form` / `anomaly-modal`（“bots use DuckDuckGo too”）
  直接返回可读错误（建议稍后再试、换网络或换来源），**不重试**（重试只会让该 IP 信誉更差）。只有 5xx 和网络
  错误重试一次；单次超时 15s，整个调用受调用方 ctx 约束，Test 不会卡住。2026-12-07 实测：同一台机器上
  curl 拿到 202 挑战页，Go 客户端（浏览器 UA）拿到正常结果——挑战与客户端指纹和 IP 都有关，无法保证。
- **解析**：`golang.org/x/net/html` 遍历，只认上述几个 class。跳过广告（`result--ad`、`/y.js` 链接）和非
  http(s) 链接；`//duckduckgo.com/l/?uddg=<目标>` 解包一次（`Query().Get` 已解码，再解码会破坏目标里的
  `%xx`）。目前线上直接给目标 URL，`uddg` 解包为兼容保留。既没有结果也没有 `no-results` 提示的页面报
  “markup 可能变了”，而不是假装“无结果”。fixture：`testdata/results_live.html`、`no_results.html`、
  `anti_bot.html` 是真实响应，`results_wrapped.html` 是手写（uddg、广告、不安全链接）。
- `count`（≤10）截断结果；`allowed_domains` / `blocked_domains` 转成 `site:` / `-site:`。
- **代理**：后端有 `Transport` 字段（nil = 默认，即进程环境代理），与 PR #3025 给其他后端加的字段同形；
  #3025 合入后在 `webtools.Resolve` 里给它赋上 `webproxy.Transport(env)` 即可。
- 真实冒烟：`TB_LIVE_DUCKDUCKGO=1 go test -run TestLiveSearch ./internal/webtools/duckduckgo/`（默认跳过；
  遇到挑战页记为 skip）。

## 5. 验证

- Go：rule 选择是唯一入口（没选 / `none` / 子集，source 关着也能用，开着也不会多给）；
  直连接口只看配置；setup API（不回显 key、三态 key、非法输入 400、`${VAR}`、Test 不保存、
  错误脱敏）；config 脱敏与 `__set__` 回写；端到端（真实 stdio 子进程 + fixture 后端）与
  harness `webtools` 段。
- 前端：行状态、跟随 Agent / 仅此 rule / `none`、共用 token、一次 Save 的顺序与失败、
  Server Tools 页不列 Web Tool、Agent 行就地设置。
- 变异检查：关键分支逐个改坏，测试全部报错。

## 5.1 Anthropic 原生 web_search 的客户端可见性

Claude Code 的 “Did N searches”（2.1.259 实测，读其二进制）不看 `usage`：它的 WebSearch 工具另发一次
子请求（只带原生 `web_search_20250305`），再数响应 content 里 `server_tool_use` /
`web_search_tool_result` 块的个数，`searchCount = max(两者数量)`；`web_search_requests` 只用于它自己的
费用统计。`web_search_tool_result` 的 content 不是数组时记为 `Web search error: <error_code>`。
所以补发这两种块是关键，usage 计数是顺带。

- **rule 选了 Web Search 且就绪**：tb 替换原生定义并本地执行；Tool Round Stage
  （`protocol/stage/toolround/websearch.go`）把每次执行补成上述块和计数，流式、非流式都补。
  后端失败只让这一次调用失败：补发 `web_search_tool_result_error`（`unavailable`），模型收到后端
  的错误文本照常继续，请求仍是 200；失败的调用不计入 `web_search_requests`。
- **没选 / 没就绪，上游是 OpenAI 系**：原生工具无法转换，原先被静默丢掉后返回 200（显示 0 次）。
  现在对每个服务不了的原生 web 工具，给模型一个同名占位函数工具，其余工具和能服务的那个原样保留。
  模型没调用就不报错；调用了只让这一次调用失败：客户端收到 `server_tool_use` 加
  `web_search_tool_result_error`（fetch 为 `web_fetch_tool_error`，`error_code: unavailable`），
  模型收到写明 “from tingly-box, not the upstream” 的错误结果；来源另写入服务端 warn 日志和
  `X-Tingly-Error-Source` 响应头（流式时头已发出，只有日志）。失败调用不计入
  `web_search_requests`。
- **上游是 Anthropic 协议**：原样透传，上游的错误原样返回。
- 补出的 `encrypted_content` 为空、`page_age` 为 null；`web_search_tool_result` 的标题/URL 由
  结果文本解析而来。

## 6. 以后

- 按 rule / team 分账号：具名 key + rule 引用 key 名，rule 上仍只存引用。
- Advisor 是否也收进 rule flag。
- `none` 不在 registry 的 Options 里，Probe 的 flag overlay 不接受它。
- 所有 MCP source env 的脱敏、MCP runtime 配置的静态加密。

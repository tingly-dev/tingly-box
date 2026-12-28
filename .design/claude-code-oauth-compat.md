# Claude Code OAuth compatibility — wire identity and version profiles

> Status: implemented compatibility profiles; remaining limits are in §B7.
> Scope: Claude OAuth upstream requests, independent of `@cc` subprocess sessions.
> Session lifecycle: [`agentboot-runtime.md`](https://github.com/tingly-dev/agentboot/blob/main/.design/agentboot-runtime.md).
> The B-prefixed section numbers are retained for existing references.

> 受众：维护 Claude OAuth 链路（`internal/client/claude_client.go` 及其周边）的后端贡献者，以及下一次
> Anthropic 抬高 Claude Code 最低版本时负责升版的人。
>
> 本部分记录 tingly-box 如何把发往 Claude OAuth provider 的请求重签为官方 Claude Code CLI 的样子：模拟了哪些
> wire 元素、官方客户端怎么生成它们、我们对齐到什么程度、哪些地方有意不对齐。结论全部来自官方 npm 包的逆向和
> 真实二进制的抓包，可复现（§B2）。
>
> flag 有三个取值：空值 **Default**（解析为最新版本，当前即 2.1.347）、原生 profile **2.1.347**、**2.1.86**（Legacy 模拟，需显式选择）。先看 §B0；升版看 §B6。

---

## B0. 概览

Anthropic 按 `User-Agent` 里的 claude-cli 版本做门控，低于要求的版本直接拒绝：

```
400 {"type":"error","error":{"type":"invalid_request_error",
 "message":"Claude Code 2.1.258 does not support this model; version 2.1.280 or newer is required. ...",
 "details":{"error_code":"claude_code_version_too_old"}}}
```

只改版本号不够：同期的 SDK 版本、beta 列表、billing header、metadata 都变了，"新 UA + 旧的其他一切"本身就是
指纹异常。所以原生 profile 逐项对齐真实客户端。

### B0.1 启用方式：`claude_code_version` rule flag，默认最新版本

| 值 | 行为 |
|---|---|
| `""`（Default） | 跟随 `typ.ClaudeCodeVersionLatest`，当前解析为 `2.1.347`。存量配置里没写这个字段的规则自动走这一档，无需迁移 |
| `2.1.347` | 原生客户端 profile（§B3；2.1.258→2.1.280 见 §B8，→2.1.328 见 §B9，→2.1.347 见 §B10）。存量配置里写着 `2.1.280` 的规则按未知值走 Default，即最新 |
| `2.1.86`（Legacy） | 与 flag 出现之前**逐字节相同**的 2.1.86 模拟：`claude_round_tripper.go` 的常量、静态 beta 串、随机 `cch`、按字节的 fingerprint、`\u003c` 转义都原样保留 |

- 定义在 `typ.RuleFlags.ClaudeCodeVersion`（registry：`claude_code_version`，enum，`request_anthropic` 分类）；
  也可在 scenario 级设置（`ScenarioFlags.ClaudeCodeVersion`，rule 值优先）。
- **只作用于 Claude OAuth provider**：同一规则经负载均衡或 failover 落到其它 provider 时，flag 解析会清掉该值
  （其它客户端没有 cch 中间件）。未知值按 Default（最新版本）处理，不会出现半套 profile。
- 解析点唯一：`ResolveRuleFlagsWithScenario` 在 scenario 继承与 probe overlay 之后，对 Claude OAuth provider 调
  `typ.ResolveClaudeCodeVersion` 把配置值落成具体版本（`2.1.86` 或原生版本），下游只看到具体值，`""` 只表示"不适用"。
  没经过规则解析的旁路（模型列表、light probe、vision proxy、advisor 等直接用 client pool 的调用）上下文里没有 flag，
  仍按 Legacy 头发出。
- 覆盖 `/v1/messages` 与 `/v1/messages/count_tokens`；Legacy 的 count_tokens 仍用不带 flag 的 context，行为不变。
- provider 级 probe 的合成规则与普通规则一样按 Default 解析为最新 profile，并补 Claude Code preamble（见 `.design/probe.md`）。
- 数据流：`ResolveRuleFlagsWithScenario` 合并 → `RulePreVendorTransforms` 挂 `ClaudeCodeVersionTransform`，把版本写进
  chain `Extra` → `ops.ApplyAnthropic*MetadataTransform` 按 `ClaudeCodeVersionFromExtra` 分派到
  `applyNativeClaudeCodeIdentity*`（Legacy 路径一行未动）→ `NewClaudeClient` 按 `claudeCodeNativeVersion(ctx)` 叠加
  `claude_version.go` 的 header / beta / cch 覆盖层。
- **只保留 Legacy + 最新版本**：被拒的旧版本没有保留价值，升版时原地升级原生 profile，不做版本间门控（§B6）。
- 与 flag 无关的唯一改动：`transform/vendor.go::isClaudeCodeOAuth`（原 `isClaudeCodeBackend`）。Claude OAuth issuer 挂在非
  `api.anthropic.com` host 上时也做 identity 注入，此前这种配置会因缺 metadata 在 `Guard` 里 panic。
  identity 注入只认 Claude Code OAuth：`api.anthropic.com` / `claude.ai` 上的其他凭证（如 API key）只做
  `reconcileAnthropic{V1,Beta}Thinking`，不注入 billing header 和 metadata。

### B0.2 状态总表

✅ = 已实现并有测试；↩ = 不合成，只在入站已带时校验后保留；— = 依赖代理侧看不到的信息，无法对齐。

| 类别 | 项 | Legacy（2.1.86） | 2.1.347（默认） | 备注 |
|---|---|---|---|---|
| client header | `User-Agent` | `claude-cli/2.1.86 (external, cli)` | ✅ `claude-cli/2.1.347 (external, cli)` | |
| client header | `X-Stainless-Package/Runtime-Version` | `0.74.0` / `v24.3.0` | ✅ `0.128.0` / `v26.12.1` | 原生 Bun 二进制伪装的 Node 版本（Bun 1.4.4） |
| client header | `X-Stainless-OS/Arch` | Go 的 `linux`/`amd64` | ✅ SDK 映射名 `Linux`/`x64`、`MacOS`/`arm64` | |
| client header | `x-stainless-helper-method` | 发 `stream` | ✅ 不发 | CLI 不用 `.stream()` helper |
| client header | `x-app` | 一律 `cli` | ✅ `cli`；入站为 `cli-bg`（后台会话）时回放 | |
| client header | 子 agent 头 `x-claude-code-agent-id` / `-parent-agent-id` | 丢弃 | ✅ 透传 | |
| client header | `x-claude-code-request-class` / `-agent-type` | 不发 | ✅ class 默认 `main`，两者入站回放 | 直连专属 |
| client header | `x-claude-1p-request-class` / `x-client-request-id` / `x-claude-code-prompt-id` | 不发 | ✅ 1p class 默认 `main`（入站回放）；request id 每次调用新 uuid；prompt id 只回放 | 2.1.328 新增，直连专属（§B9.3） |
| beta | `anthropic-beta` | 固定串（含已废弃的 `token-efficient-tools`），可能两行 | ✅ 单值，逐请求合成：model 基线 + body 派生 + 入站白名单回放，按官方 push 顺序（2.1.328 顺序变了，§B9.2） | §B3.2、§B9.2 |
| beta | `structured-outputs` 灰度分支（`tengu_tool_pear`） | — | — | 改为按 body `format` 派生 |
| beta | count_tokens | Legacy 串 | ✅ 四项子集 | 与 CLI 相同，不含 context-1m |
| billing header | `cc_version` 与 fingerprint | 2.1.86，按字节取字符 | ✅ 2.1.347（`say hi` → `.c1c`）；跳过 `<system-reminder>`；按 UTF-16 码元取字符 | §B3.3.2 |
| billing header | `cc_entrypoint` | `cli` | ✅ `cli` | |
| billing header | `cch` | 每请求随机 5 hex | ✅ 请求体 xxHash64（Zig 变体），只替换 billing header 里的占位符 | 2.1.280 的 6 组、2.1.328 的 5 组、2.1.347 的 2 组抓包都逐字节复现；§B3.3.4、§B9.5 |
| billing header | 入站 `cc_workload` / `cc_is_subagent` | 整块覆盖 | ✅ 校验后保留 | |
| billing header | `cc_prev_req` / `cc_prompt_id` / `cc_turn_origin` | 丢弃 | ↩ | 合成需跨请求状态（§B7）；2.1.328 新增的 `cc_prompt_index` / `cc_turn_index` / `cc_prev_msg` / `cc_prev_*_index` 同样只透传 |
| body | JSON 转义还原为 JS 形态（`\u003c` → `<`） | Go 转义 | ✅ | 也是 cch 预像必需 |
| metadata | `device_id` / `account_uuid` 改写、`session_id` 保留 | ✅ | ✅ | 2.1.347 起另带 `cc_entrypoint`（§B10） |
| metadata | `parent_session_id` | 丢弃 | ✅ 透传 | |
| metadata | `ti` / `tk` | — | — | remote 专属，本地 CLI 不发 |
| preamble | 三句身份句 | ✅ | ✅ | 未变 |
| clean header | 非 Claude OAuth provider 上剥离 billing header / 隐写标记 | ✅ | ✅ | 未改 |
| 其他 | 隐写 normalizer | 保留 | 保留 | bundle 中无对应代码（§B3.6） |

---

## B1. 我们在模拟什么（wire 元素清单）

Claude OAuth 链路（`ClientPool.GetAnthropicClient` → `NewClaudeClient`）的每个
请求由下面几层拼出来。术语对应用户口中的四类内容：

| 用户术语 | 具体内容 | 产生位置 |
|---|---|---|
| **client header** | `User-Agent`、`x-app`、`X-Claude-Code-Session-Id`、`X-Stainless-*`、`anthropic-beta`、`anthropic-version`、`anthropic-dangerous-direct-browser-access`、`accept`、子 agent 头 | `internal/client/claude_client.go`（`applyClaudeCodeHeaders`，Legacy）+ `claude_version.go`（原生覆盖层）、`claude_betas.go` |
| **system header** | `system[0]` 的 `x-anthropic-billing-header: ...` 文本块；`system[1]` 的身份 preamble | `internal/protocol/ops/request_anthropic_model.go`（`ApplyAnthropic*MetadataTransform`）、`claude_code_billing_header.go` |
| **meta data** | `metadata.user_id` 的 JSON 串 | Legacy：`internal/protocol/metaid`；原生：`claude_code_billing_header.go::buildNativeMetadataUserID` |
| **clean header** | 转发到**非** Claude OAuth provider 时剥掉 billing header / 隐写标记 / preamble | `internal/protocolserver/servertransform/transform_clean_header.go`；flag 解析见 `rule_flags.go`（Claude OAuth provider 上自动关闭） |

---

## B2. 分析方法（可复现）

### B2.1 获取官方包

```bash
curl -sS https://registry.npmjs.org/@anthropic-ai/claude-code | jq '.["dist-tags"]'
V=2.1.347   # 取 latest
curl -sSL https://registry.npmjs.org/@anthropic-ai/claude-code/-/claude-code-$V.tgz | tar xz
```

**打包形态在 2.1.251 前后变了**：

- `≤ 2.1.2xx`（含 2.1.86）：`package/cli.js` 是 12 MB 的 bundle，可直接用 node 跑，也可直接 grep。
- `≥ 2.1.251`：主包只剩 `install.cjs` / `cli-wrapper.cjs` / `bin/claude.exe`，真正的 CLI 是
  平台原生 Bun 二进制，来自 `optionalDependencies`：`@anthropic-ai/claude-code-{darwin-arm64,darwin-x64,linux-x64,linux-arm64,linux-x64-musl,linux-arm64-musl,win32-x64,win32-arm64}`。
  ```bash
  curl -sSL https://registry.npmjs.org/@anthropic-ai/claude-code-linux-x64/-/claude-code-linux-x64-$V.tgz | tar xz
  ./package/claude --version
  ```
  这也解释了 `X-Stainless-Runtime-Version` 的变化：不再是用户机器的 node，而是 Bun 伪装的 Node 版本（Bun 1.4.1 → `v26.3.0`）。

### B2.2 从原生二进制里取 JS 源

Bun 单文件可执行把 bundle **明文**嵌在 ELF 里（`/$bunfs/root/*.js`），没有 bytecode 编译。
二进制里 `claude-cli/` 出现两次：第一次是 JSC 字符串表的碎片，第二次落在完整源码区。
向两侧扫"连续可打印字节区"即可切出 30 多 MB 的 bundle，之后的分析方法与 `cli.js` 完全一样：

```python
data = open('claude','rb').read()
i = data.find(b'claude-cli/', data.find(b'claude-cli/') + 1)   # 第二次出现
def txt(b): return b in (9,10,13) or 32 <= b < 127 or b >= 128
lo = hi = i; n = 0
while lo > 0 and n <= 2: n = n + 1 if not txt(data[lo-1]) else 0; lo -= 1
n = 0
while hi < len(data) and n <= 2: n = n + 1 if not txt(data[hi]) else 0; hi += 1
open('cli.js','wb').write(data[lo:hi])
```

### B2.3 静态分析：怎么定位关键函数

bundle 是 minified 的，符号名每版都变，靠字面量锚定：

| 要找的东西 | 锚定字符串 | 形态（2.1.258 时的符号名，每版会变） |
|---|---|---|
| SDK client 创建 / 默认头 | `"x-app":` | `async function jF({apiKey,maxRetries,model,...}){... G={"x-app":St()?"cli-bg":"cli","User-Agent":rI(),[TFe]:Q(), ...}` |
| User-Agent | `claude-cli/` | `` `claude-cli/${VERSION} (external, ${CLAUDE_CODE_ENTRYPOINT??"cli"}${agent-sdk}${client-app}${workload})` `` |
| billing header 渲染 | `x-anthropic-billing-header: cc_version` | `function r4t(fp, agentContext, prevReqId, promptId, opts)` |
| fingerprint | `59cf53e54c78` | `Nct(text, version)`：`[4,7,20].map(i=>text[i]||"0")`，`sha256(salt+chars+version).slice(0,3)` |
| beta 注册表 | `"interleaved-thinking-2025-05-14"` | `Ee(name, header)` 冻结对象；`XZ` 为全量注册表 |
| beta 组成 | `DISABLE_INTERLEAVED_THINKING` | `function Jne(model)`（allModelBetas）；`rEt` 追加 per-query flag |
| metadata.user_id | `account_uuid:` 附近的 `session_id:` | `function XH({agentContext})` |
| SDK 版本 | `X-Stainless-Package-Version` 引用的变量 | `var se="0.112.1"` |
| OS/Arch 映射 | `"MacOS"` | SDK 的 `xs(platform)` / `Ss(arch)` |
| system preamble | `"You are Claude Code` | 三个变体：CLI / Agent SDK 内的 CLI / 纯 Agent SDK |

### B2.4 动态抓包（最可信的证据）

> 现在可直接用 `tb vmodel --capture <dir>` 代替下面手写的 `fake_api.py`：记录每条连接的原始字节（header 大小写/顺序、body 逐字节），用法见 `vmodel/README.md` 的 “Capturing what a real client sends” 与 `.design/vmodel-capture.md`。`env -i` / 隔离 HOME / 假 token 的要求不变。

把 `ANTHROPIC_BASE_URL` 指到本地假 API，让**真实二进制**自己发请求，落盘头和 body：

```python
# fake_api.py  <port> <outdir>  —— 对 POST /v1/messages 回一段最小 SSE，其余 404
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
import json, sys, os
class H(BaseHTTPRequestHandler):
    protocol_version = 'HTTP/1.1'
    def do_POST(self):
        n = int(self.headers.get('Content-Length') or 0); body = self.rfile.read(n)
        json.dump({'path': self.path, 'headers': dict(self.headers), 'body': json.loads(body)},
                  open(os.path.join(sys.argv[2], 'req.json'), 'w'), indent=1)
        evs = [('message_start', {'type':'message_start','message':{'id':'msg_01','type':'message','role':'assistant',
                 'model':'x','content':[],'stop_reason':None,'usage':{'input_tokens':1,'output_tokens':1}}}),
               ('content_block_start', {'type':'content_block_start','index':0,'content_block':{'type':'text','text':''}}),
               ('content_block_delta', {'type':'content_block_delta','index':0,'delta':{'type':'text_delta','text':'hi'}}),
               ('content_block_stop', {'type':'content_block_stop','index':0}),
               ('message_delta', {'type':'message_delta','delta':{'stop_reason':'end_turn'},'usage':{'output_tokens':1}}),
               ('message_stop', {'type':'message_stop'})]
        data = ''.join(f'event: {e}\ndata: {json.dumps(d)}\n\n' for e, d in evs).encode()
        self.send_response(200); self.send_header('Content-Type','text/event-stream')
        self.send_header('Content-Length', str(len(data))); self.end_headers(); self.wfile.write(data)
ThreadingHTTPServer(('127.0.0.1', int(sys.argv[1])), H).serve_forever()
```

```bash
mkdir -p h && echo '{"hasCompletedOnboarding":true}' > h/.claude.json
env -i PATH=$PATH TERM=xterm HOME=$PWD/h \
    CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1 DISABLE_TELEMETRY=1 DISABLE_ERROR_REPORTING=1 \
    ANTHROPIC_BASE_URL=http://127.0.0.1:18091 \
    CLAUDE_CODE_OAUTH_TOKEN=sk-ant-oat01-fake \          # 或 ANTHROPIC_API_KEY=sk-ant-api03-fake
    ./claude -p "say hi" --model claude-sonnet-4-6 < /dev/null
```

抓包时的坑（都踩过）：

- **必须 `env -i`**。宿主环境里若有 `CLAUDE_CODE_ENTRYPOINT=remote`、`CLAUDE_CODE_OAUTH_TOKEN`、
  `CLAUDE_CODE_CONTAINER_ID` 等，二进制会原样带上（UA 变成 `(external, remote)`，还会用宿主的真 token）。
- `-p` 模式的 entrypoint 是 `sdk-cli`，system prompt 也是 Agent SDK 变体；交互式终端才是 `cli`。
  交互式与 `-p` 在 beta 上只差一个 `redact-thinking-2026-02-12`（`-p` 不发）。
- `CLAUDE_CODE_DISABLE_NONESSENTIAL_TRAFFIC=1` 会跳过 GrowthBook 拉取，所有 `tengu_*` 灰度 gate 走默认值
  （例如 `structured-outputs` 的 `tengu_tool_pear` 默认 false）。线上用户拿到的 gate 值不可知。
- 假 API 若不给 `request-id` 响应头也没关系，但真实服务会给，客户端会把它作为下一请求的 `cc_prev_req`（仅直连时）。
- 加 `_CLAUDE_CODE_ASSUME_FIRST_PARTY_BASE_URL=1` 才能看到直连专属字段（`cch`、`cc_prompt_id`、`cc_prev_req`）。
  **原生层会改写 body**：要研究这类字段必须跑原生二进制而不是 node + cli.js，并保存原始字节（`.raw`）。

---

## B3. 逆向结论：官方客户端怎么生成这些字段

> 抓包和符号名来自 2.1.258（与 2.1.86 对比），结论由 2.1.280 / 2.1.328 / 2.1.347 沿用；差异见 §B8（→2.1.280）、§B9（→2.1.328）、§B10（→2.1.347）。

### B3.1 Client headers（抓包，`-p` 模式，OAuth token）

```
# 2.1.86 (node cli.js)                          # 2.1.258 (native binary)
User-Agent: claude-cli/2.1.86 (external, sdk-cli)   claude-cli/2.1.258 (external, sdk-cli)
x-app: cli                                          cli
X-Claude-Code-Session-Id: <uuid>                    <uuid>
X-Stainless-Lang: js                                js
X-Stainless-Package-Version: 0.74.0                 0.112.1
X-Stainless-OS: Linux                               Linux
X-Stainless-Arch: x64                               x64
X-Stainless-Runtime: node                           node
X-Stainless-Runtime-Version: v20.20.2 (宿主 node)    v26.3.0 (Bun 1.4.1)
X-Stainless-Retry-Count: 0                          0
X-Stainless-Timeout: 600                            600
anthropic-version: 2023-06-01                       2023-06-01
anthropic-dangerous-direct-browser-access: true     true
Accept: application/json                            application/json
Authorization: Bearer sk-ant-oat01-…                （同）
anthropic-beta: …见 3.2                             …见 3.2
POST /v1/messages?beta=true                         同
```

要点：

- **没有 `x-stainless-helper-method`**。CLI 直接 `beta.messages.create({stream:true})`，不走 `.stream()` helper；
  该头只在 SDK 的 tool-runner 路径出现。旧实现固定发 `stream` 是错的，已移除。
- `X-Stainless-OS/Arch` 是 SDK 对 `process.platform/arch` 的映射（`darwin→MacOS`、`win32→Windows`、`linux→Linux`；
  `x64/arm64/x32/arm`）。旧实现直接发 Go 的 `runtime.GOOS/GOARCH`（`darwin`/`amd64`），真实客户端从不会这样。
- `x-app` 在后台会话（`CLAUDE_CODE_SESSION_KIND=bg`）时是 `cli-bg`；原生 profile 在入站为 `cli-bg` 时回放，否则发 `cli`。
- 2.1.258 新增可选头：`x-claude-code-agent-id`、`x-claude-code-parent-agent-id`（子 agent 上下文）、
  `x-claude-remote-container-id`、`x-claude-remote-session-id`（CCR）、`x-client-app`（Agent SDK 宿主）、
  `x-anthropic-additional-protection`。我们只透传前两个（真实子 agent 请求经过 tingly 时会带）。
- Header 值经过 `C4t` 校验（拒绝非法 header value）；agent id 用 `SAn` 做百分号编码（`%` 及非可打印 ASCII）。
  `client.sanitizeClaudeHeaderValue` 复刻了它。

### B3.2 `anthropic-beta`

#### B3.2.1 官方逻辑（2.1.258，去混淆后的伪代码）

```js
// allModelBetas(model) —— 每个请求都会带的"基线"
betas = []
if (!model.includes("haiku"))                       betas.push("claude-code-20250219")
if (isClaudeAiOAuth())                              betas.push("oauth-2025-04-20")
if (/\[1m\]/i.test(model) && !DISABLE_1M_CONTEXT)   betas.push("context-1m-2025-08-07")
if (!DISABLE_INTERLEAVED_THINKING && supportsInterleaved(model))
                                                    betas.push("interleaved-thinking-2025-05-14")
if (firstParty && supportsInterleaved(model) && isInteractive && !showThinkingSummaries)
                                                    betas.push("redact-thinking-2026-02-12")
if (supportsInterleaved(model) && !DISABLE_EXPERIMENTAL_BETAS && provider=="firstParty")
                                                    betas.push("thinking-token-count-2026-05-13")
if (!model.includes("claude-3-") && !DISABLE_EXPERIMENTAL_BETAS)
                                                    betas.push("context-management-2025-06-27")
if (growthbook("tengu_tool_pear") && supportsStructured(model))
                                                    betas.push("structured-outputs-2025-12-15")   // 灰度
if (provider=="vertex"||"foundry")                  betas.push("web-search-2025-03-05")
if (firstParty)                                     betas.push("prompt-caching-scope-2026-01-05")
if (supportsMidConversationSystem(model))           betas.push("mid-conversation-system-2026-04-07")
betas.push(...ANTHROPIC_BETAS.split(","))

// per-query (rEt)
if (perTurnEffort(model))                           betas.push("per-turn-control-2026-07-01")
if (growthbook("tengu_mossy_lantern") && midConvToolChange(model))
                                                    betas.push("mid-conversation-tool-changes-2026-07-01")

// 主查询循环里按调用顺序追加
effort 存在              → "effort-2025-11-24"
task_budget 存在         → "task-budgets-2026-03-13"
output_config.format     → "structured-outputs-2025-12-15"
thinking.display=updates → "thinking-display-updates-2026-08-18"
fast mode                → "fast-mode-2026-02-01"        (body: speed:"fast")
auto mode                → "afk-mode-2026-01-31"
cache ttl 1h             → "extended-cache-ttl-2025-04-11"
context hint             → "context-hint-2026-04-09"
evict-on-complete        → "prompt-caching-evict-2026-05-12"
cache diagnosis          → "cache-diagnosis-2026-04-07"
tool search 工具在列     → "advanced-tool-use-2025-11-20"（Bedrock/Vertex 为 "tool-search-tool-2025-10-19"）
```

model 能力判断（`Ve()` 归一化后：小写、去 `[1m]`、去 `-YYYYMMDD` 快照日期）：

| 判断 | 为假的模型 |
|---|---|
| `supportsInterleaved` | `claude-haiku-4-5`、`claude-3-*` |
| `supportsContextManagement` | `claude-3-*` |
| `supportsMidConversationSystem` | `claude-3-*`、opus 4.0/4.1/4.5/4.6/4.7、sonnet 4.0/4.5/4.6、haiku 4.5；其余（sonnet-5 / opus-5 / mythos / fable …）为真 |

count_tokens 只保留 `{claude-code, interleaved-thinking, context-management, oauth}`。

#### B3.2.2 抓包实例

```
2.1.86  OAuth sonnet-4-6 -p : claude-code-20250219,oauth-2025-04-20,interleaved-thinking-2025-05-14,context-management-2025-06-27,prompt-caching-scope-2026-01-05,effort-2025-11-24
2.1.258 OAuth sonnet-4-6 -p : claude-code-20250219,oauth-2025-04-20,interleaved-thinking-2025-05-14,thinking-token-count-2026-05-13,context-management-2025-06-27,prompt-caching-scope-2026-01-05,effort-2025-11-24,extended-cache-ttl-2025-04-11
2.1.258 API-key sonnet-4-6 -p: claude-code-20250219,interleaved-thinking-2025-05-14,thinking-token-count-2026-05-13,context-management-2025-06-27,prompt-caching-scope-2026-01-05,effort-2025-11-24
```

（2.1.258 OAuth 多出 `extended-cache-ttl`：订阅用户的 system 块 `cache_control` 带 `ttl:"1h"`。）

#### B3.2.3 旧实现的问题

旧的固定串 `claude-code-20250219,oauth-2025-04-20,interleaved-thinking-2025-05-14,context-management-2025-06-27,prompt-caching-scope-2026-01-05,structured-outputs-2025-12-15,fast-mode-2026-02-01,redact-thinking-2026-02-12,token-efficient-tools-2026-03-28`：

- `token-efficient-tools-2026-03-28` 在 2.1.86 里已经是空串常量（`g54=""`），2.1.258 注册表里根本没有这个 flag；
- `fast-mode` / `structured-outputs` 无条件发送，而官方只在开了 fast mode / 带 `format` 时发；
- 缺 `thinking-token-count-2026-05-13`（2.1.258 基线）；
- 对 haiku 也发 `claude-code-20250219`；
- 顺序与官方 push 顺序不一致（`redact-thinking` 应紧跟 `interleaved-thinking`）。

#### B3.2.4 现在的做法（`internal/client/claude_betas.go`）

三层合成，按官方 push 顺序（`claudeCodeBetaEmissionOrder`）输出成**单个** header 值：

1. **基线**：按上表用 outbound model 判断，persona 固定为交互式终端（含 `redact-thinking`）；
   `oauth` 仅在 provider 凭证是 `sk-ant-oat…` 时加；`context-1m` 来自 `context_1m` rule flag
   （`applyContextOneM` 已把入站 header 里的 1M 转成 flag）。
2. **请求体派生**：`output_config.effort` → effort；`output_config.format` / `output_format` → structured-outputs；
   `output_config.task_budget` → task-budgets；`thinking.display=="updates"` → thinking-display-updates；
   `speed=="fast"` → fast-mode；任一 `cache_control.ttl=="1h"`（system / tools / messages）→ extended-cache-ttl；
   tools 含 `tool_search_tool_*`、`defer_loading` 或名为 `ToolSearch` 的工具 → advanced-tool-use（v1 与 beta 路径都派生）；
   thinking 为 adaptive / enabled → thinking-binding-controls；body 带 `diagnostics` → cache-diagnosis。
3. **入站回放（白名单）**：真实 Claude Code 客户端自己协商出的、无法从 body 反推的 flag
   （per-turn-control、mid-conversation-tool-changes、afk-mode、context-hint、prompt-caching-evict、cache-diagnosis …）
   从入站 `anthropic-beta` 头回放；白名单之外的一律丢弃（`message-batches`、`pdfs`、`managed-agents` 等
   SDK flag 真实 CLI 从不发）。入站 header 由 `protocolserver.applyClaudeCodeClientHints` 挂进 context（`typ.ClaudeCodeClientHints`）。

`ClaudeClient` 的 `MessagesNew*/BetaMessagesNew*` 直接调 SDK 而不再经过 `AnthropicClient` 包装：
包装层的 `withContext1MBeta` 会用 `WithHeaderAdd` 再追加一次 `context-1m`，导致 Go 发出两行同名 header。
`req.Betas` 在 Guard 里清空，理由相同。

### B3.3 Billing header（system header）

#### B3.3.1 格式

```
2.1.86 : x-anthropic-billing-header: cc_version=2.1.86.d9e; cc_entrypoint=sdk-cli; cch=00000;
2.1.258: x-anthropic-billing-header: cc_version=2.1.258.8ee; cc_entrypoint=sdk-cli;
```

2.1.258 渲染函数 `r4t(fp, agentContext, prevReqId, promptId, opts)`，字段顺序固定：

| 字段 | 条件（2.1.258） | 说明 |
|---|---|---|
| `cc_version=<VERSION>.<fp>` | 总是 | fp 见 3.3.2 |
| `cc_entrypoint=<ep>` | 总是 | `CLAUDE_CODE_ENTRYPOINT ?? "unknown"`；交互式 = `cli`，`-p`/SDK = `sdk-cli`，CCR = `remote` |
| `cch=<5 hex>` | `provider=="firstParty" && baseURL 是 api.anthropic.com`（或 `_CLAUDE_CODE_ASSUME_FIRST_PARTY_BASE_URL`），或 vertex | JS 层写的是占位符 `00000`，**原生层在发送前改写为请求体哈希**（§B3.3.4）；2.1.86 无条件发 |
| `cc_workload=<w>` | 有 AsyncLocalStorage workload（如 `cron`） | 不受 base URL 影响 |
| `cc_is_subagent=true` | agentContext 非主会话 | 不受 base URL 影响 |
| `cc_prev_req=<req_…>` | 直连 && 上一响应的 `request-id` 匹配 `^req_[A-Za-z0-9_-]{1,36}$` | 2.1.86 没有 |
| `cc_prompt_id=<uuid>` | 直连 && 当前 user turn 的 UUID | 2.1.86 没有 |

`CLAUDE_CODE_ATTRIBUTION_HEADER=0` 可整体关闭（非直连时）。

系统块布局（抓包）：`system[0]` = billing header（无 `cache_control`），`system[1]` = 身份 preamble，
`system[2]` = 主 prompt；后两者带 `cache_control:{type:"ephemeral"[,ttl:"1h"]}`（OAuth 订阅为 1h）。

#### B3.3.2 fingerprint

算法两版相同：`sha256("59cf53e54c78" + text[4] + text[7] + text[20] + VERSION).hex[:3]`（越界位用 `"0"`）。
**输入文本变了**：取"第一条非 meta 的 user 消息"的第一个 text block。

- 2.1.86 抓包：`cc_version=2.1.86.d9e`，只有用 `<system-reminder>\nThe following skills…`（首条 user 消息的第一个块）才能复现 → reminder 当时是同一条消息的一部分。
- 2.1.258 抓包：`cc_version=2.1.258.8ee`，只有用 `say hi` 才能复现；同一 wire 消息里排在前面的 4 个 `<system-reminder>` 块都对不上 → reminder 在 2.1.258 内部是独立的 meta 消息，发送时才折叠进同一条 user 消息。

因此原生路径用 `ops.extractFirstUserPromptText`：跳过以 `<system-reminder>` 开头的 text block，全是 reminder 的 user 消息整体跳过，
首条 user 消息没有任何 text（纯图片）时返回 `""`（与官方一致）。Legacy 的 `extractFirstUserMessageText` 不变。

取字符的方式也要对齐：官方是 JS 的 `text[i]`，按 **UTF-16 码元**下标，哈希输入按 UTF-8 编码（孤立的代理项按 Node 的做法编成
U+FFFD）。原生路径用 `computeFingerprintJS` 复刻；Legacy 的 `computeFingerprint` 按字节取，只在 ASCII 上两者一致。
测试向量直接在 Node 里跑 CLI 原函数得到（`TestComputeFingerprintJS_MatchesCLI`）。

#### B3.3.3 我们的实现（`ops.BuildClaudeCodeBillingHeader`）

- 始终输出 `cc_version=<pinned>.<fp>; cc_entrypoint=cli; cch=00000;`——这里的 `00000` 是**占位符**，与官方 JS 层一致；真正的值由 client 层中间件在最终字节上计算并原地替换（§B3.3.4）。旧实现的随机 5 hex 与任何官方版本都对不上。
- 入站若已有 billing header，**原地重建**（保持 `system[0]` 位置），并按官方顺序保留通过校验的
  `cc_workload / cc_is_subagent / cc_prev_req / cc_prompt_id / cc_turn_origin`；校验正则与官方一致，其余键一律丢弃。
- 不合成 `cc_prev_req` / `cc_prompt_id`（见 §B5）。

#### B3.3.4 `cch`：原生层的请求体哈希

JS bundle 里 `cch` 只有一处字面量 `" cch=00000;"`，这只是 JS 层的占位符：原生（Bun/Zig）层在发送前把它改写成请求体哈希。
只看 bundle、或者用 node 跑 `cli.js`、或者走代理（该字段被门控省略）都看不到真值。**判断任何"占位符"都必须让原生二进制
真的把字段发出来再看**：加 `_CLAUDE_CODE_ASSUME_FIRST_PARTY_BASE_URL=1` 强制直连后，发出的是 `cch=4f05e` / `01571` / `d4767`，随 body 变化。

算法（三组抓包逐字节复现，含中文/emoji 与 API-key 路径；外部报告与此一致）：

```text
preimage = 最终 wire JSON（cch 仍为占位 00000），仅做两处修改：
           顶层 "model" 值置为 ""；删除顶层 "max_tokens" 成员
cch      = xxHash64(preimage, seed = 0x4D659218E32A3268) & 0xFFFFF   → 5 位小写 hex
```

- seed 是二进制里唯一一处该 64 位常量（LE，偏移 `0x30341cc`）；据外部报告 2.1.138 起未变，2.1.37–2.1.137 为 `0x6E52736AC806831E`，2.1.172 起 preimage 才加入 model/max_tokens 修改。
- **不是标准 xxHash64**：Bun/Zig 的实现 `PRIME64_4 = 0x85EBCA77C2B2AE63`（标准为 `0x85EBCA6B3B7B36EF`）。二进制里 Zig 常量出现 13 次、标准常量 0 次；用标准库算出的值全部不匹配。
- 与 fingerprint 无关的另一处证据：JS 里 `Bun.hash()` 只用于诊断，不参与 cch。

tingly 的实现（`internal/client/claude_cch.go`）复刻官方分层：ops 照常写占位符，`ClaudeClient` 在 SDK 中间件（发送前最后一站）里：

1. 把 Go 编码器特有的转义还原成 JS `JSON.stringify` 形态（`\u003c \u003e \u0026 \u2028 \u2029` → 原字符）。
   这一步本身也是修复：此前所有 `<system-reminder>` 都以 `\u003csystem-reminder\u003e` 上行，JS 客户端绝不会这样。
2. 扫描顶层成员做 model/max_tokens 修改得到 preimage（不建 parse tree，仅字节扫描）。
3. 计算 Zig 变体 xxHash64，把占位符原地替换（等长，Content-Length 不变）。只在顶层 `system` 的 billing header 块里
   定位占位符：SDK 把 `messages` 序列化在 `system` 前面，对话内容里恰好出现的 `cch=00000;` 不能被改写。

因为哈希的是我们自己即将发送的字节，SDK 的 key 顺序与 JS 不同不影响正确性；服务端若按收到的字节重算，结果一致。
验证：`TestRewriteClaudeCodeCCH_LiveCaptures`（设 `TINGLY_CC_CAPTURE_DIR` 指向抓包目录时对真实 body 逐字节回放）、
`TestXXHash64Zig_Vectors`（Python 参考实现向量，其标准模式复现 `xxh64("")=ef46db3751d8e999`）。

### B3.4 `metadata.user_id`

2.1.258 `XH({agentContext})`：

```js
{ ...CLAUDE_CODE_EXTRA_METADATA,             // 可选，超长时被裁掉
  device_id: <64 hex 设备指纹>,
  account_uuid: <claude.ai 账号 uuid 或 "">,
  session_id: <uuid>,
  ...parent ? {parent_session_id: parent} : {},   // 子 agent
  ...tk ? {tk} : {} }                              // 仅 CLAUDE_CODE_REMOTE
→ metadata.user_id = JSON.stringify(obj)
```

抓包：`{"device_id":"676852d4…","account_uuid":"","session_id":"bf97f200-…"}`（无账号时 `account_uuid` 为空串，键仍在）。
与旧实现的 `MetadataUserID{device_id,account_uuid,session_id}` 一致；新增 `parent_session_id`（`omitempty`）透传。`tk` 不建模。

### B3.5 System prompt preamble

三个身份句不变（`nke` 集合）：

```
You are Claude Code, Anthropic's official CLI for Claude.
You are Claude Code, Anthropic's official CLI for Claude, running within the Claude Agent SDK.
You are a Claude agent, built on Anthropic's Claude Agent SDK.
```

`client.ClaudeCodeSystemHeader` / `smartrouting.claudeCodeMainPreamble` / `clean_header` 的 preamble 列表都还匹配。
`-p` 模式发的是第三句（这也是抓包里看到 Agent SDK 句子的原因），交互式发第一句。

### B3.6 地理位置隐写

`transform_clean_header.go` 描述的 `Today’s`（U+2019/U+02BC/U+2018）与 `2026/09/02` 标记：
对 2.1.86 `cli.js` 和 2.1.258 全部 32 MB bundle（以及整个 215 MB ELF）搜 `Asia/Shanghai` / `Urumqi` 均为 0 命中；
`TZ=Asia/Shanghai` 抓包中 `Today's date is 2026-09-02.` 为普通 ASCII 撇号与连字符。
结论：该代码在这两个版本里不存在（可能更早被移除或本就来自其他构建）。normalizer 零成本，保留。

### B3.7 其他观察（未改代码，供后续参考）

- `thinking` 现在带 `display`（`-p` 为 `omitted`，交互式可 `summarized`，`updates` 对应 `thinking-display-updates` beta）；Go SDK 已有该字段，透传无损。
- `context_management.edits=[{type:"clear_thinking_20251015",keep:"all"}]` 两版都发；`ClaudeClient.GuardBeta` 在强制关 thinking 时剥掉它的逻辑仍然必要。
- `output_config.effort` 默认值：2.1.86 `medium`，2.1.258 `high`。
- 内置工具集变化很大（2.1.258 多了 `TaskCreate/TaskList/…`、`Workflow`、`ScheduleWakeup`、`SendMessage`、`ListAgents`、`ReportFindings`、`RemoteTrigger` 等）。
  `oauthToolRenameMap` 只负责把第三方客户端的小写名映射回 TitleCase，未受影响。
- CLAUDE_CODE_EXTRA_BODY / `anthropic_beta` body 字段仅 Bedrock 路径使用。

---

## B4. 代码映射与验证

### B4.1 代码映射

| wire 元素 | 生成 / 处理位置 | 关键符号 |
|---|---|---|
| 版本与开关 | `internal/typ/type.go`、`flag_registry.go`；`protocolserver/rule_flags.go`（scenario 继承、只作用于 Claude OAuth、默认值解析、`ClaudeCodeVersionTransform` 挂载） | `typ.ClaudeCodeVersion2_1_280`、`ClaudeCodeVersionLatest`、`ResolveClaudeCodeVersion`、`ClaudeCodeVersionEnabled` |
| UA / stainless / 固定头 | Legacy：`internal/client/claude_round_tripper.go` + `claude_client.go::applyClaudeCodeHeaders`（未改）；原生覆盖层：`claude_version.go::applyNativeClaudeCodeHeaders` | `nativeClaudeCLIUserAgent`、`nativeStainless*`、`stainlessOSName/ArchName` |
| `anthropic-beta` | `internal/client/claude_betas.go` | `composeClaudeCodeBetas`、`claudeCodeBetaEmissionOrder`、`claudeCodeClientReplayableBetas`、`v1/betaClaudeBetaSignals` |
| 逐请求头与 cch 中间件 | `claude_version.go::nativeRequestOptions`（Guard / GuardBeta 在 `c.native` 时追加） | `sanitizeClaudeHeaderValue`、`claudeHintHeaderValueRe`、`claudeCodeCCHMiddleware` |
| `cch` | `internal/client/claude_cch.go` | `xxhash64Zig`、`canonicalizeJSONEscapes`、`claudeCodeCCHPreimage`、`claudeCodeCCHIndex` |
| count_tokens | `protocolserver/anthropic_count_tokens.go`（解析 flag，只在原生时传带 flag 的 context）；`claude_version.go::nativeCountTokensClient` | `filterClaudeCodeCountTokensBetas` |
| 入站 hint 采集 | `protocolserver/rule_flags.go::applyClaudeCodeClientHints` | `typ.ClaudeCodeClientHints` |
| billing header 与 metadata | `internal/protocol/ops/claude_code_billing_header.go`；`request_anthropic_model.go::ApplyAnthropic{V1,Beta}MetadataTransform` 开头分派（Legacy 原样）；调用方 `transform/vendor.go::isClaudeCodeOAuth` | `applyNativeClaudeCodeIdentity{V1,Beta}`、`BuildClaudeCodeBillingHeader`、`billingHeaderPreservedFields`、`computeFingerprintJS`、`extractFirstUserPromptText`、`buildNativeMetadataUserID` |
| probe | `internal/probe/e2e_probe.go`（`targetIsClaudeCode` → preamble）；版本默认值的解析在 `rule_flags.go` | 见 `.design/probe.md` |
| clean header | `protocolserver/servertransform/transform_clean_header.go`（未改） | — |

`typ.DefaultUserAgents` 里的 2.1.86 字面量只是 `custom_user_agent` 的快选建议，与本 flag 无关，未改。

### B4.2 验证

- **单元与 wire 测试**：`internal/client/claude_betas_test.go`（beta 抓包原文、httptest 断言发出的头）、`claude_cch_test.go`
  （Python 参考实现向量、占位符定位）、`internal/protocol/ops/claude_code_billing_header_test.go`（fingerprint `31f`、
  Node 算出的非 ASCII 向量、Legacy 回归）、`protocolserver/rule_flags_test.go`（provider 范围、默认解析为最新）、
  `claude_code_hints_test.go`、`transform/vendor_claude_relay_test.go`。
  Legacy 护栏：`TestClaudeClient_LegacyProfileUnchanged`、`TestApplyAnthropicBetaMetadataTransform_LegacyUnchanged`。
- **网关端到端**：`internal/protocoltest/flags.go` 的 `claude_code_version` case（`go test ./internal/protocoltest/ -run
  TestRuleFlags/claude_code_version`，或 `harness matrix --mode=flags`）让同一请求分别以 Legacy、2.1.347 与未设置（Default）走完真实网关，
  逐项断言上游收到的 UA、beta、子 agent 头、`x-app`、billing header、metadata，以及 count_tokens。升版后先跑它。
- **抓包回放**：设 `TINGLY_CC_CAPTURE_DIR=<抓包目录>` 后，`TestRewriteClaudeCodeCCH_LiveCaptures` 对真实 body 逐字节重算 `cch`。
- **真实上游**：唯一能证明服务端接受 `cch` 和指纹的方式。harness 的 real-provider 模式支持 Claude Code OAuth entry
  （`providers.yaml` 用 `oauth_token` 代替 `apikey`），签成 `ClaudeCodeVersionLatest`，并像登录一样先用 token 取真实账号 uuid：

  ```bash
  export CLAUDE_CODE_OAUTH_TOKEN=$(claude setup-token)   # 或复制 tingly-box 里 Claude Code OAuth provider 的 access_token
  go run ./cli/harness init-config --output providers.yaml
  go run ./cli/harness replay claude --upstream real --providers providers.yaml   # 三个 fixture，200 即通过
  go run ./cli/harness agent  claude --providers providers.yaml                   # 由真实 claude CLI 发请求
  ```

  `TestSetupRealOAuthAgent_ClaudeCode` 是它的封闭版：虚拟上游充当 Anthropic，断言 Bearer 认证、UA、request-class、
  billing header 与 `cch`、preamble、account uuid。live 跑绿时被接受的就是这一形态。

---

## B5. 决策与取舍

1. **persona 固定为"交互式终端、直连 api.anthropic.com"**。UA `(external, cli)`、`cc_entrypoint=cli`、基线含
   `redact-thinking`、默认 request-class `main` 都按这个 persona 取值，不跟随入站客户端的 entrypoint（入站可能是 `-p`、
   Agent SDK、CCR，甚至不是 Claude Code）。一个自洽的 persona 优于把入站的碎片拼起来。
2. **`cch` 按官方算法计算**（§B3.3.4）。随机值不匹配任何官方版本；哈希的是我们自己即将发送的字节，所以 Go 与 JS 的 key
   顺序不同不影响正确性。
3. **不合成 `cc_prev_req` / `cc_prompt_id` / `cc_turn_origin`**，只透传入站已有的。合成需要跨请求状态，且服务端语义
   （缓存亲和、限流）未知，猜错的代价大于缺省（§B7）。
4. **beta 合成而非透传**：入站 header 不可信，但真实 Claude Code 协商的请求级 flag 只有它知道，所以是"基线合成 + body 派生 +
   白名单回放"。`structured-outputs` 官方受 GrowthBook 灰度，我们按 body 是否带 `format` 决定。
5. **入站 UA 不透传**（延续 `.design/user-agent.md` 的"特种链"结论）：pinned UA 是决定性的。
6. **stainless OS/Arch 按 SDK 映射、移除 `x-stainless-helper-method`**：两者都是真实客户端从不这样发的旧偏差。
7. **fingerprint 按我们声称的版本重算**：客户端自己算的值从不上行，所以老客户端经过网关也会得到与当前 profile 一致的 fp。
8. **只保留 Legacy + 最新版本**：旧版本一旦被拒就没有用处，保留只会带来版本间门控的复杂度。

---

## B6. 升版 checklist

1. 看 registry 的 `dist-tags.latest`，下载主包和 `claude-code-linux-x64`（§B2.1），`./claude --version` 确认。
2. 用 §B2.2 的脚本切出 bundle，按 §B2.3 的锚点逐项核对：
   - SDK 版本常量 → `nativeStainlessPackageVersion`；抓包看 `X-Stainless-Runtime-Version` → `nativeStainlessRuntimeVersion`；
   - beta 注册表：新增或删除的 flag → `claude_betas.go` 常量、`claudeCodeBetaEmissionOrder`、回放白名单；
   - allModelBetas 与主循环的 `.push(` 顺序 → `composeClaudeCodeBetas`；
   - billing header 渲染函数的字段与门控 → `BuildClaudeCodeBillingHeader`、`billingHeaderPreservedFields`；
   - salt `59cf53e54c78` 与 `[4,7,20]` → `computeFingerprintJS`；
   - 二进制里的 seed `0x4D659218E32A3268`（LE）；强制直连抓 ≥3 个 body，跑
     `TINGLY_CC_CAPTURE_DIR=<dir> go test ./internal/client/ -run LiveCaptures`；
   - `account_uuid:` / `session_id:` 对象字面量 → `nativeMetadataUserID`；
   - `"You are Claude Code` 三句 → preamble 常量；`"x-app":` 处的默认头 → 是否有新头要回放；
   - 强制直连时 body 的顶层 key 与 tools 名单 → body 派生的 beta 信号。
3. 按 §B2.4 抓包（API key / OAuth × 代理 / 强制直连，`env -i`），把 `anthropic-beta` 原文和 `cc_version` 写进测试
   （`TestComposeClaudeCodeBetas_*Capture`、`TestComputeCCVersionFor_MatchesLiveCapture`；`-p` 比交互式少一个 `redact-thinking`）。
4. 原地升级：把 `ClaudeCodeVersion2_1_280` 常量与 registry 选项改成新版本（`ClaudeCodeVersionLatest` 随之指向它），
   不做版本间门控。已存储旧版本号的规则会被判为未知、按 Default 解析为新的最新版本，无需迁移。
5. 跑 `go test ./internal/client/ ./internal/protocol/... ./internal/protocolserver/ ./internal/protocoltest/`，`task codegen`
   刷新 openapi 和前端类型；用 §B4.2 的真实上游命令验证一次。
6. 更新本部分的 §B0 与 §B8（新版本相对上一版的差异表）。

---

## B7. 未做与风险

| 项 | 官方行为 | 我们的行为 | 原因 / 补法 |
|---|---|---|---|
| `cc_prev_req` / `cc_prompt_id` 合成 | 直连时带 `cc_prompt_id`（当前人类 prompt 的 UUID），第二个请求起带 `cc_prev_req`（上一响应的 `request-id`） | 入站没有就省略，即官方"经代理"的形态 | `cc_prev_req` 需按 session 记上一响应的 `request-id`；`cc_prompt_id` 可由最后一条人类消息确定性派生。语义未验证，等观察到收益再做 |
| `cc_turn_origin` 合成 | 直连专属：交互式为 `human`，`-p` 为 `sdk` | 只透传 | 与 `cc_prompt_id` 同层，将来一并合成 |
| `structured-outputs` 灰度分支 | `tengu_tool_pear` 开启且模型支持时进基线 | 仅 body 带 `format` 时加，另接受入站回放 | 灰度值按用户下发，代理侧看不到 |
| 灰度 / env 门控的 beta（`timing`、`inline-tools`、`mid-conversation-tool-changes`、`thinking-resumption`、`message-threads`、`dangerous-tool-use`、`mid-conversation-system-clear-at`） | 由 env、GrowthBook 或服务端分类器决定 | 只回放入站已带的 | 代理侧看不到门控条件 |
| `x-claude-code-agent-type` 默认值 | 仅子 agent 请求发 agent 名 | 只回放 | agent 名只有客户端知道 |

风险：

- **`cch` 的服务端校验方式未验证**。我们哈希自己发出的字节并已做 JS 形态归一化；若服务端重算前还做 key 重排等归一化，
  Go 与 JS 的 key 顺序差异会导致不匹配。上线前用 §B4.2 的真实上游命令跑一次；OAuth 流量出现异常时优先怀疑这里。
- **thinking 默认值**：`Guard` 在 thinking 未指定时强制 `disabled`（adaptive-only 模型除外）；交互式客户端会显式给
  `adaptive` + `display`，通常不会触发。
- 抓包用的假服务与脚本没有入库（§B2.4 已内联，足以复现）。

---

## B8. 2.1.258 → 2.1.280 的差异

触发：`Claude Code 2.1.258 does not support this model; version 2.1.280 or newer is required`（2026-09-22）。按 §B2 重跑：
下载 `claude-code-linux-x64-2.1.280`，切出约 38 MB 的 bundle，`-p` 抓包 4 组（OAuth / API key × 代理 / 强制直连）。

| 项目 | 2.1.258 | 2.1.280 | 处理 |
|---|---|---|---|
| `User-Agent` | `claude-cli/2.1.258 (…)` | `claude-cli/2.1.280 (…)` | `nativeClaudeCLIUserAgent(version)` |
| SDK / runtime / OS-Arch / helper-method / `x-app` | — | **全部不变**（SDK `0.112.1`、Bun `v26.3.0`） | 无 |
| beta 注册表 | 34 项 | 42 项：新增 `thinking-resumption-2026-07-17`、`timing-2026-09-09`、`inline-tools-2026-09-15`、`dangerous-tool-use-2026-09-03`、`thinking-binding-controls-2026-08-01`、`message-threads-2026-08-12`、`mid-conversation-system-clear-at-2026-08-21`、`advisor-tool`… | 新 flag 进入回放白名单 |
| beta 基线（`Cw` 表） | 同 | **同**：haiku 无 `claude-code`、claude-3 无 thinking 类、`mid-conversation-system` 规则不变（新增 opus-4-8 例外） | 无 |
| 代理模式抓包的 beta 串 | `claude-code,oauth,interleaved,thinking-token-count,context-management,prompt-caching-scope,effort,extended-cache-ttl` | **逐字符相同** | — |
| 直连模式抓包的 beta 串 | （258 未抓） | `…prompt-caching-scope,advanced-tool-use,effort,thinking-binding-controls,extended-cache-ttl,cache-diagnosis` | 三项都是**身体派生**：tools 含 `ToolSearch`/`defer_loading` → `advanced-tool-use`；thinking adaptive/enabled → `thinking-binding-controls`；body 含 `diagnostics` → `cache-diagnosis`。顺序：tool-search 在 effort 之前 |
| billing header | `…cc_prev_req; cc_prompt_id` | 末尾新增 **`cc_turn_origin=<[a-z][a-z_]{0,31}>`**（直连专属；值来自 `t3r`：`human` / `sdk` / `scheduled` / `task_notification` / `peer` / `auto_continuation` / `host_synthetic` / `system` / `unknown`，或 host 指定） | 透传入站、正则校验；不合成（与 `cc_prompt_id` 同理） |
| fingerprint | 同 | 同（`say hi` → `2.1.280.31f`） | 版本参数化 |
| `cch` | xxHash64(seed `0x4D659218E32A3268`) | **同**：seed 唯一一处不变、Zig `PRIME64_4` 17 处、三组直连抓包逐字节复现 | 无 |
| `metadata.user_id` | 同 | 同（`ti`/`tk` 仍是 remote 专属） | 无 |
| 默认头 | — | 新增 **`x-claude-code-request-class`**（`Js(querySource)`：`main` / `subagent` / `auxiliary`，或 `compaction` / `workflow`）与 **`x-claude-code-agent-type`**（仅 `agent:*` 来源：内置 agent 名 / `custom` / `teammate`）。门控 `S5t()`：env `CLAUDE_CODE_GATEWAY_HINT_HEADERS`，否则**直连即发**（`Ba()`），代理走灰度 `tengu_splendid_sutton`（默认 false） | 直连 persona：默认 `x-claude-code-request-class: main`；入站带这两个头时校验后回放（`^[a-z][a-z0-9_-]{0,63}$`） |
| `x-app` | `cli` / `cli-bg` | 同 | 入站 `cli-bg` 回放 |
| preamble 三句 | 同 | 同 | 无 |
| `-p` 请求体 | — | 新增顶层 `diagnostics:{previous_message_id:null}`（直连时） | 透传，作为 `cache-diagnosis` 的信号 |

---

## B9. 2.1.280 → 2.1.328 的差异（TEP #2684 第 1 步）

完整分析与原始证据：`.research/claude-code/2.1.328.md`（静态读 bundle + 真实二进制 `-p` 抓包 6 组：代理/强制直连 × OAuth/API key，另有 haiku-4-5 与 opus-4-8[1m]）。
抓包方法同 §B2.4；二进制执行会被沙箱分类器拦截，需用户明确同意后才能重试。**未覆盖**：交互式（TTY，`cc_entrypoint=cli`）、多请求会话（`cc_prev_req`）、count_tokens、子 agent / compaction 请求。

### B9.1 没变的（不需要动代码）

preamble 三句、fingerprint salt 与 `[4,7,20]`、`metadata.user_id` 形状、`cch` 种子与 Zig `PRIME64_4` 与预像规则、认证头形态、`x-app`、`anthropic-version`。
`cch`：把 5 个 2.1.328 直连请求体交给 `TestRewriteClaudeCodeCCH_LiveCaptures`，逐字节复现。fingerprint：`say hi` → `2.1.328.593`（Node 与 Python 独立算过，与抓包一致）。

### B9.2 变了的（已实现）

| 项 | 2.1.280 | 2.1.328 | 实现 |
|---|---|---|---|
| UA / SDK / runtime | `claude-cli/2.1.280` / `0.112.1` / `v26.3.0` | `claude-cli/2.1.328` / **`0.128.0`** / **`v26.12.1`**（Bun 1.4.4） | `typ.ClaudeCodeVersion2_1_347`（§B9 当时为 `…2_1_328`）、`nativeStainless*` |
| `thinking-token-count` | 基线里，紧跟 `interleaved-thinking` | **不在基线**：按请求在 `tool-provenance` 之后、`advanced-tool-use` 之前 push | `claudeCodeBetaEmissionOrder` |
| `tool-provenance-2026-10-26` | 无 | OAuth 订阅 + 直连时每次都发（API key 不发） | 基线（`OAuth` 时加） |
| `mid-conversation-system-2026-04-07` | 基线 header | 注册为"无 header"，**不再发送** | 删除常量与判断 |
| `advanced-tool-use` | 代理 `-p` 不发 | `-p` 也发（工具集里有 `ToolSearch`） | 沿用 body 派生（`ToolSearch` / `defer_loading`） |
| haiku-4-5 | 无 interleaved / thinking-token-count；无 `claude-code` | 有 interleaved 与 thinking-token-count；`claude-code-20250219` 在 agentic 查询时追加到 `prompt-caching-scope` 之后；无 `effort`；`thinking:{enabled,budget_tokens}` | `claudeModelSupportsInterleavedThinking` 只排除 claude-3；haiku 的 `claude-code` 仅当入站 `anthropic-beta` 自带它时加，顺序用 `claudeCodeBetaOrderFor` |
| 原生 1M 模型（opus-4-7/4-8/5/5-5、sonnet-5/5-5、haiku-5-5、fable-5*、mythos-5*） | `[1m]` → `context-1m` | **不发 `context-1m`**，线上 model 不带 `[1m]` | `claudeNative1MModels`；入站回放也跳过 |
| 直连专属头 | `x-claude-code-request-class`、`-agent-type` | 另有 `x-claude-1p-request-class`（默认 `main`）、`x-claude-code-prompt-id`（= `cc_prompt_id`）、`x-client-request-id`（每次新 uuid） | 前者默认 `main`/入站回放，prompt id 只回放，request id 每次生成 |
| billing header 键 | `cc_workload … cc_turn_origin` | 另有 `cc_prompt_index` / `cc_turn_index`、`cc_prev_msg`、`cc_prev_prompt_index` / `cc_prev_turn_index`（直连）；`cc_gateway` / `cc_project(_src)` / `cc_dispatch_entrypoint` 描述入站自身路由 | 前几项加入透传白名单；后三项**有意不透传** |

### B9.3 beta 实际顺序（非 haiku，抓包）

`claude-code, oauth, [context-1m], interleaved, [redact-thinking], context-management, prompt-caching-scope, [per-turn-control, timing, mid-conversation-tool-changes, inline-tools], tool-provenance, thinking-token-count, advanced-tool-use, effort, thinking-binding-controls, extended-cache-ttl, cache-diagnosis`。
`redact-thinking` 仅交互式（`-p` 不发，persona 是交互式所以发）。抓包原文与对应测试：`claude_betas_test.go` 的 `DirectCapture` / `DirectAPIKeyCapture` / `DirectHaikuCapture` / `DirectNative1MCapture`。

### B9.4 观察到但有意不做

- `cache_control.scope:"global"`（静态 system 块，需 `prompt-caching-scope`）：真实直连客户端会加；我们不替入站客户端改 cache 语义，保持透传。
- `x-claude-code-sandy-plover: []`（每个直连请求都有，用途未知）：不发，等有拒绝信号再看。
- `cc_prompt_id` / `cc_turn_origin` / `cc_prompt_index` / `cc_turn_index` 仍不合成（§B5.3）。

### B9.5 验证

`go test ./internal/client/ ./internal/typ/ ./internal/protocol/... ./internal/protocolserver/ ./internal/protocoltest/`；`TINGLY_CC_CAPTURE_DIR=<req*.raw 目录> go test ./internal/client/ -run LiveCaptures`。
worktree 里 `libs/*` 子模块为空时，用 out-of-tree `GOWORK`（`replace` 指向主仓库的 `libs/`）构建。
注意：`internal/protocol` 的 `TestAnthropicNonStreamRequest` 依赖本机 `localhost:12580` 服务，与本改动无关。

### B9.6 透传审计（TEP #2684 G2）

SDK 的 `BetaMessageNewParams` 是固定字段表；而 `anthropic-beta` 走白名单回放。两边各管各的，就会出现"beta 发了、字段丢了"或反过来的半转发。
Anthropic 自己的 gateway protocol 要求网关把未知 body 字段和 beta 原样透传。探针测试（`TestClaudeClient_PassThrough*`）测出的现状与处理：

> G1（2026-12-16）：fork 分支 `tingly-dev-v2.18.1` 撤掉了 v2.18.0 里"解码保留所有未声明顶层 key"的 apijson 补丁，未知成员回到 v1 的"解码即丢"（见 `.research/20261109-anthropic-sdk-v2-migration.md`）。代理唯一需要的例外是采样参数：v2 把它们从 typed params 删了，`protocol` 在请求解码点用 `RestoreSamplingExtras` 从同一份 bytes 补回 `temperature`/`top_p`/`top_k`。因此下表的 Claude Code 成员在解码后**不再以 extras 形态存在**：native 链路按配对 beta 从 `BodyExtras` 回放，发送层再做一次 typed 门控作为防御；`tags` 在任何上游都不会出现；`safeguards` 跟随其 beta。下表的"之前"是 v1 时期的状态。

| 成员 | 配对 beta | 之前 | 现在（G1） |
|---|---|---|---|
| `resumption`、`program_use_case_id`、顶层 `thread` | `resumption-2026-10-08`、`program-use-case-ids-2026-09-17`、`message-threads-2026-08-12` | 字段被丢（`message-threads` beta 已回放 → 半转发） | 解码即丢；native 入站有、**且配对 beta 在最终 header 里**才从 raw body 回放 |
| 顶层 `cache_control.evict_on_complete` / `.scope` | `prompt-caching-evict-2026-05-12` / `prompt-caching-scope-2026-01-05` | 被丢 | 同上，只补 SDK 类型缺的成员（`ttl`、`type` 仍走类型字段） |
| `fallback_credit_token`、`fallbacks` | `fallback-credit-2026-06-01`、`server-side-fallback-2026-06-01/-07-01` | 字段由类型保留，beta 不在白名单 → 字段无 beta | typed 字段，发送层按配对 beta 清零；无 beta 不发 |
| `thinking.display:"highlights"`、`thinking.block_binding`、`output_config.task_budget`、`diagnostics` | — | 类型已保留 | 回归测试锁定 |
| `tags` | `request-tags-2026-08-21` | 丢 | 解码即丢，**任何上游都不出现** |
| `safeguards`（2.1.358：`[{"type":"dangerous_tool_use","classifier_context":{...}}]`，旧版 `[{"type":"auto_mode"}]`） | `dangerous-tool-use-2026-09-03` | 丢 | 按配对 beta 回放，同上；通用 api_key 链路只对 Anthropic 官方 host 转发该 beta（`officialAnthropicBetas`），三方上游 beta 与字段一起丢。入站值不论上游是否收到都可经 `ClaudeCodeClientHints.Safeguards()` 读取 |

新增可回放 beta：`resumption`、`program-use-case-ids`、`advisor-tool`、`cache-keepalive`、`fallback-credit`、`server-side-fallback`（两个）、`mcp-servers`、`files-api`（后两个对应我们登录申请的 `user:mcp_servers` / `user:file_upload` scope）。
有意**不回放**：`claude-code-side-query`、`auto-mode-classifier`、`web-search-results-only`、`environments`、`ccr-byoc`、`user-profiles`、`request-tags`、所有 `x-cc-internal-*`（语义不明或只属于 CCR / gateway 登录）。未在线上观察到的 beta，位置按 bundle 的 push 顺序估计。

实现（G1）：
- **采样恢复**：`protocol.RestoreSamplingExtras(params, raw)` 从解码用的 bytes 取回 `temperature`/`top_p`/`top_k`，在四个请求解码点调用：`AnthropicMessagesRequest.UnmarshalJSON`、`AnthropicBetaMessagesRequest.UnmarshalJSON`（入站 + failover clone）、`ConvertAnthropicV1ToBetaRequestWithError`、`ConvertAnthropicBetaToV1Request`。新增的直接 decode 点必须显式调用它，否则 classic wire 会丢采样参数。
- **Claude Code 成员**：`typ.ExtractClaudeCodeBodyExtras` 在 `/v1/messages` 解码处从原始 body 取出 5 个成员（`resumption`、`program_use_case_id`、`thread`、`cache_control`、`safeguards`），经 `ClaudeCodeClientHints.BodyExtras` 带到客户端发送层。native 的 `GuardBeta` 用 `composeClaudeCodeBetas` 得到最终 header，`applyClaudeCodeBodyExtras` 只回放配对 beta 在 header 里的成员。
- **共享发送层**：`AnthropicClient` 的 `MessagesNew(Streaming)`、`BetaMessagesNew(Streaming)`、`MessagesCountTokens`、`BetaMessagesCountTokens` 在发出前调用同一套门控，按"本次请求最终会带的 beta"判定：客户端固定头（`pinnedBetas`，legacy Claude 的静态 `anthropicBeta`，含 `prompt-caching-scope` 等）+ 本次 `Betas`（含 context-1m）+ **传输层将转发的 beta**。native profile 的 `GuardBeta` 用自己组合出的 header；native count_tokens 也走同一门控。
- **typed 成员**：v2 的 `thread`（`{type:create}`/`{type:continue}`）、`fallback_credit_token`、`fallbacks` 不经 extras，`gateClaudeCodeTypedFields` 在无配对 beta 时清零（`fallbacks` 接受 `server-side-fallback-2026-06-01` 或 `-07-01`）。
- **传输层 beta hook**：`typ.WithForwardedAnthropicBetas` / `GetForwardedAnthropicBetas` 让门控看到 `RoundTrip` 阶段才会写进 header 的 beta。生产者是 `AnthropicClient.withForwardedBetas`（#3201），在各发送方法里、门控之前挂上 allowlist 过滤后的入站 beta（挂在 transport 里就晚了）；仅 api_key 通用链路，rule `extra_headers` 覆盖了 `anthropic-beta` 时不挂。allowlist 由 `forwardableBetas(provider)` 一处给出（通用集合，官方 host 再加 `officialAnthropicBetas`），transport 写 header 与门控判字段读同一份。
- `dropStreamExtra` 已删除：未知成员不再进 extras，`stream` 不会出现在 params 里。
- **端到端验证**：`harness matrix --mode=claude_passthrough`（`internal/protocoltest/claude_passthrough.go`，等同 `go test ./internal/protocoltest -run TestClaudePassthrough`）每个 case 起完整 gateway + mock 上游，断言上游实际收到的 body：采样参数被恢复、每个成员只在其 beta 也在上游 header 时出现（含 `safeguards` 新旧两种形态，且 tool_use id 不被改写）、`tags` 及其 beta 从不出现；native OAuth 与 API-key 两条链路都覆盖。`TestClaudeClient_PassThrough*` 已去掉旧的 skip，在 client 接缝上锁同一契约。

**未覆盖**：嵌套在 `system[]` / `messages[].content[]` / `tools[]` 里的 `cache_control.scope`（直连专属，代理模式不会出现）；没有已知 beta 配对的未知成员（G1 下解码即丢，不再按 gateway protocol 透传）；native profile 的 v1（非 beta）路径（`ClaudeClient.Guard` 直发，Claude Code 一律走 `?beta=true`，实际不可达）。

### B9.7 网关错误约定（TEP #2684 G4）

Claude Code 内嵌的 gateway protocol 文档对网关的错误有两条硬约定：错误体用 Anthropic 信封 `{"type":"error","error":{"type","message"}}`；终态错误带 `x-should-retry: false`，否则 CC 对 401 会按退避重试约 3 分钟，对 501 再问一次才放弃。
网关自己的错误（约 60 处 `ErrorResponse` + 鉴权中间件）原先是 `{"error":{...}}`，缺外层 `type`，也不带该头。

处理点只有一个：`anthropicErrorConventions`（`internal/protocolserver/anthropic_errors.go`），挂在 Anthropic 协议端点（`/messages`、`/messages/count_tokens`，以及 Anthropic-only 分组的 `/models`）链首，位于模型鉴权**之前**，所以 401 也覆盖。它包装 `ResponseWriter`：

- `status >= 400` 且是 JSON、含 `error` 对象、没有顶层 `type` 的单次写入 → 补 `"type":"error"`；已有 `type`（上游原样转发的 Anthropic 错误）不动；非 JSON 不动。
- 终态状态码 → 设 `x-should-retry: false`：除 408 / 409 / 429 之外的 4xx，加 501。5xx（含 529）保持可重试。上游或上层已经设了该头则不覆盖。
- 流式成功响应（200）不受影响。

没做：429 的 `Retry-After`（限额路径 `writeSelectionError` 已设；上游 429 透传的头不在这里改）、`anthropic-ratelimit-unified-*`（G5/G6）、OpenAI 路由（形状不同，不加外层 `type`）。
golden（`internal/protocoltest/testdata/golden/wire/anthropic_*`）里 Anthropic 入口的错误体多了 `,"type":"error"`，已重生成。

## B10. 2.1.328 → 2.1.347 的差异

触发：例行跟踪（latest 已是 2.1.347，我们停在 2.1.328，落后 19 个版本；Anthropic 按 UA 版本门控）。
分析：这次官方包里的 JS 已是**字节码**（`/usr/bin/strings` 只剩字符串表，`import{` 为 0），无法再切出明文 bundle，
所以结论全部来自 **真实二进制 `-p` 抓包**（`proxy_oauth` / `direct_oauth` / `direct_key`，方式同 §B2.4）与字符串表检索。
完整记录：`.research/claude-code/2.1.347.md`。

| 项 | 2.1.328 | 2.1.347 | 处理 |
|---|---|---|---|
| `User-Agent` | `claude-cli/2.1.328 (external, sdk-cli)` | `claude-cli/2.1.347 (…)` | 版本常量 |
| `X-Stainless-Package-Version` / `-Runtime-Version` | `0.128.0` / `v26.12.1` | **同** | 无 |
| `anthropic-beta` | 见 §B9.2 | **三组抓包逐字符相同** | 无 |
| billing header | `cc_version=2.1.328.<fp>; cc_entrypoint=…` | 同形，`cc_version=2.1.347.<fp>` | 版本参数；`cch` 重放逐字节通过（seed/预像不变） |
| `metadata.user_id` | `device_id, account_uuid, session_id[, parent_session_id]` | 新增 **`cc_entrypoint`**（`-p`=`sdk-cli`；我们按交互式 persona 发 `cli`，与 UA / billing header 一致） | `nativeMetadataUserID.CCEntrypoint` |
| 直连头 | `x-claude-code-request-class`、`x-claude-1p-request-class`、`x-claude-code-prompt-id`、`x-client-request-id`、`x-claude-code-sandy-plover: []` | **同** | 无 |
| body | `thinking:{adaptive,display:omitted}`、`output_config:{effort:high}`、`max_tokens:32000`、`context_management{clear_thinking}` | **同** | 无 |
| fingerprint | `say hi` → `2.1.328.593` | `say hi` → `2.1.347.c1c`（Node 独立复算一致） | 测试向量更新 |

字符串表里出现的、本次 `-p` 抓包**未发送**的新 beta（`evaluate-safeguards-2026-11-21`、`agent-memory-2026-07-22`、
`mcp-tunnels-2026-06-22`、`output-300k-2026-03-24` 等）只按入站白名单方式处理：真实客户端发了才会被回放，不主动合成。
换行：`claude_code_version` 旧值 `2.1.328` 变为未知值 → 按 Default 解析为最新（2.1.347），存量配置无需迁移。

**未覆盖**：交互式 TTY 抓包（`cc_entrypoint=cli`、`redact-thinking`、metadata 的 `cc_entrypoint` 真实值）、多请求会话、
count_tokens、子 agent / 压缩请求；字节码形态下 beta 顺序只以抓包为准，字符串表无法交叉验证。


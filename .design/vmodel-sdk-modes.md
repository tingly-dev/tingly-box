# vmodel SDK modes — fuse / advisor 两种 plugin provider

状态：**已实现（2026-12-02，用户确认“按推荐推进”）**。Action = assistant 文本 +
tool_calls；fuse 默认 `first`、仅 OpenAI Chat；advisor 由 provider 配置触发
（`before_final`/`on_tools`/`always`）、`max_escalations=1`、失败降级、递归防护。
B1–B3 完成，真 tb + scripted vmodel 的 e2e 通过（§5.2）。
基线：main `281d09519`（worktree `tp/assess-vmodel-sdk-extension-ef695a` 的起点）。
索引：[`vmodel.md`](./vmodel.md)。相关：[`python-sdk.md`](./python-sdk.md)、
[`vmodel-script.md`](./vmodel-script.md)、[`vmodel-transport.md`](./vmodel-transport.md)、
[`decision-protocol.md`](./decision-protocol.md)、
[`.research/projects-wire-probe.md`](../.research/projects-wire-probe.md)。

## 0. 结论（先行）

**可行，且不需要改 tb 后端。** 用 Python SDK 的 `Server`（一个自托管 HTTP
provider）实现两种 mode，进程内通过 `Server.tb` 回调 tb 的其它模型，再把
"选定的 action" 按调用方协议返回；接入 tb 走现有的 Custom/Dual endpoint
provider + rule，和 Ollama 之类自托管 provider 完全相同。

**已落地**（2026-12-02）：`sdk/python/tingly/modes.py`（`Action`/`fuse`/`advise`）；
**两个独立的 provider**——
`examples/fuse_mode.py`（`fuse` / `fuse-vote`，默认 `first`；`TINGLY_FUSE_JUDGE`
存在时加 `fuse-judge`）与 `examples/advisor_mode.py`（`advisor` / `advisor-tools` /
`advisor-always` / `advisor-strict` / `advisor-direct`）；各自一个接入脚本
`scripts/register_fuse.py` / `scripts/register_advisor.py`（通用引擎
`scripts/register_modes.py`）；单测与真 tb + scripted vmodel 的 e2e 均通过（§5）。
两个 mode **不合并**成一个 provider。

能做到：

- **fuse**：一个请求并行发给 N 个 tb 模型，按 `first` / `vote` / `judge`
  汇总成一个 action（工具调用保持整条候选、不跨候选拼接，见 §2.3）。
- **advisor**：弱模型先产出候选 action；满足触发条件时把上下文递给强模型
  拿建议，再由弱模型或强模型产出最终 action；升级次数硬上限、失败降级。
- 两种 mode 的模型默认固化在 sample 常量 + 环境变量；tb 侧通过 rule 选择
  "preset model 名" 覆盖（§2.5）。
- 复用现有 tb advisor 工具已经打磨过的系统提示、JSON 契约与递归防护语义
  （§1.4），避免另造一套。

做不到 / 明确不做的：

- 不给 tb 增加"动态插件/子进程/动态库"加载；插件就是一个 HTTP 进程。
- 不改 vmodel 的 Go 组合能力。fuse/advisor 要调**真实**模型，Go 侧 vmodel
  是合成的，且 `projects`/`vmodel` 不应把网关路由复制一份。
- 单块流式（SDK 现状），首字节延迟 = 最慢候选/最慢升级；fuse 的 token
  成本约为 N 倍（§7）。

读到的版本：vmodel 的 Go 代码、`tb vmodel`、python SDK、tb provider 存储与
现有 advisor 工具均为当前 main 的代码（见文末证据索引）。本阶段**没有**
运行 Go 构建/测试：`libs/` 下的 SDK 子模块在当前 worktree 为空（
`libs/anthropic-sdk-go/` 等目录为空），见 §5.3。

---

## 1. 现状架构（问题 1–3）

### 1.1 vmodel：provider / action 抽象、注册、配置、入口

**抽象。** 所有虚拟模型实现基础接口 `vmodel.VirtualModel`
（`vmodel/interface.go:20`：`GetID/GetName/GetDescription/GetType/
SimulatedDelay/ToModel`），再按协议实现子接口：

- Anthropic：`HandleAnthropic` / `HandleAnthropicStream`
  （`vmodel/anthropic/interface.go`）；
- OpenAI：`HandleOpenAIChat` / `HandleOpenAIChatStream`
  （`vmodel/openai/interface.go`）；
- Decisions：`HandleDecision(body []byte) ([]byte, error)`
  （`vmodel/decision/interface.go:24`）。

**注册。** 每个协议一个线程安全注册表
`GenericRegistry[T VirtualModel]`（`vmodel/registry.go:12`），
`Register/Unregister/Get/SetFallback/List/ListModels`（`:24`、`:47`、`:55`）。
协议子包各自别名一个 Registry（`anthropic.Registry` / `openai.Registry` /
`decision.Registry`），同 ID 可同时存在于不同协议、互不共享状态。测试可自建
`GenericRegistry`。

**配置来源。** 两条：

1. Go 里直接注册默认/测试模型（`RegisterDefaults`、`RegisterStreamTestMocks`
   等，`vmodel/{anthropic,openai}/registry.go`；`vmodel/README.md:44-82`）。
2. 统一文件契约 `spec.Definition`（`vmodel/spec/definition.go:35`），由
   `spec.Load` 读取 JSON/YAML，`kind` 取 `mock` / `recording` / `sequence` /
   `decision` / `transform` / `builtin` / `script`（`definition.go:21-31`），
   `spec.NewWithCatalog` 编译成运行时并挂到 `virtualserver.Service`
   （`vmodel/spec/runtime.go:109`，各 kind 分派在 `:144-232`）。

**运行入口。** 三个：

- 独立进程：`tb vmodel --config <file> [--fallback <id>] [--json]`
  （`internal/command/vmodel.go:25` 结构体、`:141` `run`；就绪行里给
  OpenAI/Anthropic/Google base URL 和模型列表）。
- 生产进程内直连端点：`server.UseVirtualModelEndpoints`
  （`internal/server/server_routes.go:70`）挂
  `/virtual/openai/*`、`/virtual/anthropic/*`、`/tingly/vmodel/*`。
- `auth_type = vmodel` 的 provider：provider 行里 `api_base` 为
  `vmodel://<protocol>`（`vmodel/client/apibase.go:20`），由 SDK + transport
  链拨到进程内私有监听器，和真实 upstream 走同一条 dispatch 链
  （`ai/provider.go:57-67`、`.design/vmodel-transport.md`）。

**是否已支持组合 / 嵌套 provider / provider 链？——否。**

- `sequence` 是*单个模型*按到达顺序的状态机（全局游标，`.design/vmodel-sequence.md`），
  不是多模型组合。
- `transform` 是*单个请求*的改写链（`TransformModel` + `vmodel/smartcompact`，
  `vmodel/spec/runtime.go:159-164`），是"请求 → 请求"，不是"多模型 → 一个输出"。
- tb 网关的 rule / `services` / 负载均衡 / failover 是**provider 选择**，不是
  输出融合（`internal/typ/type.go:754-757`）。
- 目前唯一的"多模型组合"原语是 Python SDK 的 `.tb` 回环
  （`sdk/python/examples/fanout.py` 已是一个最小 fuse 原型），以及 MCP advisor
  工具（§1.4）。

结论：fuse/advisor 是**新的组合语义**，应放在 SDK 侧，而不是塞进 vmodel 的
`VirtualModel` 接口。

### 1.2 Python SDK 现状（问题 2）

- 目录：`sdk/python/`，包名 `tingly`（`pyproject.toml:2`）。仅 Python ≥3.10，
  **零必需依赖**；`quota` extra 才装 pydantic（`pyproject.toml:6-12`）。
- 公开 API（`tingly/__init__.py`）：
  - `Server`（`server.py:66`）：一个 HTTP provider。每个 endpoint 一组方法：
    `openai_chat`(`:103`) / `openai_responses` / `anthropic_message`(`:114`) /
    `image` / `image_edit`；别名为 `chat`/`responses`/`message`。
    `_call`（`:138`）按 `model` 选函数、"解包不转换"，`run`（`:155`）
    起 `ThreadingHTTPServer`。`stream: true` 时把完整回复重放为单块 SSE
    （`server.py:376+`）。
  - `Client`（`client.py:33`）：`chat(messages, model, scenario, **extra)` 打
    `{base}/tingly/{scenario}/v1/chat/completions`（`:61-72`），
    `**extra` 原样进 body（可带 `tools`/`tool_choice`/…）；quota 三个方法。
    `text_of` 取首条文本。
  - `tingly.*` 与 `serve()` 是默认 `Server` 上的同方法（`default.py`）。
- `Server.tb`：构造时给了 `tb_base_url`/`tb_token`（或 `TINGLY_BASE_URL`/
  `TINGLY_TOKEN`）就有（`server.py:78-89`），即"provider 回调 tb"。
- 示例：`examples/relay.py`（直通）、**`examples/fanout.py`（并行调多个 tb
  模型并拼接——fuse 雏形）**、`examples/image.py`。
- 测试：`tests/test_framework.py`（stub tb 进程内闭环）、
  `tests/test_default.py`、`tests/test_e2e_tb.py`（真 tb：起进程、admin API
  注册 provider/rule、走 `/tingly/...`，`test_e2e_tb.py:101-152`）、
  `tests/helpers.py`。`task test:py:e2e` 构建 tb 后跑 e2e（`Taskfile.yml:130`）。
- 发布：**未发布 PyPI**；无 CLI（`.design/python-sdk.md:246-258` non-goals）。
- 与 Go 侧边界：SDK 是**独立 HTTP 进程**，与 tb 只走 HTTP；不 import Go，不被
  tb 链接。Go 侧唯一相关的是 `vmodel` 的 `vmodel://` 进程内 provider，那是
  tb 自己，不是 SDK。

### 1.3 plugin provider 机制（问题 3）

tb **没有**插件 manifest、子进程发现或动态库加载。provider 是数据库里的**数据
行**（`internal/db/provider_store.go:17` `ProviderRecord`），启动/运行时由 config
与 store 读出；`auth_type` 取 `api_key` / `oauth` / `vmodel` / `aws_sigv4` /
`azure_key` / `gcp_sa`（`ai/provider.go:16-25`）。

对外部代码而言，扩展点就是**"做一个说 LLM 协议的 HTTP server"**：

| 形态 | 字段 | 说明 |
| --- | --- | --- |
| Custom endpoint（单协议） | `api_base` + `api_style`(`openai`/`anthropic`) + `no_key_required` | 最常见；Chat 与 Responses 用同一 base 的不同 path |
| Dual endpoint | `api_base_openai` + `api_base_anthropic` | 同一进程原生收两种协议；Anthropic 侧要给占位 key |
| 进程内合成 | `auth_type=vmodel`，`api_base=vmodel://<proto>`，`VModelDetail.Models` | 只在 Go 里注册的模型，非插件 |

配置 schema：创建/更新请求 `CreateProviderRequest`（
`internal/server/module/provider/types.go:38`，关键字段 `api_base`、
`api_style`、`no_key_required`、`api_base_openai`、`api_base_anthropic`），
持久化 `ProviderRecord`，运行时 `ai.Provider` + `ai.VModelDetail`
（`ai/provider.go:64`）。处理入口 `CreateProvider`
（`internal/server/module/provider/handler.go:131`）。

**最小可行加载方式**（e2e 已经这么做，`sdk/python/tests/test_e2e_tb.py:130-152`）：

1. `POST /api/v2/providers`：`{name, api_base:"http://127.0.0.1:8770/v1",
   api_style:"openai", no_key_required:true}`（Anthropic 原生则加
   `api_base_anthropic` 和占位 token）。
2. `POST /api/v2/provider-models/{uuid}`：触发发现（SDK 的 `/v1/models` 列出
   注册的 model 名）。
3. `POST /api/v1/rule`：`{scenario, request_model, response_model, active,
   services:[{provider: uuid, model: "<插件里的 model 名>"}]}`。
4. 客户端打 `/tingly/{scenario}/v1/chat/completions`，`model` 命中 rule 即到插件。

UI 上等价于 **Connect AI → Self-hosted → Custom endpoint**。没有任何新 schema
要加。

### 1.4 已有的 advisor（必须知道，避免重复造轮子）

tb 已经有一个**agent 工具级**的 advisor：MCP 虚拟工具
`tingly_box_mcp__builtin__advisor`。

- 配置 `typ.AdvisorConfig`（`internal/typ/type.go:655`）：
  `ProviderUUID`、`Model`、`MaxUsesPerRequest`（默认 3，
  `type.go:725-726`；`advisor_virtual.go:18-20`）、`MaxTokens`（默认 4096，
  `type.go:728-729`）、`TimeoutSeconds`（默认 60s，`advisor_call.go:319`）。
- 它是 MCP source（`transport: advisor`，`internal/mcp/runtime/builtin_registry.go`），
  把工具描述与行为契约注入 worker 的 system prompt
  （`transform_mcp_advisor_system.go`；契约文本
  `internal/mcp/runtime/advisor_call.go:188-208`）。
- worker 调 `advisor()` 时，整段对话被转给强模型：
  `callOpenAI` / `callAnthropic`（`advisor_call.go:19`、`:97`），要求 JSON
  `{assessment, recommendation, unsolicited_findings}` 并归一化
  （`:163-183`）。
- 防护：每次请求 `MaxUsesPerRequest`、递归深度 >1 拒绝
  （`advisor_virtual.go:44-55`）、loopback 头 `X-Tingly-Advisor-Depth: 1`
  （`internal/client/advisor_loopback.go:13`）让回环请求跳过再次注入。

**关系**：现有 advisor 是"把工具给 agent，让模型自己决定何时求助"；
本设计的 advisor mode 是"provider 级、对客户端透明"，适用于任何客户端（不
依赖 MCP 注入）。两者互补，**复用**系统提示、JSON 契约、超时/MaxTokens/
递归防护的取值，而不是另起一套。

---

## 2. 两个 case 的落点（问题 4–5）

### 2.1 放 SDK，不放 Go vmodel

理由：

1. fuse/advisor 必须调用**真实**模型；Go vmodel 是合成的（`vmodel/README.md`
   的定位）。
2. 现有的"外部 provider"机制就是 HTTP server；SDK 的 `Server` 就是这件事。
   Go 侧再造一个"会调 tb 的 provider"要复制网关路由、跨模块边界，且
   `projects`/`vmodel` 都不该依赖根模块的路由实现。
3. `.tb` 回环已经把"provider 调 tb 的另一个模型"跑通（`fanout.py`、
   `test_framework.py` 的 StubTB）。
4. 现有 advisor 工具在 Go 里，但它是 agent 工具视角；provider 视角需要
   SDK。

Go 侧只留一个**可选**的未来形态（§2.4），本阶段不实现。

### 2.2 Action：决策接口签名

把"action"定义成模型这一步要执行的东西，也就是 chat completion 的 assistant
消息：文本 + tool_calls（+ finish_reason/usage）。这同时覆盖"回答"和"调工具"，
也正是 agent 语境里的"下一步动作"。

> 注意：仓库里的 "Decisions" 端点（`/decisions`，options in → one answer）是
> 另一个东西（`.design/decision-protocol.md`）。如果用户说的 action 指的是
> 那个"从选项里选一个"，接口要改成 questions/answers 形状。这是需要确认的
> 第 1 个决策（§8）。

Python（已实现，`sdk/python/tingly/modes.py`）：

```python
@dataclass
class Action:
    kind: Literal["final", "tool_calls"]          # 有 tool_calls 即 tool_calls
    text: str | None = None
    tool_calls: list[dict] = field(default_factory=list)  # OpenAI ChatCompletion 形状
    finish_reason: str | None = None
    usage: dict | None = None
    source: str | None = None                     # 哪个候选/模型产出的
    notes: str | None = None                      # 诊断（如 advisor 降级），不上线

    @classmethod
    def from_chat(cls, reply: dict, source: str | None = None) -> "Action": ...
    def to_chat(self, model: str) -> dict: ...    # 包成 ChatCompletion 信封

# fuse：候选 → 一个 action
def fuse(
    messages: list[dict],
    *, tb: Client, models: list[str],
    choose: Literal["first", "vote", "judge"] = "first",
    judge_model: str | None = None,
    timeout: float = 60.0,
    headers: dict[str, str] | None = None,        # 递归深度标记用
    **chat_extra: Any,
) -> Action: ...

# advisor：worker 先答，触发则升级，返回最终 action
def advise(
    messages: list[dict],
    *, tb: Client, worker: str, advisor: str,
    trigger: Literal["before_final", "on_tools", "always"] = "before_final",
    mode: Literal["refine", "direct"] = "refine",
    max_escalations: int = 1,
    advisor_max_tokens: int = 4096,
    timeout: float = 60.0,
    strict: bool = False,                         # True: advisor 失败抛 AdvisorError
    headers: dict[str, str] | None = None,
    **chat_extra: Any,
) -> Action: ...
```

Go（可选、未来、不在本阶段）：

```go
// 只作为"若将来要在 Go 内做 provider 级组合"的形状参考。
type Action struct {
    Text         string
    ToolCalls    []ToolCall
    FinishReason string
    Usage        *Usage
}
type Candidate struct {
    Model  string
    Action Action
    Err    error
}
type FuseDecider interface {
    Decide(ctx context.Context, req Request, candidates []Candidate) (Action, error)
}
```

### 2.3 fuse 设计

- **并行**：`ThreadingHTTPServer` 已在每个请求一个线程；候选调用用
  `concurrent.futures.ThreadPoolExecutor(max_workers=len(models))`，每个
  `.tb.chat(model=..., messages=..., **extra)` 一个 future，逐个
  `future.result(timeout=...)`。
- **汇总策略**：
  - `first`：取第一个成功（按完成时间；打平时按 `models` 顺序，保证可复现）。
  - `vote`：对 action 做归一化签名——tool_calls 用 `(name, sorted(json args))`
    的哈希，纯文本用去空白后的文本；多数票；打平按 `models` 顺序。适合"多模型
    给同一个工具调用"。
  - `judge`：把原始 `messages` + 各候选（截断文本、保留 tool_calls 名字与参数）
    交给 `judge_model`，让它选/修一个；返回 judge 的 action。多一次调用、多一份
    成本，换来比 first/vote 更好的合并质量。
- **tool_calls 保真**：**默认整条候选胜出，不跨候选拼接**。tool_use id 是客户端
  后续 `tool_result` 的关联键；跨模型拼接会产生重复/冲突 id 与语义不一致。
  若确实要合，必须重新分配 id 并保证客户端用的是返回消息里的 id（可行但风险
  高，作为非默认选项）。
- **超时 / 预算 / 错误**：
  - 每个下游调用有超时（需要给 `Client` 加 `timeout`，见 §7 风险 1）。
  - 候选失败只记日志、不拖垮整体；**全失败**才返回错误（502 形状）。
  - 预算：候选数上限、`max_tokens` 透传、总墙钟上限；成本≈N 倍，记 usage。
- **协议**：插件按注册方式收 OpenAI Chat（tb 会把 Anthropic/Responses 客户端
  转成 Chat），所以 `openai_chat` 一条就覆盖大多数；若要原生 Anthropic 工具
  保真，再实现 `anthropic_message`（Dual endpoint）。
- **流式**：SDK 现状是"整条回复单块重放"，fuse 天然要等所有候选，首字节延迟 =
  最慢候选；v1 接受，限流/超时靠上面。

### 2.4 advisor 设计

- **默认流程**：worker（弱模型）先 `tb.chat` 得候选 action；
  `before_final`（默认）在候选**没有 tool_calls / 要收尾**时升级；
  `on_tools` 在**有 tool_calls** 时升级；`always` 每次都升级。
- **升级调用**：复用现有 advisor 的 system prompt 与 JSON 契约
  （`advisor_call.go:321-342`，`{assessment, recommendation,
  unsolicited_findings}`），把 worker 的完整 messages（+ 候选 action）交给
  强模型。两种收尾：
  - `refine`（默认）：把建议作为一条 system/user 消息再交回 worker，由 worker
    产出最终 action（2 次 worker + 1 次 advisor）。
  - `direct`：强模型直接产出最终 action（1 worker + 1 advisor），少一次调用但
    弱模型的工具协议上下文可能丢失。
- **升级模型选择**：`advisor` 是固定配置（默认固化，§2.5）；不做运行时自动
  挑模型（无可信的"哪个更强"信号）。未来可接 tb 的 tier/priority 路由。
- **循环上限**：`max_escalations`（默认 1，硬上限 2）；advisor 调用本身用
  **普通模型名**，绝不指向本插件，避免递归。
- **失败降级**：advisor 调用失败/超时 → 返回 worker 候选并标注
  （`strict=true` 才返回错误）。
- **递归防护**：`.tb.chat` 会经过 tb 的 rule；若某条 rule 又指回本插件的
  model 就会自递归。已实现三层：
  1. **配置校验**：sample 的 worker/advisor/候选都取自环境变量，文档要求它们
     解析到非本插件的 rule；`max_escalations` 硬上限 1（可配）。
  2. **深度标记（best effort）**：`modes.DEPTH_HEADER = "x-tingly-mode-depth"`；
     `fuse`/`advise` 把入站 header 的深度 +1 后随每个下游调用发出（只传播这一个
     header，丢掉 authorization）。`Server` 现在可把入站 header 交给**声明了
     `headers` 参数**的函数（其他函数、`**kw` 函数不受影响）；sample 见到
     `depth > 0` 直接抛错、回 500，让外层把该候选降级。是否生效取决于 tb 是否
     把该 header 透传给 provider。
  3. **语义对齐**：与现有 advisor 工具的 `X-Tingly-Advisor-Depth` 同思路，便于
     排查。

### 2.5 默认模型如何固化、如何被 tb 覆盖

- **固化**：sample 里的模块常量 + 环境变量默认值，例如

  ```python
  FUSE_MODELS = os.environ.get("TINGLY_FUSE_MODELS", "model-a,model-b").split(",")
  WORKER = os.environ.get("TINGLY_ADVISOR_WORKER", "model-fast")
  ADVISOR = os.environ.get("TINGLY_ADVISOR_MODEL", "model-strong")
  ```

  这些是 **tb 的模型名**（rule 的 `request_model`/service 目标），不是 provider
  的内部 id；`.tb.chat` 的 scenario 默认 `custom`（`client.py:21`），也可显式传。
- **tb 覆盖**：注册多个 preset model 名，让 tb 的 rule 选：

  | 插件 model 名 | 含义 |
  | --- | --- |
  | `fuse` | 默认 roster + `first` |
  | `fuse-vote` | 默认 roster + `vote` |
  | `fuse-judge` | 默认 roster + `judge` |
  | `advisor` | worker→advisor，`before_final` |
  | `advisor-strict` | 同上，失败不降级 |

  tb 侧改 `services[].model` 即切换 preset，无需重启插件；要改 roster 本身则
  重启插件并设环境变量（或未来加配置热加载）。
- 注：`VModelDetail.Models` 只对 `auth_type=vmodel` 有效，**不是**给 HTTP 插件
  传参的通道，别指望用它覆盖。

---

## 3. 目录结构与 sample（问题 6）

推荐把可复用逻辑放进一个**可选**子包（`import tingly` 不导入它），runnable
sample 和测试引用它。`Server` 只增加了**可选**的 `headers` 参数（仅在函数显式
声明 `headers` 时传入），其余契约不变。

```
sdk/python/
  tingly/
    server.py / client.py / default.py     # 仅加可选 headers/timeout
    modes.py                               # Action + fuse()/advise()/DEPTH_HEADER，零依赖
  examples/
    fuse_mode.py                           # fuse provider：fuse / fuse-vote / [fuse-judge]
    advisor_mode.py                        # advisor provider：
                                           #   advisor / advisor-tools / advisor-always /
                                           #   advisor-strict / advisor-direct
  scripts/
    register_modes.py                      # 通用：create provider → discover → create rule
    register_fuse.py                       # fuse 默认模型（fuse,fuse-vote）
    register_advisor.py                    # advisor 默认模型（advisor,advisor-strict）
  tests/
    test_modes.py                          # 27 项：stub tb 下的 fuse/advisor/server-headers
    modes_e2e.py                           # e2e 共享启动/隔离（文件名不以 test_ 开头，不被收集）
    test_e2e_fuse.py                       # 真 tb + scripted vmodel：fuse provider
    test_e2e_advisor.py                    # 真 tb + scripted vmodel：advisor provider
```

两个 provider 各自一个进程、一行 provider、一组 rule；共享的只有 `tingly.modes`
里的纯逻辑，不共享 provider 身份。

`examples/fuse_mode.py` 形状：

```python
import tingly
from tingly.modes import fuse

FUSE_MODEL = "fuse"
MODELS = os.environ.get("TINGLY_FUSE_MODELS", "model-a,model-b").split(",")
srv = tingly.Server()          # .tb from TINGLY_BASE_URL / TINGLY_TOKEN

@srv.openai_chat(FUSE_MODEL)
@srv.anthropic_message(FUSE_MODEL)   # 可选：Dual endpoint 时原生 Anthropic
def answer(messages, **kw):
    a = fuse(messages, tb=srv.tb, models=MODELS, **pick(kw))
    return a.to_chat(FUSE_MODEL)      # anthropic 版返回 a.to_message(...)

srv.run(host="127.0.0.1", port=int(os.environ.get("PORT", "8770")))
```

`examples/advisor_mode.py` 同理，用 `advise(...)`，默认
`trigger="before_final"`、`max_escalations=1`。

> 备选：把 `modes.py` 放 `examples/modes/` 并让测试用 importlib 载入（
> `test_e2e_tb.py:78-82` 已这样载入 `examples/image.py`）。推荐 `tingly/modes.py`
> 是因为测试导入干净、且它是"SDK 之上的薄层"，不改变核心契约；若认为这扩大了
> 公开面，再退回 examples 内部包。

---

## 4. plugin provider 接入 tb（配置示例 + 加载流程）

以 OpenAI Custom endpoint 为例（与 `.design/python-sdk.md:161-179` 一致）：

```bash
# 1) 起插件（隔离环境；.tb 指向 tb 网关）
TINGLY_BASE_URL=http://127.0.0.1:12580 \
TINGLY_TOKEN=<model_token> \
TINGLY_FUSE_MODELS=model-a,model-b \
python examples/fuse_mode.py            # 监听 127.0.0.1:8770
```

```http
# 2) 注册 provider（UserToken）
POST /api/v2/providers
{"name":"fuse-plugin","api_base":"http://127.0.0.1:8770/v1",
 "api_style":"openai","no_key_required":true}

# 3) 发现模型（返回 fuse / fuse-vote / ...）
POST /api/v2/provider-models/{uuid}

# 4) 建 rule（model 名 -> 插件里的 model）
POST /api/v1/rule
{"scenario":"openai","request_model":"fuse","response_model":"fuse",
 "active":true,"services":[{"provider":"{uuid}","model":"fuse","weight":1,"active":true}]}
```

```bash
# 5) 调用
curl -s http://127.0.0.1:12580/tingly/openai/v1/chat/completions \
  -H "Authorization: Bearer <model_token>" \
  -d '{"model":"fuse","messages":[{"role":"user","content":"..."}]}'
```

Anthropic 原生（Dual endpoint）：加 `api_base_anthropic:
"http://127.0.0.1:8770"` 和占位 token（如 `not-required`），并实现
`anthropic_message`。

可执行脚本（stdlib，等价于上面三步；两个 provider 分开注册）：

```bash
# fuse provider（默认 fuse,fuse-vote；plugin 默认 127.0.0.1:8770）
python sdk/python/scripts/register_fuse.py \
  --tb http://127.0.0.1:12580 --token "<UserToken>"

# advisor provider（默认 advisor,advisor-strict；plugin 默认 127.0.0.1:8771）
python sdk/python/scripts/register_advisor.py \
  --tb http://127.0.0.1:12580 --token "<UserToken>"
```

两个脚本都是 `register_modes.py` 的薄封装（可加 `--models` 路由更多 preset，
`--name`/`--plugin` 覆盖默认）。`--token` 是 tb 的 UserToken（admin 面），
不是 `/tingly/*` 的 gateway token。

**下游规则必须先存在**：插件里 `.tb.chat(model="model-a")` 会打
`/tingly/custom/v1/chat/completions`（默认 scenario `custom`），所以
`model-a`/`model-b`/worker/advisor 要有对应的 rule（或显式传 `scenario`）。
e2e 里这些下游规则可以全部指到同一个 **scripted vmodel** provider（§5.2）。

加载流程（文字）：

```
tb admin API ──create provider──► providers(DB)
              ──discover─────────► GET plugin /v1/models
              ──create rule──────► rules(DB)  request_model → service(provider, model)
client ──► /tingly/{scenario}/v1/chat/completions ──► rule ──► plugin HTTP
plugin ──► Server.tb.chat(model=worker/candidate) ──► tb (另一条 rule) ──► 真实模型 / vmodel
plugin ◄── 候选/建议 ── 汇总 ──► 返回一个 action（按调用方协议）
```

---

## 5. 最小端到端验证

### 5.1 单元（stub tb，已可离线跑）

沿用 `tests/test_framework.py` 的 StubTB：按 `model` 返回不同内容，验证

- fuse：N 个候选都收到同一 `messages`；`first`/`vote`/`judge` 选对；候选超时/
  报错时其余胜出；全失败报错；
- advisor：`before_final`/`on_tools` 只在该触发时多打一次 advisor；超上限不再
  升级；advisor 失败时降级返回 worker。

命令：`cd sdk/python && python3 -m unittest tests.test_modes -v`（或 discover）。

### 5.2 集成（真 tb + scripted provider，确定性，不碰真实环境）

拓扑：

```
fuse plugin (127.0.0.1:8770)      advisor plugin (127.0.0.1:8771)
   │ .tb.chat(rand-*/judge/…)         │ .tb.chat(worker/advisor)
   └───────────────┬──────────────────┘
                   ▼
tb gateway (--config-dir <tmp>, --port <free>, 127.0.0.1)
   │ rule → downstream provider
   ▼
examples/test_vmodel.py（Python SDK 写的配置驱动 provider：
                         message / ls tool call / thinking+ls）
```

下游用 Python provider 而不是 `tingly-box vmodel`：纯 Go 的 `kind: mock/sequence`
只能产出文本，无法在一次回复里同时给出 `reasoning_content` + `tool_calls`，
而 fuse/advisor 的保真测试正需要这种形状。`test_vmodel.py` 是一个普通
`tingly.Server` provider，配置很小：`responses` 是响应池，`models` 给每个模型一个
按序循环的步骤列表（步骤可为类型名或内联 `{"type":…}`），无权重/无随机；步骤上的
`delay_ms` 让 fuse `first` 确定。改变内容只改列表顺序，天然可复现。

步骤对齐 `test_e2e_tb.py:101-152`：起 test_vmodel → 起 tb → 注册下游 provider +
给下游模型建 rule → 起插件 → 注册插件 provider + rule → 调用并断言返回的 action。
全部隔离：临时 `HOME`/`XDG_*`/`TMPDIR`/data dir、高位空闲端口、只连 127.0.0.1，
绝不读写真实 `~/.tingly-box`、`~/.claude`（与 `projects/internal/harness/live/run.go:378`
的隔离环境同款）。

命令：

```bash
# 普通 checkout（有 libs 子模块）：构建 tb 并跑两个 e2e
task test:py:e2e

# 只跑 fuse/advisor e2e（已有一个 tb 二进制时；两个 provider 各一个测试文件）
cd sdk/python && TINGLY_TB_BIN=<tb> \
  python3 -m unittest discover tests -p 'test_e2e*.py' -v
```

### 5.3 实际跑了什么（2026-12-02）

单测（stub tb，离线）：

```
cd sdk/python
python3 -m unittest discover tests -p 'test_modes.py'                    → Ran 27, OK
python3 -m unittest discover tests -p 'test_framework.py' \
  -k FrameworkTest -k ImagesTest -k StreamingTest                        → Ran 27, OK
python3 -m unittest discover tests -p 'test_default.py'                  → Ran 14, OK
```

真 tb + scripted vmodel e2e（`test_e2e_fuse.py` 与 `test_e2e_advisor.py`，
**两个独立 provider**，共用 `modes_e2e.py` 的启动/隔离）：

- 构建 tb：worktree 的 `libs/*` 子模块为空，用 out-of-tree `go.work`：把
  `go.work` 拷到临时目录、`use` 改成 worktree 各模块的绝对路径，并加
  `replace github.com/anthropics/anthropic-sdk-go / github.com/openai/openai-go/v3 /
  google.golang.org/genai => /home/x0079/tingly-box/libs/<name>`，然后
  `GOWORK=<tmp>/go.work go build -o <tmp>/tb ./cli/tingly-box`。**构建成功。**
- `TINGLY_TB_BIN=<tmp>/tb python3 -m unittest discover tests -p 'test_e2e*.py'`
  → **Ran 12, OK**（`test_e2e_tb.py` 9 项 + fuse 2 项 + advisor 1 项）。
- 覆盖：真实 tb 网关、真实 provider/rule 注册、真实 loopback `.tb.chat`；
  两个 provider 各占一行、各自 rule；下游是 `tingly-box vmodel` 的
  `kind: mock`/`sequence` 模型。断言：
  `fuse` 取最快候选（cand-b 延迟 300ms → cand-a "A wins"）、`fuse-vote` 平票按
  roster 顺序、`advisor` 的 worker 第二次回答（"worker final after advice"）证明
  升级+refine 真的发生。
- 隔离：网关 `--config-dir` 是临时目录，子进程 `HOME`/`XDG_*`/`TMPDIR` 都指向
  同一个临时目录，全部 `127.0.0.1` + 高位端口；没有读写真实 `~/.tingly-box`。

全量 `python3 -m unittest discover tests` 仍有 4 个 QuotaTest 报错
（`tingly/_generated_quota.py` 未生成，需 `task gen:py:quota`，与本文无关），
以及 9 个 e2e 用例在没有 `TINGLY_TB_BIN` 时被 skip。

**剩余未验证**：`register_modes.py` / `register_fuse.py` / `register_advisor.py`
只做了 `--help` 与 `py_compile`，其三条 API 调用与 e2e 内联的注册完全一致；
未单独起一份 tb 跑脚本本身。

### 5.4 后续：reasoning 保真 + Python test provider（2026-12-02）

第一轮 e2e 只验证了文本选择。第二轮把"模型思考（reasoning_content）与 tool_call
在 fuse/advisor 的挑选、投票、refine 中原样保留"也纳入：

- `tingly.modes.Action` 新增 `thinking`：`from_chat` 读 `reasoning_content`（并兼容
  `reasoning`），`to_chat` 写出 `reasoning_content`；fuse 的 `first` 与 advisor 的
  refine 都把完整 action 带过去，`_action_brief` 也带 `thinking`。单测新增 5 项。
- 纯 Go vmodel 的 `mock/sequence` 不能在一次回复里同时给 reasoning + tool_calls，
  因此 e2e 下游换成 `examples/test_vmodel.py`：普通 `tingly.Server` provider，
  配置只有 `responses` 池 + 每模型一个按序循环的步骤列表（`delay_ms` 控制快慢），
  无权重/无 seed，固定顺序即可复现。`test_vmodel.py`/`.json` 也作为 SDK 示例。
- e2e 断言：`fuse` 取 0ms 的 message；`fuse-vote` 2:1 保留 thinking+ls 整段；
  `fuse-judge` 按 judge 选项保留；advisor 三种触发各自在该/不该升级时正确，
  refine 返回 worker 第二次作答。

验证（out-of-tree `go.work` 构建的 tb，命令同 §5.2）：

```
python3 -m pytest tests/test_test_vmodel.py -q                  → 5 passed
TINGLY_TB_BIN=<tb> python3 -m pytest tests/test_e2e_fuse.py \
  tests/test_e2e_advisor.py -q                                  → 11 passed
```

---

## 6. 分阶段实施计划（每阶段 acceptance + 验证）

> 每个 PR 都只在 `sdk/python/`（+ 可选 `.design`），不碰 tb 后端；除非 §8
> 决策要求。

| 阶段 | 内容 | Acceptance / 验证 |
| --- | --- | --- |
| **B1 Action + fuse** ✅ | `tingly/modes.py`：`Action`、`from_chat/to_chat`、`fuse()`（first/vote/judge、超时、全失败、usage）；`examples/fuse_mode.py`；`tests/test_modes.py` 的 fuse 部分 | 单测全绿：并行都收到原 messages；三种策略结果正确；超时/报错降级；`python3 -m unittest tests.test_modes -v` |
| **B2 advisor** ✅ | `advise()`（触发、refine/direct、max_escalations、降级、递归防护）；`examples/advisor_mode.py`；单测 | 触发计数正确（before_final/on_tools/always）；上限生效；advisor 失败降级；`python3 -m unittest tests.test_modes -v` |
| **B3 真 tb e2e** ✅ | `tests/test_e2e_fuse.py`、`tests/test_e2e_advisor.py`：vmodel(scripted) + tb + 两个独立 provider 全链路；`task test:py:e2e` 跑 `test_e2e*.py` | 真 tb 下 fuse 返回选定候选、advisor 触发升级且结果确定；隔离环境；`task test:py:e2e` |
| **B4 preset/接入/文档** ✅ | 两个独立 provider：`examples/fuse_mode.py`、`examples/advisor_mode.py`；`scripts/register_{fuse,advisor}.py`（通用 `register_modes.py`）；`sdk/python/README.md` 与本设计文档 | preset 可被 rule 选择；脚本 `--help` 可用；`task test:py:e2e`（`test_e2e*.py`）与单测全绿 |

顺序理由：B1 先证明"agent 决策原语"（Action）和并行汇总；B2 复用已有 advisor
语义；B3 才引入真 tb（重、需子模块）；B4 是体验/健壮性。

---

## 7. 风险与限制

1. **`Client.chat` 超时（已修）**：原 `urllib.request.urlopen` 未传 timeout，
   下游挂住会占住插件线程。现在 `Client.chat`/`_request` 接受可选 `timeout`
   （默认 `None`，向后兼容）；`fuse`/`advise` 默认 60s。
2. **递归**：`.tb.chat` 经 tb rule；若 rule 指回插件自身会自递归。需要配置校验 +
   深度标记（§2.4）。跨进程没有可靠上下文，靠"下游 model ≠ 插件 model"约束。
3. **成本/延迟**：fuse ≈ N 倍 token、首字节 = 最慢候选；judge/refine 再多一次。
   用 preset、`max_tokens`、候选上限、超时控制；在 README 里写清。
4. **流式单块**：SDK 现状（`server.py:367-443`），对 Claude Code 这类必流式的
   客户端可用，但不是逐 token；长回复的感知延迟高。
5. **协议保真**：Anthropic 原生（thinking / tool_use 细节）需要 Dual endpoint +
   `anthropic_message`；只注册 OpenAI 时 tb 会把 Anthropic 转成 Chat，部分字段
   会丢失。
6. **与现有 advisor 工具重叠**：语义相近但层级不同（agent 工具 vs provider）。
   先用不同名字（`advisor` provider mode vs `advisor` MCP tool）并互相链接，避免
   用户混淆；是否统一留给 §8 决策 2。
7. **子模块为空**：本 worktree 不能直接 `go build`/`go test`；B3 需要先初始化
   子模块。不阻塞设计。

---

## 8. 决策（已由用户确认“按推荐推进”）

| # | 问题 | 决定 |
| --- | --- | --- |
| 1 | "action" 指什么 | assistant 的下一步动作：文本 + tool_calls（chat completion 的 assistant 消息）。不是 `/decisions` 端点。 |
| 2 | advisor 触发方式 | provider 级、由配置决定：`before_final`（默认）/ `on_tools` / `always`；`max_escalations=1`；失败降级（`strict` 可选抛错）。agent 级 MCP advisor 工具保留，两者互补。 |
| 3 | fuse 默认策略与协议范围 | 默认 `first`；先只做 OpenAI Chat（tb 自动把 Anthropic/Responses 客户端转成 Chat）。`vote`/`judge` 作为可选策略已实现；原生 Anthropic（Dual endpoint + `anthropic_message`）不在本次范围。 |

未来若要扩展：`/decisions` 形状、原生 Anthropic、增量流式、自动挑升级模型、
把 preset 做进 tb UI，都属于新决策，不在本 PR。

---

## 附：证据索引（file:line）

**vmodel 架构**

- `vmodel/interface.go:20` — `VirtualModel` 基础接口
- `vmodel/registry.go:12,24,47,55` — `GenericRegistry`、`Register`、`SetFallback`、`Get`
- `vmodel/spec/definition.go:21-31` — kind 常量（mock/recording/sequence/decision/transform/builtin/script）
- `vmodel/spec/definition.go:35` — `Definition` 信封；`:165` `Script` 字段
- `vmodel/spec/runtime.go:109` — `NewWithCatalog`；`:144-232` kind 分派；`:297` `ServeHTTP`
- `vmodel/script/script.go:28,45,56,73,91,114` — `Script`/`Track`/`Step`/`Reply`/`Call`/`Match`
- `internal/command/vmodel.go:25,141` — `tb vmodel` 命令与 `run`
- `internal/server/server_routes.go:70` — `UseVirtualModelEndpoints`（`/virtual/*`、`/tingly/vmodel`）
- `vmodel/client/apibase.go:20` — `vmodel://` scheme
- `ai/provider.go:16,57-67,271` — `AuthTypeVirtual`、`VModelDetail`、`IsVirtual`
- `vmodel/README.md:44-82` — 注册纪律、默认/测试模型分离

**Python SDK**

- `sdk/python/pyproject.toml:1-20` — 包名、零依赖、quota extra
- `sdk/python/tingly/server.py:57,66,103,114,138,155,171,376,393` — `Server`、endpoint 方法、解包、`run`、流式
- `sdk/python/tingly/client.py:21,33,61,74,94-108` — `Client`、`chat`、quota、无超时的 `urllib`
- `sdk/python/tingly/default.py`、`__init__.py` — 默认 Server / 公开 API
- `sdk/python/examples/relay.py`、`fanout.py`、`image.py` — 示例（fanout = fuse 雏形）
- `sdk/python/tests/test_framework.py` — StubTB 闭环；`test_e2e_tb.py:101-152` — 真 tb 注册流程
- `Taskfile.yml:96,130` — `gen:py:quota`、`test:py:e2e`
- `.design/python-sdk.md:161-179,204-219,246-258` — 注册方式、e2e、non-goals

**provider / plugin 机制**

- `internal/db/provider_store.go:17,26,61` — `ProviderRecord`、`AuthType`、`VModelDetail`
- `internal/server/module/provider/types.go:12,38,42-45` — `ProviderResponse`、`CreateProviderRequest`、dual/no-key
- `internal/server/module/provider/handler.go:131` — `CreateProvider`
- `ai/provider.go:16-25,64-67` — auth types、`VModelDetail`
- `sdk/python/tests/test_e2e_tb.py:130-152` — provider + rule 的最小加载
- `internal/config/model_resolve.go:115-116` — `VModelDetail.Models` 仅用于 virtual provider

**现有 advisor**

- `internal/typ/type.go:655-669,725-729` — `AdvisorConfig` 与默认值
- `internal/mcp/runtime/advisor_virtual.go:17-55,74-102` — 虚拟工具、深度/次数限制、超时
- `internal/mcp/runtime/advisor_call.go:19,97,163-183,188-208,319-342` — 调强模型、JSON 归一化、提示
- `internal/client/advisor_loopback.go:13,46-58` — `X-Tingly-Advisor-Depth` 递归防护
- `internal/protocolserver/servertransform/transform_mcp_advisor_system.go` — 注入行为契约

**e2e / 隔离参考**

- `projects/internal/harness/live/run.go:56,378-398,406-471` — 隔离 env、起 vmodel、起 server
- `.research/projects-wire-probe.md` — 真实 CLI/Projects 请求形状（供未来 journey 选用）

**本 PR 新增（按符号；行号随实现变化）**

- `sdk/python/tingly/modes.py` — `Action`、`fuse`、`advise`、`AdvisorError`、`DEPTH_HEADER`
- `sdk/python/examples/fuse_mode.py`、`advisor_mode.py`（两个独立 provider）
- `sdk/python/examples/test_vmodel.py`、`test_vmodel.json`（e2e 用的配置驱动
  mock provider：message / ls tool call / thinking+ls）
- `sdk/python/scripts/register_modes.py`、`register_fuse.py`、`register_advisor.py`
- `sdk/python/tests/test_modes.py`、`tests/test_test_vmodel.py`、`tests/modes_e2e.py`、
  `tests/test_e2e_fuse.py`、`tests/test_e2e_advisor.py`
- `sdk/python/tingly/modes.py` `Action.thinking`（reasoning 保真）
- `sdk/python/tingly/server.py` `_call_with_declared`（可选 `headers`）、
  `sdk/python/tingly/client.py`（可选 `timeout`/`headers`）
- `Taskfile.yml` `test:py:e2e`（跑 `test_e2e*.py`）

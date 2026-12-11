# AgentBoot 原语：agent 运行时的七个原语与服务化

> 状态：**原语已定**（2026-12-09）；P1–P3b 已实现（PR #3090），按原语整理代码的 R1–R2 已实现（#3104、#3105），P4–P6 未开始（§7）。本文是 agentboot 原语的唯一设计文档。
>
> 目标：把 agentboot 的原语理清，做成类似 server 的运行时；支持 Claude Code，以后能接入别的
> agent。原语从我们自己的实际使用中总结，不照搬外部协议，并能覆盖 `/btw`、`/next`、skill
> 这类功能和以后可能加的功能。
>
> 相关：[agentboot-refactor.md](./agentboot-refactor.md)、
> [agentboot-live-control.md](./agentboot-live-control.md)（插入、在线改模型和模式）、
> [slash-commands.md](./slash-commands.md)（`/compact`、上下文用量、`/btw`）、
> [claude-code-session.md](./claude-code-session.md)、
> [composer-skills.md](./composer-skills.md)、
> `projects/.design/worker-loop.md`、`projects/.design/thread-liveness.md`（#3062）、
> `projects/.design/next-prompt-suggestions.md`（#3076）、
> `projects/.design/automation-settings.md`（#3060）。

## 0 结论

- **七个原语**：会话、消息、控制、事件、提问、状态、工具（§2）。我们和 agent
  之间来往的一切都落在这七样上。用 15 个真实场景、一批难例、三家 agent
  （Claude Code、Codex app-server、ACP agent）验证过：七个原语一个都删不掉，也
  没有哪个场景需要第八个（§3）。
- **命令（`/btw`、`/compact`、skill）不是原语**，而是用户输入的语法：宿主把一行字
  翻译成一条消息或一个控制，agent 永远看不到 `/xxx`。
- **新功能 = 新的一"种"控制或事件**，不加新原语（§4）。控制和事件都分种类，
  有的种类每个 agent 必须支持，有的是可选的，会话说明自己支持哪些。
- **存不存、怎么传、怎么编号是实现问题**，不属于原语（§6）。
- 迁移前最大的问题是 `agentboot/engine` 依赖 Claude 的消息类型，Projects 通过字符串、
  settings 文件、内置工具名认识 Claude；审批在 engine 和 Projects 各有一份。P1–P3b
  已解决这几处，代码也已按原语分文件（§7）。

## 1 使用场景

| # | 场景 | 怎么流转 |
|---|---|---|
| 1 | 让它干活 | 用户输入 → **消息** → agent 不断产出**事件**（回复、调 Bash）→ **状态**由干活中变成空闲 |
| 2 | 干到一半补一句 | 用户输入 → **消息**（插入当前轮）→ 回执：已插入，或已排到下一轮 |
| 3 | 叫停 | Stop 按钮或 `/stop` → **控制**（interrupt）→ **事件**"本轮停止" → **状态**变空闲 |
| 4 | 它要删文件，需要批准 | agent 发**提问**（审批）→ 网页卡片或 IM 按钮 → 人点批准，或超时自动回答 → 它继续 |
| 5 | 顺便问一句 | `/btw 进度如何` → **控制**（侧问）→ 直接返回答案，不进对话 |
| 6 | 猜下一句 | 一轮结束 → **事件**（下一句建议）→ 输入框出现灰字 → 用户按 Tab → **消息** |
| 7 | 起了个 dev server 在后台跑 | **事件**（任务开始）→ **状态**"1 个任务在跑" → 任务结束 → agent **自己开一轮**跟进（只有事件，没有我们的消息） |
| 8 | 开 PR、向协调者汇报 | agent 调**工具**（`create_pr`、`notify_coordinator`）→ 需要时工具发起**提问**（审批）→ 结果回给 agent |
| 9 | 用 skill | `/review` → 模板展开 → **消息** |
| 10 | 每天早上自动跑 | 定时器 → **消息**（来源：定时） |
| 11 | 压缩上下文 | `/compact` → **控制** → **事件**（压缩结果） |
| 12 | 换模型 | 设置里改 → **控制**（set_model）；agent 不能在线改时，重开**会话**并续接 |
| 13 | 刷新页面、断线重连 | 读**事件**历史 ＋ 当前**状态** |
| 14 | 应用重启后接着干 | **会话**续接 |
| 15 | 把终端里的会话导进来 | **会话**导入（fork 出一份） |

每个 use case 都是同一个形状：

```
谁触发 ──▶ 消息 或 控制 ──▶ agent ──▶ 事件 / 提问 / 工具 ──▶（状态跟着变）
                    （全都发生在一个会话里）
```

触发的有三方：**用户**（用户输入：打字、`/命令`、按钮）、**宿主**（定时任务、
自动回答、自动启动线程）、**agent 自己**（后台任务结束后主动开一轮）。所以"用户
输入"只是触发来源之一，属于界面层，不是原语。

## 2 七个原语

| 原语 | 英文 | 方向 | 一句话 | 例子 |
|---|---|---|---|---|
| **会话** | Session | — | 和一个 agent 的一整段对话，id 由我们定 | 一个线程、一个协调者；续接、fork、导入、关闭、交给终端 |
| **消息** | Message | 我们 → agent | 送进对话的一句话 | 插入当前轮 / 下一轮再发、图片和附件、定时任务、skill 展开后的内容 |
| **控制** | Control | 我们 → agent | 让它做事，但不进入对话 | Stop、改模型和权限模式、停某个后台任务、侧问（`/btw`）、压缩（`/compact`） |
| **事件** | Event | agent → 我们 | 会话里发生过的一件事，按顺序记 | 回复、思考、工具调用和结果、用量、本轮结束、agent 自己开了一轮、下一句建议、压缩结果 |
| **提问** | Ask | agent → 我们，等人回答 | agent 卡住，等一个回答才能继续 | 审批、AskUserQuestion、退出计划模式确认 |
| **状态** | State | agent → 我们，只看现在 | 此刻是什么样 | 忙 / 闲、在跑的后台任务、多久没动静、当前模式 |
| **工具** | HostTool | agent → 我们，代码处理 | agent 让我们替它办事 | `notify_coordinator`、决策卡、`send_file`、GitHub、记忆读写 |

按性质分四组：

| 分组 | 原语 | 特点 |
|---|---|---|
| 容器 | 会话 | 装着下面的一切 |
| 交互（有来有回） | 消息、控制（我们 → agent）；提问、工具（agent → 我们） | 发起后要等对方回应 |
| 记录 | 事件 | 已经发生的事，按顺序记 |
| 现状 | 状态 | 此刻怎样，只看最新 |

交互发生后都会在事件里留下记录。提问在时间线上表现为"问了什么"和"答了什么"两条
事件，但它本身是交互：它让 agent 停下，必须等到回答才继续。

### 2.1 每个原语要说清的几点

**会话**
- 开会话时带配置：工作目录、沙箱、模型、权限模式，以及给它哪些**工具**。
- 会话说明这个 agent 支持哪些**可选的控制和事件种类**（§4）。
- 操作：新建、续接、续接中断的那一轮、fork、导入、关闭、释放（交给终端）。
- fork 是会话操作，不是控制：中立启动选项 `ExecutionOptions.ForkFrom`（源会话）/ `ForkAt`（截到源会话的哪条消息），只在新会话第一次启动时带上，源会话只读（PR #3126，`projects/.design/thread-fork.md`）。
- agent 自己的对话 id（例如 Claude 的 `--resume` id）是会话的一个属性，不是会话
  本身：`/clear` 和导入会换掉它，我们的会话 id 不变。
- 子 agent 用原语表达：可以是一个带父会话的会话（由父会话的某次工具调用开启），
  今天在 Claude 上表现为带 `parent` 的事件。不需要新原语。

**消息**
- 内容可以是文字、图片、文件。
- 送法两种：**插入**当前轮（agent 在下一步读到）或**下一轮**再发。
- 送出后有回执，只有五种结果：开了新一轮 / 已插入 / 已排队 / 没送出（agent
  刚好自己开了一轮）/ 被拒。
- 每条消息带来源：用户、宿主（定时、协调者转述）、另一个会话。

**控制**
- 分种类：interrupt、stop_task、set_model、set_permission_mode、side_question、
  compact、context_usage……
- 有的有回答（侧问的答案、上下文用量），有的没有。
- 有的会占用一轮（compact），有的不占（侧问），有的只作用于当前轮（interrupt）。
- agent 不支持在线改的设置，退回到"重开会话并续接"。

**事件**
- 来源有三种：**模型**（回复、思考、发起工具调用）、**agent 运行时**（工具执行
  结果、API 重试、后台任务的进展、本轮结束和用量、压缩结果、自己开了一轮、出错）、
  **宿主**（用户消息被记下、"auto 模式不可用，改用 acceptEdits"这类说明、提问和
  回答的记录、Projects 的决策卡和汇报）。
- 交互（消息、控制、提问、工具）发生后，都会在事件里留下一条记录。
- 每条事件有种类；宿主可以加自己的种类。

**提问**
- 两种：审批（能不能做这件事）、提问（选一个或填一个）。
- 必须得到回答，回答的可以是人、宿主的策略（授权规则），或超时后的自动回答。
- 可以来自 agent 的协议本身（Claude 的 `can_use_tool`），也可以由**工具**在执行
  过程中发起（GitHub 越界操作、`request_permission`）。
- 回答之前一直挂着，断线重连后仍在。

**状态**
- 只看最新值：本轮在不在跑、在跑哪些后台任务、最后一次动静是什么时候、是否在
  等人回答、当前模式和模型。
- 能从事件推出的那部分也单独给出，因为重连时只需要"现在怎样"；有些只能由我们
  算出来（多久没动静）。

**工具**
- 我们提供给 agent 的能力，今天走 MCP（各家 agent 都支持）。
- 在开会话时给出，按会话授权（能力 URL 绑定线程）。
- 和 agent 自带的工具（Bash、Edit，在事件里是工具调用）不同：自带工具在 agent
  那边执行，宿主工具由我们执行。

### 2.2 不是原语的东西

| 东西 | 是什么 |
|---|---|
| 用户输入、命令（`/btw`、`/compact`、`/stop`、skill） | 界面层的语法：宿主把一行字翻译成消息或控制。agent 看不到 `/xxx` |
| skill、自定义命令 | 展开成一条消息 |
| 决策卡、notify / report / cite | 宿主工具 ＋ 本轮最后一段文字 |
| 定时任务、自动启动 | 宿主在合适的时候发一条消息、开一个会话 |
| 自动回答 | 宿主替人回答提问的策略 |
| 输入历史 | 从事件里挑出用户自己发过的消息 |
| 排队、槽位、汇报压住 | 宿主的调度策略 |
| 存不存、编号、传输方式 | 实现（§6） |
| 登录和认证 | 网关和宿主的事，不在 agent 原语里 |

## 3 验证

### 3.1 能不能再少

| 原语 | 能删或合并吗 | 判决 |
|---|---|---|
| 会话 | 不能：续接、fork、导入、换配置都靠它 | 保留 |
| 消息 | 不能 | 保留 |
| 控制 | 能并进消息吗？不能：消息进入对话，控制不进（Stop、侧问） | 保留 |
| 事件 | 不能 | 保留 |
| 提问 | 能并进工具吗？不能：提问由人答，可能等一夜，有自动回答和超时，重连后还在；工具由代码立刻执行。Claude 的审批走协议本身，不经过工具 | 保留；工具可以发起提问 |
| 状态 | 能从事件推出吗？不能全推：多久没动静是我们计时的，进程崩溃后后台任务要由我们清空 | 保留 |
| 工具 | 不能 | 保留 |

### 3.2 够不够用

| 难例 | 落在哪 |
|---|---|
| agent 自己开一轮 | 事件 |
| 消息没送出，因为 agent 刚好自己开了一轮 | 消息的回执 |
| 半夜要审批，没人在线 | 提问 ＋ 自动回答策略 |
| 进程中途崩溃，重启后接着干 | 事件（出错）→ 会话"续接中断的那一轮" |
| 子 agent | 带父会话的会话，或带 parent 的事件 |
| 协调者和线程互相发话 | 工具 → 另一个会话的消息 |
| 退出计划模式需要确认 | 提问 |
| 撤回排队中的消息 | 消息（撤回尚未送出的） |
| 回退到某一步（rewind） | 控制 |
| 设置不能在线改 | 控制失败 → 会话重开并续接 |
| 图片、附件 | 消息的内容 |
| 文字边生成边显示 | 事件（片段） |
| 成本上限 | 事件（用量）＋ 控制（停） |

### 3.3 换 agent 能不能对上

| 原语 | Claude Code | Codex app-server | Gemini 等 ACP agent |
|---|---|---|---|
| 会话 | `--session-id` / `--resume` / `--fork-session` | `thread/start`、`thread/resume`、`thread/fork` | `session/new`、`session/resume`、`session/close` |
| 消息 | stdin 写 user 消息；轮中写入即插入 | `turn/start`；插入是 `turn/steer` | `session/prompt`（v2：任何时候都接收，插入后返回） |
| 控制 | `interrupt`、`stop_task`、`set_model`、`set_permission_mode`、`side_question`、`get_context_usage` | `turn/interrupt` | `session/cancel`、`session/set_mode`、配置项 |
| 事件 | stream-json | `item/*`、`turn/completed` | `session/update` |
| 提问 | `can_use_tool`（含 AskUserQuestion） | 审批请求 | `session/request_permission`、`elicitation/create` |
| 状态 | 我们从输出推出 | 部分 | v2 `state_update`（含后台列表） |
| 工具 | MCP | MCP | MCP；ACP 的 `fs/*`、`terminal/*` 也是宿主提供的工具 |

三家都能对上，没有哪家需要第八个原语。ACP 的事实取自 agentclientprotocol.com
（2026-12-09），Codex 的取自 agentboot-live-control.md §3 和 agentboot-refactor.md
§12；接入前要重新核实。

### 3.4 以后可能加的功能

| 功能 | 怎么落 |
|---|---|
| 工作流 / 流水线运行 | 后台任务（类型 workflow，可嵌套）＋ 事件；中途要人参与时是提问 |
| 计划模式 | 控制（切模式）＋ 事件（当前计划）＋ 提问（确认计划） |
| 检查点和回退 | 事件（检查点）＋ 控制（rewind 到某条消息）；要求事件带稳定的消息 id |
| 多 agent 交接 | 会话 fork 或新开会话 ＋ 一条消息；由谁接手是宿主策略 |
| 记忆读写 | 工具 ＋ 开会话时的配置 |
| 定时 / cron 回合 | 宿主定时发消息 |
| IM 原生按钮、快捷回复 | 提问和下一句建议在 IM 上的渲染；按钮按下是回答提问或发一条消息 |
| 语音和图片 | 消息内容（图片、音频）；语音转文字和朗读是宿主的事 |
| 成本和额度控制 | 开轮前由宿主拦；轮中看用量事件，超了发控制 |
| agent 之间发消息 | 工具 → 另一个会话的消息（带来源，不用 agent 原生的跨会话消息） |
| 表单式提问 | 提问（带格式） |
| 重新加载 skill / 插件 | 控制 |
| 会话改名 | 控制 ＋ 状态 |

全部落在七个原语里。其中两条对实现提出了要求，越早定越好：**消息内容支持图片和
文件**；**事件带稳定的消息 id**。

## 4 新功能怎么加

规则：**控制和事件都分种类。有的种类每个 agent 必须支持，有的可选；会话说明它
支持哪些。**

加一个像 `/btw` 这样的功能，三步：

1. 定义一种新的控制或事件：名字、参数、返回、是否占用一轮。
2. 在 agent 的适配层实现它（Claude 怎么做，Codex 怎么做；做不到就不声明）。
3. 需要用户入口时，在命令表里加一个 `/xxx` 指向它。web 和 IM 共用一张命令表。

会话不支持某种控制时，命令隐藏或显示为不可用，并说明原因；能退回的就退回
（插入 → 下一轮；在线改设置 → 重开并续接）。

现有功能对照：

| 命令 / 入口 | 对应 | 必须还是可选 |
|---|---|---|
| `/stop`、Stop 按钮 | 控制：interrupt | 必须 |
| `/yolo`、模式选择 | 控制：set_permission_mode | 可选（不支持就重开会话） |
| `/btw` | 控制：side_question，返回答案 | 可选 |
| `/compact` | 控制：compact（占用一轮）→ 事件：压缩结果 | 可选 |
| 下一句建议（设置里开） | 事件：prompt_suggestion（开会话时打开） | 可选 |
| 停某个后台任务 | 控制：stop_task | 可选 |
| `/review` 等 skill | 一条消息 | — |

代码里，对外的清单是 `agentboot.Support`（`Controls`、`Insert`、`Events`），由
`AgentService.Support` 给出，种类是 `ControlKind` 和事件种类（`agentboot/control.go`）。
adapter 内部仍用 transport 上的一组可选接口实现（`MidTurnInputEncoder`、
`SideQuestionReader`、`Compactor` 等），没有对应能力时返回 `Err…Unsupported`。
web 和 IM 共用的命令表在 `remote/agent`。

## 5 Claude Code 作为第一个适配

| 原语 | 今天的 Claude 实现 |
|---|---|
| 会话 | `--session-id` / `--resume`；`NoInitialTurn`；续接中断的那一轮（中立选项 `ResumeInterruptedTurn`，adapter 写成 `CLAUDE_CODE_RESUME_INTERRUPTED_TURN`）；fork（中立选项 `ForkFrom` / `ForkAt`，adapter 写成 `--resume <ForkFrom> --resume-session-at <ForkAt> --fork-session --session-id <新 id>`）；会话配置 `SessionConfig` 由 adapter 写成 settings 文件；`claude/session` 读写和复制会话文件 |
| 消息 | stream-json user 消息；轮中写入即插入（`MidTurnInputEncoder`） |
| 控制 | `interrupt`、`stop_task`、`set_model`、`set_permission_mode`、`apply_flag_settings`、`get_context_usage`、`side_question`、`control_cancel_request`；`/compact` 作为一轮 |
| 事件 | 累加器 ＋ 转换器（Claude 消息 → transcript 条目） |
| 提问 | `can_use_tool` ↔ `ApprovalResponse` / `AskResponse` |
| 状态 | 我们从输出推出：本轮、后台任务（`background_tasks_changed`）、活性时钟 |
| 工具 | `--mcp-config`（Projects MCP 服务的能力 URL）；按工具组（`ToolGroup`）关掉自带工具，adapter 换成 Claude 的工具名 |

第二个 agent 能跑 Projects 线程的最低要求：会话（新建 ＋ 续接）、消息、事件（回复、
工具调用和结果、用量、出错）、提问（或声明"从不提问"）、interrupt、工具（MCP）。
其余都可降级。

## 6 服务化：要定的实现细节

这些都不是原语，是把原语做成服务时要定的事。

- **编号**：会话 id 由我们定；每一轮、每条消息由服务端编号；提问用 agent 的 id
  加会话前缀；事件在会话内有一个递增序号，客户端只依赖它排序。消息可以带一个
  去重键，重试时不会插入两次（"结果未知的输入绝不静默重放"）。
- **存储**：agent 持有它自己的对话（Claude 的 JSONL、任务输出文件）；服务端持有
  会话记录、事件、排队的消息、挂着的提问；宿主持有产品相关的一切（线程、卡片、
  汇报、设置）。Projects 继续用 `thread_events` 做事件的存储。服务端从不把事件
  回放给 agent：进程重启后的连续性靠 agent 自己续接；续接不了就关闭会话并说明
  原因。哪些事件要存、哪些只推给页面（比如下一句建议），是存储层的规则。
- **重连**：订阅时带上"读到第几条"，先给当前状态（含挂着的提问和排队的消息），
  再补之后的事件，再接实时的。
- **背压**：agent 的输出始终全速读入（读慢了会把 CLI 卡住，Conductor 就是为此而
  存在）；慢的订阅者被断开，凭序号重连，事件日志就是缓冲。
- **错误**：用错误码而不是字符串。现有的哨兵错误一一对应：`busy`、`no_turn`、
  `not_insertable`（附原因）、`unsupported`（附种类）、`rejected`（附 agent 的话）、
  `unknown_request`、`session_closed`、`not_sent`、`timeout`。一轮的结果单独给：
  完成、停止、失败、没送出、没启动。
- **版本**：一个核心协议版本号；控制和事件的每个种类有自己的版本；不认识的事件
  种类可以忽略。agent 二进制的版本差异由适配层处理，体现在"支持哪些种类"里。
- **传输**：先保持进程内 Go API（Projects 和 IM 都在同一个进程里）；类型都设计成
  可 JSON 序列化，以后加 HTTP ＋ SSE 只是一层绑定（Projects 的实时更新本来就走
  SSE）；JSON-RPC over stdio 只在要桥接 ACP 时才需要。
- **外部协议只作参照**：ACP v2 走到了和我们相同的几处结论（工作中也接收消息、
  agent 自己开始工作、后台列表快照、压缩作为一条记录），说明原语方向是对的；我们
  有而它没有的是侧问、下一句建议、插入和排队的区分、活性时钟、宿主工具的信任
  标记。以后若要接入 ACP agent，写一个通用的 ACP 适配即可。

## 7 迁移

迁移前的问题（P1–P3b 已解决，留作基线）：
- `agentboot/engine` 依赖 Claude 的消息类型：转换器在 engine 里，按 Claude 的消息类型分支，
  并直接写 Claude 的环境变量。
- Projects 通过事件名字符串、`settings.json` 内容、环境变量、内置工具名和会话文件认识 Claude。
- 审批有两份：engine 的 `webPrompter` 和 `Engine.Respond` 在生产中没人用，Projects 的
  `threadPrompter` 另做了一套（持久化、策略、超时自动回答）。
- 线程队列和协调者的输入已在 Projects 里统一为一个回合循环、一张表（`coordinator_inputs`，
  即 worker inputs 账本），这里不再有重复。
- 目前只有 Projects 在使用这套运行时；IM 通过 Projects 线程接入。

每步都不改用户可见行为，除非另行说明。

| 阶段 | 做什么 | 状态 |
|---|---|---|
| **P1** | engine 不再依赖 Claude：中立的事件类型（`agentboot/transcript`）；Claude 转换器移到 `agentboot/claude`（`Transcriber`）；续接中断的那一轮改为中立选项 `ResumeInterruptedTurn`。先用 golden 文件锁住现有输出 | 已实现（PR #3090） |
| **P2** | 控制和事件的种类（`ControlKind`、可选事件），agent 报告自己支持哪些（`Support`）；engine 在侧问前先看支持情况，不为不支持的 agent 打开进程；web 和 IM 共用 `remote/agent` 的命令表 | 已实现（PR #3090） |
| **P3** | 提问下沉到 engine：每个会话一本提问簿（打开、回答、到点自动回答、重新计时、重启时暂停、随回合过期），宿主通过 `AskHost` 显示和保存卡片；Projects 的 `threadPrompter` 只留策略；engine 自己的默认提问也跑在上面，取代 `webPrompter` | 已实现（PR #3090） |
| **P3b** | 中立的会话配置 `SessionConfig`，由 Claude 适配层写成 settings 文件；协调者的工具限制改为 `ToolsOff`、`HostToolsAllowed`、`EagerHostTools`。settings 文件和协调者命令行的 golden 文件逐字节不变 | 已实现（PR #3090） |
| **R1** | 代码按原语分文件：根包和 engine 各一个 `session.go`、`control.go`、`ask.go`、`event.go`（根包另有 `tool.go`，engine 另有 `message.go`、`state.go`），不改名、不改行为 | 已实现（PR #3104，叠在 #3090 上） |
| **R2** | 状态原语一次读出：`Engine.State(id)` 返回 `Busy`、`CanRetry`、`AwaitingInput`、`Injectable`、`LastActivity`、`Tasks`；原有六个单项读取保留，作为它的视图。同一 PR 修了活性时钟的一个竞态：审批一回答，"等人"计数先撤、活动后记，空档里看门狗会取消刚被回答的那一轮；现在两步在同一把锁里完成 | 已实现（PR #3105，叠在 #3104 上） |
| P4 | HTTP ＋ SSE 绑定（等到有进程外的使用者） | 未开始 |
| P5 | 第二个 agent：Codex app-server 适配（先探测） | 未开始 |
| P6 | 可选：通用 ACP 适配 | 未开始 |

与计划的差别：
- P3 原计划的"消息队列下沉"不需要做：队列已经统一（见上），存储按 §6 归宿主。事件序号和订阅
  也没有做：目前唯一的宿主 Projects 用自己的 `thread_events` 排序和推送，等 P4 有进程外的
  订阅者时再加。消息的回执仍由现有接口表达：`Start` 是否开轮、`Inject` 的错误（能否插入、
  为什么）、`TurnEnd.NotSent`。
- §2.1 的状态还包括"当前模式和模型"，`Engine.State` 暂未给出：engine 只在启动参数里知道
  它们，宿主自己持有设置。等 P4 需要推送完整状态时再加。
- 仍留在 Projects 里的 Claude 知识，不在 P1–P3b 范围：沙箱里挂载的 Claude 配置目录
  （`sandbox.go`）、按事件名字符串读后台任务（`transcript.go`、`db/subagents.go`）、按 Bash
  命令和 AskUserQuestion 结构做的审批策略、导入终端会话时自己解析 Claude 的会话文件。

风险（按先后）：
1. **回合竞态的规则退化**（agent 自己开的一轮、没送出、接管、结算顺序）：最微妙的
   代码，出过三次事故。只搬代码不改规则；每步都要过 Projects 的 worker 一致性测试
   和 `-cpu 1,2` 测试。
2. **Claude 输出格式漂移**：集中在适配层一处处理。
3. **P3 双写**（运行时事件和 `thread_events`）：让事件日志成为 `Store` 的一个实现，
   Projects 用自己的那个。
4. **在没有第二个 agent 前过度抽象**：P5 的 Codex 适配是真正的检验，它用不上的
   就删掉。

## 8 决定与待定

已定（2026-12-09）：
1. 原语是七个：会话 Session、消息 Message、控制 Control、事件 Event、提问 Ask、状态 State、
   工具 HostTool；分为容器、交互、记录、现状四组（§2）。
2. 命令和 skill 属于用户输入，不是原语；不单独定义"扩展"和"能力"，新功能就是新的一种控制
   或事件，会话说明支持哪些（§4）。
3. 存储、编号、传输是实现，不是原语（§6）。
4. 登录和认证不属于原语；子 agent 用现有原语表达。
5. 命名：agent 的输出统一叫 Event，代码里的 `MessageEvent` 以后改名；`ApprovalRequestEvent`、
   `AskRequestEvent` 以后归到 Ask 之下（R1 已把它们移到 `agentboot/ask.go`，名字未改；
   改名会动公开 API，先问）。
6. 先做进程内的 P1–P3b，在一个 PR（#3090）里完整实现，不拆分。
7. 代码按原语整理，分步叠在 #3090 上（R1、R2…）；每一步若改公开 API，先问。
8. 状态原语：加 `Engine.State` 作为一次读出的快照，保留六个单项读取（2026-12-10）。Projects
   目前没有对同一 engine、同一会话读多项的地方（协调者线程的 `Running` 用另一个 engine），
   所以暂不改调用方。

待定：
- P4–P6 的先后：第二个 agent 先接 Codex 还是先做通用 ACP 适配。

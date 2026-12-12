# AgentBoot 原语：agent 运行时的七个原语与服务化

> 状态：**原语已定**（2026-12-09）；P1–P3b、按原语整理代码的 R1–R2 已实现，P4–P6 未开始（§7）；会话常驻化（§9）已定方向，R3–R7 已实现，R8 待做。本文是 agentboot 原语的唯一设计文档。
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
> `projects/.design/worker-loop.md`、`projects/.design/thread-liveness.md`、
> `projects/.design/next-prompt-suggestions.md`、
> `projects/.design/automation-settings.md`。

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
| 会话 | `--session-id` / `--resume`；`NoInitialTurn`；续接中断的那一轮（中立选项 `ResumeInterruptedTurn`，adapter 写成 `CLAUDE_CODE_RESUME_INTERRUPTED_TURN`）；会话配置 `SessionConfig` 由 adapter 写成 settings 文件；`claude/session` 读写和复制会话文件 |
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
| **P1** | engine 不再依赖 Claude：中立的事件类型（`agentboot/transcript`）；Claude 转换器移到 `agentboot/claude`（`Transcriber`）；续接中断的那一轮改为中立选项 `ResumeInterruptedTurn`。先用 golden 文件锁住现有输出 | 已实现 |
| **P2** | 控制和事件的种类（`ControlKind`、可选事件），agent 报告自己支持哪些（`Support`）；engine 在侧问前先看支持情况，不为不支持的 agent 打开进程；web 和 IM 共用 `remote/agent` 的命令表 | 已实现 |
| **P3** | 提问下沉到 engine：每个会话一本提问簿（打开、回答、到点自动回答、重新计时、重启时暂停、随回合过期），宿主通过 `AskHost` 显示和保存卡片；Projects 的 `threadPrompter` 只留策略；engine 自己的默认提问也跑在上面，取代 `webPrompter` | 已实现 |
| **P3b** | 中立的会话配置 `SessionConfig`，由 Claude 适配层写成 settings 文件；协调者的工具限制改为 `ToolsOff`、`HostToolsAllowed`、`EagerHostTools`。settings 文件和协调者命令行的 golden 文件逐字节不变 | 已实现 |
| **R1** | 代码按原语分文件：根包和 engine 各一个 `session.go`、`control.go`、`ask.go`、`event.go`（根包另有 `tool.go`，engine 另有 `message.go`、`state.go`），不改名、不改行为 | 已实现 |
| **R2** | 状态原语一次读出：`Engine.State(id)` 返回 `Busy`、`CanRetry`、`AwaitingInput`、`Injectable`、`LastActivity`、`Tasks`；原有六个单项读取保留，作为它的视图。同时修了活性时钟的一个竞态：审批一回答，"等人"计数先撤、活动后记，空档里看门狗会取消刚被回答的那一轮；现在两步在同一把锁里完成 | 已实现 |
| **R3** | 一个进程一条记录：进程启动时的设置（模型、模式、已推送的权限规则）并入常驻进程的记录，随进程生灭；"为一轮打开"和"不开轮打开"共用一个启动函数。不改公开 API、不改行为（§9） | 已实现 |
| P4 | HTTP ＋ SSE 绑定（等到有进程外的使用者） | 未开始 |
| P5 | 第二个 agent：Codex app-server 适配（先探测） | 未开始 |
| P6 | 可选：通用 ACP 适配 | 未开始 |

与计划的差别：
- P3 原计划的"消息队列下沉"不需要做：队列已经统一（见上），存储按 §6 归宿主。事件序号和订阅
  也没有做：目前唯一的宿主 Projects 用自己的 `thread_events` 排序和推送，等 P4 有进程外的
  订阅者时再加。消息的回执仍由现有接口表达：`Start` 是否开轮、`Inject` 的错误（能否插入、
  为什么）、`TurnEnd.NotSent`。
- §2.1 的状态还包括"当前模式和模型"：`Engine.State` 的 `Mode`、`Model` 给出进程正在用的
  （启动时的，加上之后在线改过的），没有进程时为空；宿主仍自己持有设置（§9.5 R5–R7）。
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
6. 先做进程内的 P1–P3b，一次完整实现，不拆分。
7. 代码按原语整理，分步做（R1、R2…）；每一步若改公开 API，先问。
8. 状态原语：加 `Engine.State` 作为一次读出的快照，保留六个单项读取（2026-12-10）。Projects
   读线程状态统一经 `Threads.stateOf`（按线程选 engine：协调者线程用协调者的），一处要读几项
   时只读一次（是否在跑和多久没动静、能否插入和后台任务数）。`State` 要拿提问簿的锁，而
   engine 调 `AskHost.AskOpened` 时正持有这把锁，所以 `AskOpened` 里不能读 `State`。
9. 会话常驻化：一个会话就是一个可寻址的常驻进程，按 §9 的生命周期管理；进程的记录随进程
   生灭（R3）。之后每一步若改公开 API 或用户可见行为，先问（2026-12-11）。

待定：
- P4–P6 的先后：第二个 agent 先接 Codex 还是先做通用 ACP 适配。
- Projects 和 IM 何时用上 `Engine.Open`（打开休眠线程时预热）和 `State.Process`（显示进程状态）。

## 9 会话常驻化：把 Claude 当成服务

### 9.1 现状和缺口

有进程池时，每个会话已经有一个常驻的 Claude 进程：一个读者从进程启动读到进程退出，轮与轮
之间的后台任务进展、agent 自己开的一轮、轮中插入、在线控制（interrupt、stop_task、
set_model、set_permission_mode、apply_flag_settings、side_question）都走这个进程；空闲
65 分钟或池满时回收，下一条消息用 `--resume` 续接。所以不是"每轮起一个 CLI"，而是半个
服务。缺的是这几样：

1. **只能被一条消息唤起**：除了侧问，没有"打开会话但不开轮"的入口，第一轮总要付启动的时间。
2. **进程的状态看不见**：状态原语只有"本轮忙不忙"，没有"进程在不在、在启动、空闲、等人、
   关闭中"；空闲回收和轮间崩溃都只在内部清理，宿主和用户不知道。
3. **轮次边界靠我们推断**：从 `result`、`system/init` 和 Conductor 的规则推出"agent 自己开了
   一轮""这一轮结束了"，这正是 §7 风险 1 里出过事故的代码。
4. **两条执行路径**：池满或打开失败时退回一次性进程，后台任务随轮结束、不能插入，表现不同
   却没有标出来。
5. **进程的记录分散**：读者、启动时的设置、池里的条目各存一处，靠会话 id 对齐（R3 已合并前两处）。

### 9.2 Claude Code 自己能做到什么

CLI 2.1.337 实测（流式 JSON 输入输出、stdin 一直开着；记录在
`agentboot/claude/ref/live-control.md`）：

- 不发消息时进程不输出、不退出；`system/init` 要到第一条消息才出现。
- `initialize` 控制请求在任何一轮之前就能回答，可重复调用：pid、`session_state`
  （`idle`/`running`）、当前权限模式、版本、模型和命令清单。
- 设置环境变量 `CLAUDE_CODE_EMIT_SESSION_STATE_EVENTS=1` 后，CLI 自己发
  `system/session_state_changed`：收到消息 `running`，等审批 `requires_action`，答完回到
  `running`，一轮结束（含被 interrupt）`idle`。CLI 说明 `idle` 在压住的结果放出、后台 agent
  结束之后才发，是权威的"一轮结束"。
- 空闲时 interrupt 无副作用；`end_session` 会中止在跑的一轮然后退出（退出码 1）。

### 9.3 决定

1. **会话 = 一个常驻进程，生命周期是状态原语的一部分**：

   ```
   无进程 ──打开──▶ 启动中 ──▶ 空闲 ⇄ 运行 ⇄ 等人
      ▲                          │
      └──── 关闭 / 回收 / 崩溃 ◀──┘   （下一次使用时用 --resume 续接）
   ```

   每次转移在事件里留一条记录，宿主读状态就知道"现在怎样"。理由：重连和多端只需要读状态；
   回收和崩溃对用户应该是可解释的，而不是一次莫名的变慢。

2. **各操作落在已有原语上，不加原语**：

   | 操作 | 原语 | 说明 |
   |---|---|---|
   | 打开 / 预热 / 接上 | 会话 | 不开轮打开（今天侧问用的路径）；接上 = 读状态 ＋ 订阅事件 |
   | 发消息 | 消息 | 回执五种不变；进程常驻时轮中消息总能插入 |
   | 控制 | 控制 | 不变；空闲时也能发 |
   | 提问 | 提问 | 不变，engine 的提问簿 |
   | 事件 | 事件 | 读者贯穿进程寿命，已是如此 |
   | 状态 | 状态 | 加进程生命周期、当前模式和模型 |
   | 空闲回收 / 关闭 | 会话（关闭） | 宿主的池策略；关闭仍是关 stdin 加宽限，不用 `end_session` |
   | 崩溃 / 重启 | 事件（出错）＋ 会话（续接） | 轮中崩溃已能续接中断的那一轮；轮间崩溃补一条事件 |

3. **进程状态以 CLI 自报为准，推断作后备**：适配层打开 `session_state_changed`，把它和
   `initialize` 转成中立的进程状态；旧版本 CLI 没有这个事件时退回今天的推断。先只观测、
   和推断对照，确认一致后再让 engine 以它判轮次结束。理由：把最容易出错的竞态交给 CLI
   自己的状态机；分两步是因为它在 CLI 里标为 internal，可能变。

   对照的规则（R4）：CLI 在一轮的 `system/init` 之前报 running、在审批请求之前报等人，
   所以这两种留到下一条事件处理完再比；idle 在本轮结果之后，立刻比。宿主刚发出、CLI 还没
   读到（还没报 running）的消息，不算 idle 的反例。`initialize` 写在第一条消息之前，CLI
   按顺序读输入，通常答"空闲"；续接中断的那一轮时 CLI 启动就开始重放，可能答"运行"。它只记
   日志，不参与对照。适配层的接口暂不公开（根包里是
   未导出的接口），等 R8 决定采用后再定。

   CLI 的 idle 和我们按结果判的轮次结束并不总在一起（CLI 2.1.337）：后台 agent 还在跑时，
   CLI 发了结果却一直是 running，直到那个 agent 结束、它的跟进轮也结束才报 idle；最后一句
   回复之后才读到的消息，会紧接着再跑一轮，两次结果之后只有一个 idle。这两种情况里没有状态
   报告夹在中间，上面的逐条对照看不到，所以另外计数（R4b）：每个"结果之后 CLI 还没 idle"的
   区间，到 idle 时按"中间有后台动静"（background）、"只是又开了一轮"（queued）或"马上就
   idle"分别计数，记下区间长短；R8 用这些数字决定轮次结束以谁为准。

4. **一个进程一条记录**：读者、启动设置、之后在线改过的模型和模式，都挂在常驻进程的记录上，
   随进程生灭；打开进程只有一个函数。理由：进程是服务的单位，状态和清理都该跟着它走（R3）。

5. **常驻为主，一次性只作降级**：保留一次性路径（没有池的宿主、池满、打开失败），但在状态里
   标出"这一轮是一次性跑的"。不删它，因为命令行这类一次性调用仍要用。

6. **池的策略不变**：LRU 加空闲回收，默认 65 分钟（略长于一小时的缓存 TTL），协调者由
   `Hold` 保住。变的只是回收和崩溃会被看见。

不采用：
- Claude Code 的 remote-control / bridge / 云端会话：绑定 Anthropic 账号和云端，不中立。
- `--replay-user-messages`：插入的消息由宿主自己记，回放只会重复。
- `end_session`：关 stdin 在各版本都可用，效果相同。
- 每个会话一个系统级守护进程：进程本来就由宿主持有，宿主重启后靠续接恢复已经够用。

### 9.4 Projects 和 IM 得到什么

- **Projects**：线程页能显示进程是空闲、运行、等人还是已休眠；打开一个休眠线程时可以预热，
  第一条消息不再等启动；空闲回收和轮间崩溃在时间线上有一句说明；轮次边界以 CLI 为准后，
  "agent 自己开一轮"和"没送出"的判断更稳。
- **IM（remote）**：IM 聊天本来就是 Projects 线程，同样常驻；用户在 IM 里追加的话在进程常驻时
  直接插入当前轮；`/status` 可以直接回进程状态；审批按钮仍对应提问簿。
- **以后的 P4（HTTP ＋ SSE）**：只是把这套状态和事件暴露出去，进程外的客户端就能接上、断开、
  再接上，进程不受影响。

### 9.5 分步

每步一个小 PR，按顺序叠放。只改 agentboot；宿主（Projects、IM）怎么用这些新接口，不在这里做，另行决定。

| 步 | 做什么 | 性质 |
|---|---|---|
| **R3** | 一个进程一条记录：启动设置并入常驻进程的记录；两条打开路径合成一个启动函数 | 内部，已实现 |
| **R4** | Claude 适配层打开 `CLAUDE_CODE_EMIT_SESSION_STATE_EVENTS`，解析 `session_state_changed`；进程打开时先于第一条消息发一次 `initialize`。常驻会话把 CLI 报的状态和自己推断的对照，一致记 debug、不一致记 info，进程结束时记一条汇总（一致几次、不一致几次）；状态事件不算本轮输出、不往下传，一次性进程直接丢掉 | 内部，已实现 |
| **R5–R7** | 合为一步，只改 agentboot：进程在两轮之间被池回收或自己退出时，engine 在时间线上留一条系统说明（engine 自己关的、本轮里出的不记；预热后从没用过、也不是续接的进程没有对话可续，也不记）；`engine.State` 加 `Process`（none / starting / idle / running / closing）、`Mode`、`Model`、`OneShot`；`Engine.Open` 不开轮打开（预热）一个会话的进程，和侧问共用一条打开路径；`SessionStateEvent` 加 `Closed`、`DuringTurn`，`ConductorHooks` 加 `OnExit`，让 engine 分得清"谁关的、轮中还是轮间" | **公开 API**，用户可见，已实现 |
| **R4b** | 计数结果和 CLI 的 idle 分开的地方：每段区间结束时记一条 `agent stayed running past the turn's result`（`gap_ms`、`turns`、`reason`），进程结束时的汇总行加上 `idle_after_result`、`held_background`、`held_queued`、`held_max_ms`、`held_total_ms`、`idle_lag_max_ms`、`no_idle_at_exit` | 内部，只观测，已实现 |
| R8 | 以 CLI 的 `idle` 判轮次结束，替换 Conductor 的推断；旧版本 CLI 退回推断 | 内部 API 不变，**行为变化**（过 worker 一致性测试和 `-cpu 1,2`） |

S3（消息回执）、S4（提问类型移到根包）、S5（工具）和 P4–P6 不受影响，仍按 §7 和 §8 先问。

# AgentBoot 原语：agent 运行时的七个原语与服务化

> 状态：**原语已定**（2026-12-09，与用户逐条讨论，见 §8）。迁移阶段（§7）的先后顺序仍是提案。
> 本文只是设计，不改产品代码。
>
> 用户的要求：梳理 agentboot 的原语，做成类似 server 的形态；必须支持 Claude
> Code，以后能接入别的 agent；重点在原语设计。用户的方向（m:c5dfb6f4、
> m:36c1f392）：不照抄 ACP，从我们自己的实战中总结原语，并且能覆盖 `/btw`、
> `/next`、skill 这类扩展，以及以后可能加的功能。
>
> 结构：§1 先列 use case；§2 定义七个原语；§3 用三关验证它们；§4 说新功能怎么加；
> §5 对照三家 agent；§6 服务化要定的细节；§7 迁移；§8 决定与待定。附录 A 是现状
> 地图（谁在用 agentboot、Claude 漏到了哪里、哪些重复了），附录 B 是逐个功能的盘点，
> 两者都是写本文时调研的记录。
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
  之间来往的一切都落在这七样上。用 15 个真实的 use case、一批难例、三家 agent
  （Claude Code、Codex app-server、ACP agent）验证过：七个原语一个都删不掉，也
  没有哪个场景需要第八个（§3）。
- **命令（`/btw`、`/compact`、skill）不是原语**，而是用户输入的语法：宿主把一行字
  翻译成一条消息或一个控制，agent 永远看不到 `/xxx`。
- **新功能 = 新的一"种"控制或事件**，不加新原语（§4）。控制和事件都分种类，
  有的种类每个 agent 必须支持，有的是可选的，会话说明自己支持哪些。
- **存不存、怎么传、怎么编号是实现问题**，不属于原语（§6）。
- 现状最大的问题是 `agentboot/engine` 依赖 Claude 的消息类型，Projects 通过字符串、
  settings 文件、内置工具名认识 Claude；审批在 engine 和 Projects 各有一份（附录 A）。
  迁移从这里开始（§7）。

## 1 Use case：我们实际在做的事

| # | Use case | 怎么流转 |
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

今天代码里，"可选"是通过 transport 上的一组可选接口表达的（`MidTurnInputEncoder`、
`SideQuestionReader`、`Compactor` 等），agent 没有对应能力时返回
`Err…Unsupported`。这是实现方式；对外只需要一张"支持哪些种类"的清单。

## 5 Claude Code 作为第一个适配

| 原语 | 今天的 Claude 实现 |
|---|---|
| 会话 | `--session-id` / `--resume`；`NoInitialTurn`；续接中断的那一轮（`CLAUDE_CODE_RESUME_INTERRUPTED_TURN`）；`claude/session` 读写和复制会话文件 |
| 消息 | stream-json user 消息；轮中写入即插入（`MidTurnInputEncoder`） |
| 控制 | `interrupt`、`stop_task`、`set_model`、`set_permission_mode`、`apply_flag_settings`、`get_context_usage`、`side_question`、`control_cancel_request`；`/compact` 作为一轮 |
| 事件 | 累加器 ＋ 转换器（Claude 消息 → transcript 条目） |
| 提问 | `can_use_tool` ↔ `ApprovalResponse` / `AskResponse` |
| 状态 | 我们从输出推出：本轮、后台任务（`background_tasks_changed`）、活性时钟 |
| 工具 | `--mcp-config`（Projects MCP 服务的能力 URL）；禁用会和宿主工具冲突的内置工具 |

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

每步都不改用户可见行为，除非另行说明。

| 阶段 | 做什么 | 估计（猜测） |
|---|---|---|
| **P1** | engine 不再依赖 Claude：中立的事件类型（`agentboot/transcript`）、Claude 转换器移到 `agentboot/claude`、续接中断的那一轮改为中立选项。先写特征测试（golden 文件）锁住现有输出 | 3–5 天 |
| **P2** | 控制和事件种类的清单：会话报告"支持哪些种类"，取代零散的探测（`Injectable`、`--help` 探测）；web 和 IM 共用一张命令表 | 3–5 天 |
| **P3** | 消息和提问下沉到运行时：一个带回执的消息队列（取代 Projects 线程队列和协调者账本两份）；按 Projects `threadPrompter` 的形状做提问存储（取代 engine 里没人用的 `webPrompter`）；事件序号和订阅 | 6–9 天 |
| **P3b** | 中立的会话配置：Projects 不再自己写 Claude 的 `settings.json`、环境变量和禁用的内置工具，交给 Claude 适配层 | 4–6 天 |
| P4 | HTTP ＋ SSE 绑定（等到有进程外的使用者） | 3–5 天 |
| P5 | 第二个 agent：Codex app-server 适配（先探测） | 8–12 天 |
| P6 | 可选：通用 ACP 适配 | 5–8 天 |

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

用户 2026-12-09 在讨论中定下：
1. 原语就是这七个：会话、消息、控制、事件、提问、状态、工具。
2. 命令和 skill 属于用户输入，不是原语；不单独定义"扩展"和"能力"，新功能就是新的
   一种控制或事件，会话说明支持哪些。
3. "存不存"是实现，不是原语。
4. 登录和认证不属于原语；子 agent 用现有原语表达。
5. 提问的英文名用 Ask；它和消息、控制、工具一样属于交互（§2）。

已定的命名与待定：
- **英文命名**：消息用 Message，agent 的输出统一叫 Event（代码里的 `MessageEvent`
  到时改名）。提问用 **Ask**（用户 2026-12-09 选定），代码里的
  `ApprovalRequestEvent` / `AskRequestEvent` 到时归到 Ask 之下。
- **迁移顺序**（§7）：先做进程内的 P1–P3b，再看是否需要 HTTP；第二个 agent 先做
  Codex 还是先做通用 ACP；消息队列和提问存储是否下沉到 agentboot。此前一版文档把
  这些记成了"已决定"，依据是一条自动回答；用户随后说那条回答太快，所以这里恢复为
  提案，等用户确认。
- **P1 的进展**：P1 的四步已在本地分支上完成并通过本地 CI，尚未推送；按上面的
  确认结果决定是否开 PR。

## 附录 A：现状地图（调研记录）

> 写于 2026-12-09，英文保留调研原文。其中的 "core" 指 §2 的七个原语。

### A.1 Layers today

```
 Hosts      Projects: threads, folder sessions, coordinator (Worker loop + Role);
            IM chats reach agents only as Projects workspace threads (remote/agent port)
            tingly-box cc / profile, cli/harness: find the binary, then exec claude themselves
               │ engine.Engine (two instances: threads, coordinator)
 ──────────────┼────────────────────────────────────────────────────────────────────
 agentboot/engine   sessions keyed by id; Start / Inject / Stop / Respond / Restart /
                    Release / Compact / SideQuestion / ContextUsage / StopTask;
                    transcript Entry → host Store; webPrompter or host Prompter;
                    background tasks; activity clock; launch signature + live apply
 agentboot/pool     resident processes: capacity, idle eviction, Hold
 agentboot (root)   AgentService (registry), Agent / PersistentAgent, Runner,
                    ExecutionHandle, PersistentSession, Conductor, StreamEvent,
                    ControlRequest + optional capability interfaces, session_control
 agentboot/claude   Driver (argv, env, settings, discovery), Transport (stream-json,
                    control_request/response), accumulator, Claude message model,
                    claude/session (~/.claude/projects JSONL, copy, "still open")
 process / protocol / history   exec or sandbox, JSONL codec, history reader
```

`agentboot/README.md` lists the public surface. The engine (`agentboot/engine/engine.go`
header) says it "drives Claude Code sessions for a host that shows them on a
page"; it owns no storage, writes to a host `Store` and never reads from it.

### A.2 Lifecycle

| Operation | Today | Notes |
|---|---|---|
| start | `Engine.Start(id, dir, prompt, resume, launch)` → `begin` claims, records the user entry, `SetRunning`, runs the turn on a goroutine (`engine/turn.go:51`) | returns `false` when busy; no error value, the host requeues |
| one-shot | `AgentService.Execute` / `Run` → `ExecutionHandle` | inside the engine only: the fallback when the pool cannot open. No host calls `Run`/`Open`/`Conductor` directly any more (checked 2026-12-09; claude-code-session.md's `@cc` wiring is historical) |
| resident | `AgentService.Open` → `PersistentSession`, `pool.Pool`, `Conductor` reads for the process's life (`engine/resident.go`) | first turn goes through the driver's `InitialInput` |
| resume | `ExecutionOptions{SessionID, Resume}` → `--resume`; `NoInitialTurn` opens idle (side question); `EnvResumeInterruptedTurn` for a turn the app died in (`engine/turn.go:414`) | the agent owns the conversation file; we pin its id |
| fork / import | `claude/session.CopyLocalSession` (new id, rewrites `sessionId`, like `--fork-session`); `Engine.Release` frees a session for a terminal | Claude-file level, not an agent primitive |
| stop | `Engine.Stop` (cancel + `Interrupt` for unsolicited), `PersistentSession.Interrupt` | partial reply and finished tool results kept |
| restart | `Engine.Restart`, `Evict`; launch-signature change → evict + reopen with `--resume` | |
| settle | `TurnEnd{Err, Stopped, NotStarted, NotSent, Unsolicited}` via `OnTurnEnd`; Projects maps it to `outcome` (`projects/internal/project/worker_turn.go`) | NotSent = the agent started its own turn first |
| close | `Engine.Shutdown`, pool idle sweep, `SessionStateEvent{Terminated}` | |

### A.3 Turns and events

- Wire: `protocol.Event` (JSONL) → `AgentTransport.Classify` → Message /
  Control / Terminal → `AccumulateMessage` → `MessageEvent{Raw: claude.*}`.
- `MessageEvent.Raw` is Claude's concrete type, by decision
  (refactor §8: "Claude-honest").
- `engine/convert.go` turns `claude.*` messages into `engine.Entry`:
  `""` (chat), `thinking`, `tool_use`, `tool_result`, `approval_request`/
  `_response`, `ask_request`/`_response`, `task`, `usage`, `compact`,
  `system`, `error`, `prompt_suggestion`. It dedupes tool uses, drops
  replayed assistant messages after compaction, attributes subagent entries
  (`Parent`), tallies usage per API call.
- `Entry` has no id and no sequence: the host Store assigns them (Projects'
  `thread_events`, `projects/internal/db/models.go:363`, kinds `user`, `assistant`,
  `tool_use`, …, `task`, `usage`, `command`, plus host-only kinds
  `decision`, `suggestions`, `report`, `thread_update`, `queued`, `file`).

### A.4 Approvals and questions: two prompter paths

- **Engine prompter** (`engine/prompter.go`, `webPrompter`): records
  `approval_request` in the transcript and blocks until `Engine.Respond`
  (5 min). **No production host uses it**: only agentboot tests do.
- **Host prompter** (`Config.Prompter(id)`): the host answers in place of the
  engine, and every Projects turn uses this path. `threadPrompter`
  (`projects/internal/project/threads.go`) auto-allows Projects MCP tools and
  thread-scoped grants, decides `SendMessage` inline, and turns anything else
  into a persisted `EvApproval`/`EvAsk` card with auto-answer deadlines,
  answered by `Threads.Respond` from web, IM or relay. The same `wait` also
  serves approvals that are not Claude's: GitHub boundary crossings
  (`approval.go`) and the `request_permission` tool. The coordinator's
  `coordinatorPrompter` is static: MCP tools yes, everything else no,
  `AskUserQuestion` refused in favour of `request_decision`. With a host
  prompter, `Engine.Respond`/`AwaitingInput` have nothing to act on.
- Both are wrapped by `autoApprovePrompter` (only `bypassPermissions`) and
  `countingPrompter` (pauses the idle clock while a person is being asked,
  #3062).
- IM: Projects pushes its cards to bound chats through `agent.Outbox.Prompt`
  and takes answers through `agent.Chat.Answer`. Remote's `IMPrompter`
  still implements `agentboot.Prompter`, but nothing passes it to agentboot
  any more (it is used through `Prompt`/`SubmitDecision`): probably vestigial.
- Answer shape: `ApprovalResponse{Approved, UpdatedInput, Reason,
  AddDirectories}`, `AskResponse{…, Response, Selection}`.

### A.5 Background tasks, liveness, suggestions

- Tasks: Claude `system/task_*` and `background_tasks_changed` → `TaskEvent`
  entries; `Engine.BackgroundTasks` (live set), `StopTask`,
  `ReadTaskOutput` (reads Claude's `/tasks/<id>.output` file).
- Liveness (#3062): one activity clock (`engine/activity.go`): process
  output, sent messages and answered approvals refresh it; turns end only
  after `TurnIdleTimeout` of silence; `keepAlive` touches pooled processes
  with live tasks. Projects parks slots and holds reports on the same clock.
- Prompt suggestions (#3076): `ExecutionOptions.PromptSuggestions` →
  `--prompt-suggestions` (probed with `--help`); `PromptSuggestionMessage` →
  `KindPromptSuggestion`; dropped when read inside a later turn.

### A.6 Launch materialisation

`engine.Launch` (a host callback) returns `ExecutionOptions` per turn:
model, effort, permission mode, env (gateway base URL/key), settings path,
MCP config paths (the Projects MCP server's capability URL), allowed /
disallowed tools (CC built-ins that shadow Projects tools), system-prompt
append, `Sandbox` (`process.Sandbox`, bubblewrap today), `Entrypoint`,
`PromptSuggestions`. The engine splits settings into a restart part and a
live part (`launchSignature`, `liveSettings`, `applyLive`).

### A.7 Where Claude leaks and what is duplicated

Gathered by reading the consumers on 2026-12-09 (paths under `projects/internal/project/` unless stated).

**Inside agentboot.** The host-facing `engine` imports `agentboot/claude`:
`engine/convert.go` type-switches on `*claude.AssistantMessage`,
`ToolUseMessage`, `ToolResultMessage`, `SystemMessage` (task subtypes),
`ResultMessage` (usage via `anthropic.Usage`); `engine/turn.go` reads
`claude.SystemSubtypeInit` (`checkInitMode`) and sets
`claude.EnvResumeInterruptedTurn`; `autoApproves` compares to
`"bypassPermissions"`; `TaskOutputFile`/`ReadTaskOutput` know Claude's
`/tasks/<id>.output` path. The neutral layer stops at `Runner`/`Transport`.

**In Projects** (no type-switches on `claude.*`; it switches on
`engine.Kind*`, but knows Claude through strings, files and flags):

| Area | Where | What Projects knows about Claude |
|---|---|---|
| Event names | `transcript.go:203,224`, `projects/internal/db/subagents.go:32,91-103`, `clip.go:33` | `task_notification`, `background_tasks_changed`, `task_started`…; tool names `Agent`, `Task`, `TodoWrite`, `Bash` |
| Session-id sniffing | `coordinator_session.go:127`, `transcript.go:42` | the `"claude code session "` prefix of a system note |
| Question answers | `threads.go:2765` | AskUserQuestion's `updated["answers"]` shape |
| Settings files | `threads.go:910-966,1373,1399`, `library_access.go`, `native_channel.go`, `git_access.go`, `permission_tool.go` | `permissions.allow/deny/ask`, `additionalDirectories`, `autoMemoryDirectory`, `autoMode.*`, `crossSessionInbound` |
| Env | `coordinator_session.go:344`, `sandbox.go:174`, settings handlers | `ENABLE_TOOL_SEARCH`, `CLAUDE_CODE_*`, `CLAUDE_CONFIG_DIR`, `ANTHROPIC_*` |
| Built-in tools | `coordinator_session.go:308,351`, `commands.go:68` | `CronCreate`, `ScheduleWakeup`, `SendMessage`, `ListAgents`, … denied; CC slash commands refused |
| Session files | `local_sessions.go:91`, `sandbox.go:208-245`, `layout.go`, `git.go:151` | parses CC JSONL itself; mounts `~/.claude/projects/<dir>`, `CLAUDE.md`, `.claude/skills|commands|worktrees` |
| Permission modes | `sessions.go:24`, `chat_commands.go:46`, `projects/internal/db/models.go:189` | the six mode strings, `/yolo` = `bypassPermissions` |
| Handoff to a terminal | `launch.go:224-236` | builds `claude --resume <sid> --model --effort` |
| Compaction | `commands.go:474`, `queue.go:128` | spells `/compact` (the engine call itself is neutral) |

**Elsewhere.** `tingly-box cc` (`internal/command/profile_launch.go`) and
`cli/harness/agent_exec.go` use only `claude.FindClaudeCLI`, then build
`--settings`/`--mcp-config` argv and exec `claude` themselves.

**Duplicated primitives.**

| Primitive | Copies |
|---|---|
| Pending approvals/questions | engine `webPrompter` + `Engine.Respond` (unused in production) vs `threadPrompter.wait` (pending map, persisted cards, timers, allow-for-thread memory) |
| Prompter implementations | `webPrompter`, `autoApprovePrompter`, `countingPrompter` (agentboot); `threadPrompter`, `coordinatorPrompter` (Projects); `IMPrompter` (Remote, unwired) |
| Turn outcome / status | engine `Store.SetCompleted/SetFailed/SetInterrupted` are no-ops in both Projects stores; outcome is re-derived from `TurnEnd` (`worker_turn.go`) |
| Usage tally | engine converter tallies per call; Projects `turnTally` tallies again |
| Session ↔ thread id | `sessionOfThread`/`threadOfSession` (`threads.go:458`) |
| Stall / idle | engine `TurnIdleTimeout` vs Projects `CheckStalled` (same clock since #3062, two consumers) |
| CC JSONL parsing | `claude/session` vs `local_sessions.go` |
| Claude settings assembly | three builders in `threads.go`, plus `profile_launch.go`, `cli/harness` |
| Input queue | thread queue vs coordinator ledger (worker-loop.md: being unified) |

**Takeaway.** The duplication is concentrated where the engine offers a
primitive whose shape did not fit the host (approvals: Projects needed
persistence, policy, timers and non-Claude approvals on the same card; turn
status: Projects needed the five-way outcome). §7 (P3) adopts the host's
shape for both instead of keeping the engine's unused one.

## 附录 B：逐个功能的盘点（调研记录）

> 写于讨论之前，英文保留原文。Verdict 一列：**Core** 对应"每个 agent 必须支持的种类"；**Ext** 是当时对"可选种类"的叫法（讨论后不再单独定义"扩展"，见 §4）；**Host** 是宿主功能，不涉及 agent。

Each row: the problem it solved in practice, its contract today, and the
verdict. **Core** = every agent backend must provide it for our hosts to
work. **Ext** = optional capability; hosts degrade when it is absent.
**Host** = lives entirely above the agent runtime (no agent involvement).

### B.1 Session and turn

| Primitive | Problem it solved | Contract today | Verdict |
|---|---|---|---|
| Session with a pinned id, resumable | per-message CLI startup cost (claude-code-session.md §1); "session file in use" races | engine keyed by our id; `SessionID` + `Resume`; pool keeps one process per id | **Core** (Session) |
| Turn start / busy / requeue | messages lost or doubled when a turn was running | `Start` returns false if busy; host requeues | **Core** (Turn) |
| NotSent / unsolicited turns | coordinator stuck "interrupted/busy" (#2965/#2966): Claude starts its own turn after a background task, and our message never went in | `TurnStartEvent{Unsolicited}`, `TurnEnd.NotSent`, `OnUnsolicitedTurn` | **Core**: the agent may start work by itself |
| Stop / interrupt | users need to stop without losing the partial reply | `Stop` → cancel + `Interrupt`; turn ends `Stopped` | **Core** |
| Restart / evict / release | settings changes ignored by a resident process; terminal takeover of a session | `Restart`, `Evict`, `Release` (refuses while busy or tasks live) | **Core** (Session close/reopen) |
| Resume an interrupted turn after app restart | work silently lost or replayed twice | `EnvResumeInterruptedTurn`; host never replays an input whose result is unknown (`uncertain`) | Core rule: **never silently replay**; mechanism is Ext |
| Retry | failed turns | `Retry` (engine remembers last prompt) | Host |

### B.2 Input into a running conversation

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| **Insert** (message joins the running turn) | users want to steer without stopping; Claude reads it at its next step | `PersistentSession.Inject`, `Engine.Inject`/`Injectable`; `MidTurnInputEncoder`; `ErrAgentReadsBetweenTurns` | **Core input mode** with a capability flag (`insert` may degrade to `next_turn`) |
| **Next turn** (held / queued chip) | "do this afterwards" | host queue, `EvQueued` (held → sent/removed), survives restart | Core input mode; queue is host |
| Stop-and-send, force-insert of a held message | change course now | `POST …/queue/{qid}/interrupt`, `/insert` | Host composition of Stop + Insert |
| **`/btw` side question** | ask beside the conversation without polluting it or waiting for the turn | `SideQuestionRequest` control (`side_question`), `SideQuestionProvider`, cancel via `ControlCancelRequestEncoder`; never claims a turn; reopens an idle process if needed | **Ext** (control op "beside the turn", ephemeral answer) |
| Attachments | send files and images | stored in the project's uploads dir, path referenced in the prompt text | today Host; message content needs images and files (§3.4) |

### B.3 Session control

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| Live model / permission mode | changing them restarted the process | `SetModel`, `SetPermissionMode`, wait for `control_response`; failure → restart fallback | **Ext** (live) with core fallback "restart with resume" |
| Live settings (permission rules) | GitHub grants without a restart | `ApplySettings` (`apply_flag_settings`, a bag of Claude keys) | Ext; should become `SetPermissionRules` |
| Auto mode unavailable | thread set to auto silently ran default | `checkInitMode`, `modeFallback` → acceptEdits + note | Claude adapter detail |
| `/compact` + context usage | long threads hit the window; users want to see fill | `Engine.Compact`, `CompactEvent`, `ContextUsage`; `Compactor`, `ContextUsageReader` | **Ext** (claims a turn; durable event) |
| `/clear` new session | fresh start keeping the thread | host rotates `SessionID` (`RotateThreadSession`) | Host (Session create) |
| Stop one background task | runaway dev servers | `StopTask` → `stop_task` | Ext (Task) |

### B.4 Output beyond messages

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| Tool call / result, thinking, subagent parent | a readable transcript; subagent output grouped | `Entry` kinds, `Parent` | **Core events** |
| Usage per turn, context fill | cost per thread; Claude's own cost is wrong behind a gateway | `KindUsage` / `TurnUsage` (tokens only) | **Core event** |
| Background tasks + live set | "is it still doing something?" | `TaskEvent`, `BackgroundTasks()` | **Core** (Task), since the agent can keep working after a turn |
| Liveness clock (#3062) | 2 h wall-clock kills of streaming turns; background-only threads never watched | `LastActivity`, `TurnIdleTimeout`, `countingPrompter` | **Core** (Liveness) |
| **`/next` prompt suggestion** (#3076) | the user's next step is often obvious ("run the tests") | launch flag; `KindPromptSuggestion`; ephemeral; dropped if a turn started since | **Ext** (between turns, ephemeral, launch-time, costs a model call) |
| Compaction entity | the transcript lost track of what was summarised | `KindCompact` | Ext event |

### B.5 Approvals, questions, decisions

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| Approval request / answer | tool permission | `ApprovalRequestEvent` → `Respond(ApprovalResponse)` | **Core** (Request) |
| Question (AskUserQuestion) | the model asks the user to choose | `AskRequestEvent` → `AskResponse` | **Core** (Request, kind question) |
| Engine vs host prompter | web needs a pending card; Projects needs policy (grants, auto-answer); the coordinator must deny all but MCP | A.4 | Core: **Request answering is a policy chain** (host policy → timer → human) |
| `AddDirectories` with an approval | the only live way to widen access | `ApprovalResponse.AddDirectories` | Ext (answer extension) |
| Decision cards (`request_decision`) | the coordinator needs a structured choice, with a source (#2728/#2682 mix-up) | Projects MCP tool; answer comes back as a user message with a system-written envelope | **Host** (host tool + card) |
| `request_permission` tool | native permission prompts unreliable under auto mode | Projects MCP tool, executes on approval | Host |
| Auto-answer (#3060) | projects left overnight stalled on questions | host timer over the same Request (`thread_auto_answer`, `coordinator_auto_answer`) | Host policy on a core Request |
| Decision expiry | stale cards | `decision_expiry_hours` | Host |

### B.6 Host-to-agent capabilities (tools) and channels

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| Host tools via MCP | the agent must act through the host (GitHub, send_file, notify) with authorization | `MCPConfigPath` per session, capability URL bound to the thread; `DisallowedTools` for CC built-ins that shadow them | **Core** (tool injection) — MCP is the neutral seam all CLI agents share |
| notify / report / cite | threads need a channel to the coordinator with trust labels; reports must cite the user's words verbatim | `notify_coordinator` tool; report = last text + `NEEDS_INPUT:` trailer; system-attached quotes | Host (on tool injection + turn result) |
| Native cross-session messaging | — | disabled: no trust label, invisible turns (thread-coordinator-channel.md) | rejected; agent-to-agent goes through host tools |

### B.7 Composer-side extensions

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| Skills and the "/" menu (#3067/#3073) | users want `/review`, repo skills | host reads `SKILL.md` (project, repo, home, config), expands the body into the message; reserved names; per-project switches | **Host command** (prompt template); agent sees plain text — which makes it agent-neutral for free |
| Built-in commands `/compact`, `/clear`, `/btw`, IM `/stop`, `/yolo`, … | one vocabulary in web and IM | `parseCommand`, `remote/agent.Commands()` | Host command registry binding to core/ext ops |
| Input history (#3075) | recall earlier messages | pure client, derived from `user` events with web source | Host (needs events to carry `source`) |

### B.8 Scheduling and automation

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| Schedules | recurring prompts | cron row → coordinator input | Host (an Input with `source=schedule`) |
| Auto-start (#3060) | thread-requested threads waited for a click | host switch over proposal cards | Host |
| Held reports | a thread's report arrived while its background work still ran | host holds the report on the liveness clock | Host on core Task + Liveness |
| Slots | project concurrency | host limiter; parked while tasks run | Host |

### B.9 Runtime binding

| Primitive | Problem | Contract | Verdict |
|---|---|---|---|
| Workspace (cwd, worktree, add-dirs) | threads in their own worktrees | `ProjectPath`; host builds worktrees | Core field (Session.workspace); building it is Host |
| Sandbox | untrusted agent | `process.Sandbox` → `sandbox/` runtime (bubblewrap) | Core field; runtime is pluggable already |
| Settings / env | gateway routing, profiles | `Launch` → env, settings file | Agent-specific *launch profile* (Ext per agent) |
| Session history files | list, import, "still open" | `history.SessionReader`, `claude/session` | Ext (agent-owned storage) |

### B.10 What the inventory says

- The **core** is what every row above leans on: a session we name, inputs
  that either start a turn, join one or wait, turns that can also start on
  their own, a typed event stream, requests that block the agent until
  answered, controls, tasks that outlive turns, and one liveness clock.
- Every optional feature we added is one more kind of control or event
  (§4), which is why new features plug in without new primitives.
- Many features people think of as "agent features" are **host features**
  (skills, decision cards, notify/report/cite, schedules, auto-answer,
  auto-start, input history). They need nothing from the agent beyond the
  core plus host tools; a second agent gets them for free. Keep them out of
  the runtime.

# AgentBoot 运行时：七个原语怎么实现

> 状态：已实现（Claude Code 一个适配层）。原语本身的定义、种类和分阶段计划在
> [agentboot-primitives.md](./agentboot-primitives.md)（唯一的原语文档），本文只记实现上的关键决定。
>
> 相关：CLI 实测事实 [`agentboot/claude/ref/live-control.md`](../agentboot/claude/ref/live-control.md)；
> 研究记录 [`.research/mid-turn-injection.md`](../.research/mid-turn-injection.md)、
> [`.research/slash-commands-claude-code.md`](../.research/slash-commands-claude-code.md)；
> 宿主一侧 `projects/.design/` 的 [worker-loop.md](../projects/.design/worker-loop.md)、
> [thread-liveness.md](../projects/.design/thread-liveness.md)、
> [background-tasks.md](../projects/.design/background-tasks.md)、
> [coordinator-session.md](../projects/.design/coordinator-session.md)、
> [next-prompt-suggestions.md](../projects/.design/next-prompt-suggestions.md)、
> [session-commands.md](../projects/.design/session-commands.md)。

## 0 背景

agentboot 让宿主（今天是 Projects，IM 经 Projects 线程接入）用七个原语驱动一个 agent，而不必
认识它。分层自上而下：

| 层 | 包 | 职责 |
|---|---|---|
| 宿主 | `projects/` | 产品：线程、卡片、策略、存储（`thread_events`） |
| Engine | `agentboot/engine` | 一个会话一条记录：轮、常驻进程、提问簿、活性、状态；写宿主的 `Store`，调宿主的 `AskHost` |
| 进程池 | `agentboot/pool` | 每个会话一个常驻进程，LRU 加空闲回收 |
| 中立运行时 | `agentboot`（根包） | `AgentService`、`Runner`、`PersistentSession`、`Conductor`；中立类型（`transcript`、`SessionConfig`、`Support`、提问与应答、错误） |
| 适配层 | `agentboot/claude` | `Driver`（命令行和环境）、`Transport`（分类和编码）、`Transcriber`（Claude 消息 → 中立事件） |
| 进程与协议 | `agentboot/process`、`agentboot/protocol` | 启动进程；stdin、stdout 上的 JSON 行 |

代码按原语分文件：根包和 engine 各有 `session.go`、`control.go`、`ask.go`、`event.go`，根包另有
`tool.go`，engine 另有 `message.go`、`state.go`；`turn.go`、`resident.go`、`activity.go`、
`tasks.go` 是它们下面的机制。

## 1 会话

| 决定 | 理由 |
|---|---|
| **一个会话 = 一个常驻进程**：`Runner.Open` 起一个 `claude -p` 流式 JSON 进程，stdin 一直开着，一轮结束（`TurnCompleteEvent`）进程留着等下一条 | 不用每轮重启 CLI；轮中能插入；轮间的后台任务和 agent 自己开的轮都收得到 |
| 进程的上下文从 `context.Background()` 派生，不用调用方的 ctx | 调用方的 ctx 随一条请求结束，会把进程一起杀掉 |
| **一个读者贯穿进程寿命**（`Conductor`）：本轮的、轮与轮之间的输出都由它读，交给 Sink；agent 自己开的一轮按一轮处理 | 只在宿主的轮里读，轮间输出会积在缓冲里、被当成下一条消息的；同时输出始终全速读入，CLI 不会被卡住 |
| **一个进程一条记录**（`resident`）：读者、启动设置（模型、模式、已推送的权限规则）、是否 engine 自己关的、是否有对话，都挂在这条记录上，随进程生灭；为一轮打开和不开轮打开共用 `startResident` | 进程是服务的单位，状态和清理跟着它走；旧进程的设置不会被当成新进程的 |
| **进程池**（`pool.Pool`）：按会话 id 存，只回收空闲的（LRU 加空闲超时），满了返回 `ErrFull` 而不杀正在跑的轮；`Hold` 让宿主保住某些会话 | 池对 agent 和键都不知情；回收策略属于宿主 |
| 池的默认空闲时长 `pool.DefaultIdleTimeout` 为 30 分钟，池自己不设默认（0 表示不回收）；Projects 线程 30 分钟、协调者 60 分钟，各 10 个进程，协调者另用 `Hold` | 同一次工作里的暂停仍用同一个热进程，又不为每个结束的线程把进程留近一小时；池上限不变，缩短窗口只减少常驻内存 |
| **常驻为主，一次性只作降级**：没池、池满或打开失败时走 `AgentService.Run`；`State.OneShot` 标出 | 没有池的调用（命令行）仍要用；降级时不能插入，后台任务随轮结束 |
| 降级契约：常驻路径返回 `handled=false` 表示什么都没发出，可以改走一次性；`handled=true` 就是最终结果，绝不再用一次性重跑 | 输出已经出现过的轮再跑一次会重复副作用 |
| 打开前先在池里占位（`Reserve`） | 没占到位的进程会在拿了消息和会话 id 之后被关掉，随后的一次性启动被 CLI 拒绝（"Session ID … is already in use"） |
| **启动设置分两类**：`launchSignature` 收进程一旦启动就改不了的（settings 文件除权限规则外的内容、环境、MCP 配置、沙箱、系统提示、入口、下一句建议等）；模型、权限模式、权限规则在线改（§3）。签名变了或在线改失败，就关掉进程，下一轮用 `--resume` 重开 | 绝不在旧设置上跑；能在线改的不重启，重启会结束后台任务 |
| **崩溃**：首轮在任何输出之前失败（启动失败、网络错误），最多自动重试 2 次；轮中崩溃且已有输出，用 `--resume` 加 `CLAUDE_CODE_RESUME_INTERRUPTED_TURN=1`、空提示重开一次，由 CLI 自己续接中断的那一轮；再失败就报错 | 用户的消息绝不重发；中断的工具调用 CLI 不会重跑 |
| 手动重试 `Engine.Retry`：上一轮失败时可用；有过输出就续接中断的那一轮，没有就重发原提示 | 与自动恢复同一规则 |
| 会话不存在（删了、换了机器）时续接失败：用同一条消息开一个新会话，并在时间线上说明 | 什么都没跑过，新开不会重复副作用 |
| **关闭**：先关 stdin，宽限期（`SessionCloseTimeout`，15 秒）后再杀 | 让 CLI 把会话文件写完 |
| `Release` 把进程交出去（给终端）：有轮在跑、有后台任务时拒绝；关进程期间占住会话，不让新轮同时启动 | 两个进程写同一个会话文件会把它写坏 |
| `Open` 不开轮打开（预热）一个会话的进程，和侧问共用打开路径；没池时返回 `ErrNoPool` | 宿主可以在用户要用之前把进程起好 |
| 进程在两轮之间被池回收、或自己退出时，engine 在时间线上留一条系统说明（`ProcessClosedIdleNote`、`ProcessExitedNote`）；engine 自己关的、轮中出的、预热后没用过也不是续接的，不记 | 用户看到下一轮变慢时知道为什么；没有对话的进程没什么可说 |
| `SessionStateEvent` 只在进程结束时发，带 `Closed`（宿主关的）和 `DuringTurn`（有轮在跑）；`ConductorHooks.OnExit` 把它交给 engine | 分得清谁关的、轮中还是轮间，才能决定要不要记说明 |
| **fork 是启动选项**（`ExecutionOptions.ForkFrom` / `ForkAt`），不是控制：新会话第一次启动时由 agent 自己从源会话复制（Claude：`--resume <源> --resume-session-at <消息> --fork-session --session-id <新 id>`），之后像普通会话一样续接 | 源会话只读；新 id 由我们定，事先就知道；截到 `ForkAt`，源会话之后再走的轮不进来；不手工复制会话文件，否则宿主被绑在 agent 的文件格式上，也带不全旁边的文件（子 agent 记录、`tool-results`） |
| 会话配置 `SessionConfig` 中立，由适配层写成 settings 文件（`ConfigRenderer`） | 宿主不认识 Claude 的 settings 格式 |
| `ExecutionOptions.Entrypoint` 写成 `CLAUDE_CODE_ENTRYPOINT`；Projects 传 `tingly-box` | CLI 的 `/resume` 列表会隐藏 `sdk-*` 入口的会话 |

## 2 消息

| 决定 | 理由 |
|---|---|
| `Engine.Start` 开一轮；`Inject`（`PersistentSession.Inject`）把消息写进正在跑的一轮；空闲时 `Inject` 返回 `ErrNoTurnInFlight`，轮中 `Send` 仍返回 `ErrTurnInFlight` | 插入是明确的动作，不放宽轮次规则 |
| "写进去"不等于"读到了"：CLI 在下一次请求模型时才读，也就是当前工具调用返回之后；轮在那之前结束，CLI 把它当成下一轮自己跑 | 实测见 `.research/mid-turn-injection.md`（CLI 2.1.259） |
| agent 能不能插入由适配层声明（`MidTurnInputEncoder`）；不能时返回 `ErrInjectUnsupported`，宿主退回到下一轮再发 | 插入是可选能力 |
| 宿主的消息与 agent 自己开的轮撞上时，消息不送出，回执 `TurnEnd.NotSent`，时间线说明原因 | 结果未知的输入绝不静默重放 |
| 一轮里写进过插入消息时，它的结果之后会话"未定"：`Conductor.RunTurn` 先等 agent 报 idle 或自开一轮（最多 3 秒，`settle.go`），自开了就回 `ErrTurnInFlight` | 实测 2.1.337：轮在读到插入消息前结束（停止）时，CLI 在结果后不报 idle、直接自开一轮处理它；宿主在这个空隙发的消息会被当成那一轮的，回复错位、自己的回复成了无人认领的轮。只在有插入的轮之后等，不改变 R8 |
| `Conductor.RunTurn` 在会话已读到 agent 自开的一轮、而 `Conductor` 还没处理它的开始时回 `ErrTurnInFlight`；Open 的第一轮在 `Await` 之前就结束时，结果留给 `Await` | 两处原来都会让一轮永远等不到结果（前者是 agent 那一轮的开始顶掉了宿主回合，后者是结果没人收） |
| 常驻进程带 `--replay-user-messages`：CLI 接手每条用户消息时回放它，适配层记为 `KindInputRead`（不是新消息） | 唯一能知道插入的消息何时被读到的信号；宿主据此把消息放到实际被处理的位置（`projects/.design/message-order.md`） |
| 进程注册好、开始能接插入的那一刻调 `Config.OnLive` | 页面不必等下一次轮询才知道能插入 |
| 排队、撤回、"插入还是下一轮"由宿主决定（Projects 的 worker inputs 账本） | 存储和调度属于宿主 |

## 3 控制

| 决定 | 理由 |
|---|---|
| Stop = `interrupt` 控制请求，只停当前轮，进程和后台任务都留着；Host 的 Stop 按钮等这一轮结束（最多 15 秒）后返回，绝不为此关进程（要关进程是 Restart 这个显式动作） | 杀进程会连后台任务一起杀；把"停轮"和"关进程"分成两个动作，页面上的 Stop 就不再是杀进程 |
| 配置跟随（`Engine.RefreshConfig`）：宿主重算一次启动参数后交给引擎；模型、模式、权限规则用控制请求立即下发（规则从下一次工具调用起、模式立即、模型从下一轮起），只有新进程才能读到的变化（env、网关、MCP、设置文件的其余内容、系统提示、沙箱）在空闲且没有后台任务时关掉进程（下一轮 `--resume`），否则留给下一轮的签名比较去重启 | 用户在配置页或设置里改的东西应当马上作用到正在跑的会话，而不是等下一轮甚至下次空闲回收；判断"能不能现在重启"的规则与空闲回收一致：有活就不杀 |
| `stop_task` 停一个后台任务，结果从 agent 自己的事件里来 | 与任务的其他事件同路 |
| `set_model`、`set_permission_mode`、`apply_flag_settings` 等 agent 的回答（`ControlTimeout` 10 秒，engine 在线改时 5 秒）；拒绝是 `ControlRejectedError` | 调用方要知道改没改成，改不成就重开进程 |
| 权限规则只增不撤：在线推送的是 settings 里的权限规则，叠在启动时的规则上；启动时就有的规则要到下次重启才能去掉 | CLI 的 `apply_flag_settings` 按顶层键替换、数组与启动时的合并（`live-control.md`） |
| auto 模式不可用（模型不支持或设置关了）时，CLI 不报错而以 default 运行；engine 从每轮的 `system/init` 看出来，改成 `acceptEdits`，在时间线说明一次，并记住这次拒绝 | default 模式每次编辑都问人；改成最接近又不每次问的模式 |
| 放宽目录只能随一次审批（`ApprovalResponse.AddDirectories`） | CLI 的 `/add-dir` 只在交互模式里有 |
| **侧问**（`/btw`）用 CLI 的 `side_question` 控制请求，不作为一轮；不进对话；会话没有进程时不开轮打开一个（续接），从没跑过的会话返回 `ErrNoProcess`；限时 2 分钟 | 共享上下文和提示缓存，又不打扰正在跑的轮 |
| **压缩**（`/compact`）在中立接口里是一种控制（`Engine.Compact` → `CompactEvent`），Claude 适配层把它作为一轮发出（`Compactor.CompactPrompt`）；正在跑时返回 `ErrBusy` | CLI 没有压缩的控制请求，只认这条命令；对宿主它仍是"压缩"，不是用户说的话 |
| 一次压缩只报一次开始：CLI 压缩期间每 30 秒重发 `status: compacting`，适配层只认第一次 | 否则一次压缩会出现好几张"正在压缩"的卡 |
| 上下文用量 `Engine.ContextUsage` 用 `get_context_usage` | — |
| 每个 agent 用 `Support`（`Controls`、`Insert`、`Events`）说明支持哪些可选的控制和事件；engine 在侧问前先看支持情况，不为不支持的 agent 打开进程 | 不支持的就隐藏或退回（见原语文档 §4） |
| 适配层内部用一组可选接口实现控制（`ControlRequestEncoder`、`MidTurnInputEncoder`、`SideQuestionReader`、`Compactor`……），缺了就返回 `Err…Unsupported` | 加一种控制不改其他 agent |

## 4 事件

| 决定 | 理由 |
|---|---|
| engine 只处理中立的事件条目（`agentboot/transcript`）；Claude 消息到事件的转换在适配层（`Transcriber`），golden 文件锁住输出 | engine 不依赖 Claude；CLI 输出格式变了只改一处 |
| `MessageEvent.Raw` 仍是适配层自己的类型，只有它自己的 Transcriber 读 | 中立的边界在 transcript，不在原始消息 |
| 子 agent 的输出带 `Parent`；后台任务的开始、进展、结束是 `task` 条目，按工具调用 id 关联 | 子 agent 用已有原语表达，不加原语 |
| 下一句建议是可选事件（`EventPromptSuggestion`），只在开会话时打开；轮在进行中收到的丢掉 | 它预测的是已经过去那一轮的回复 |
| 存不存、怎么推给页面由宿主决定（Projects 存 `thread_events`，下一句建议只推不存） | 存储属于宿主 |

## 5 提问

| 决定 | 理由 |
|---|---|
| 提问在 engine 里有一本提问簿：打开、回答、到点自动回答、重新计时、重启时暂停、随轮过期；宿主通过 `AskHost` 显示和保存卡片、决定策略 | 审批只有一份实现，不在 engine 和宿主各写一套 |
| 没有宿主时 engine 自己记成事件、等 `Respond`，5 分钟没人答就拒绝 | 没人看的页面不能把轮永远卡住 |
| `Prompter` 直接收发事件类型（`ApprovalRequestEvent` → `ApprovalResponse`、`AskRequestEvent` → `AskResponse`） | 少四种来回复制的结构 |
| Projects 的提问按线程 id 记，不按会话 id | 会话 id 会在 `/clear` 时换掉，卡片属于线程 |
| 等人的时间不算"没有动静"：宿主的提问挂着时，活性看门狗暂停 | 审批可以等一夜 |
| engine 调 `AskHost.AskOpened` 时持有该会话提问簿的锁，`State` 也要拿这把锁，所以 `AskOpened` 里不能读 `State` | 否则死锁；其他 `AskHost` 回调不持锁 |

## 6 状态

| 决定 | 理由 |
|---|---|
| `Engine.State(id)` 一次读出：`Busy`、`CanRetry`、`AwaitingInput`、`Injectable`、`LastActivity`、`Tasks`、`Process`（none / starting / idle / running / closing）、`Mode`、`Model`、`OneShot`；保留六个单项读取作为它的视图 | 重连时一次就知道"现在怎样"；只要一项的调用方不必付全部的代价 |
| Projects 读线程状态统一经 `Threads.stateOf`（协调者的线程用协调者的 engine），一处要几项就只读一次 | 几项来自同一时刻 |
| 活性时钟：进程的每条输出、发给它的每条消息、每次回答都算动静；轮沉默超过 `TurnIdleTimeout`（默认 2 小时）就取消；有后台任务的会话每分钟 Touch 一次池，不被回收 | 只按沉默判断，不按墙钟；有动静的东西不杀 |
| 后台任务列表随进程结束清空 | 任务跟着进程死 |
| 进程状态以我们的推断为准（发消息开轮、`result` 结束轮、没发消息却收到 `system/init` 是 agent 自开的一轮）；CLI 自报的状态（`CLAUDE_CODE_EMIT_SESSION_STATE_EVENTS=1` 的 `session_state_changed`、开进程时先于第一条消息发的 `initialize`）**只观测**：逐条对照，进程结束时记一条汇总 `agent state reports compared with the session's`（`agree`、`differ`） | 先证明两者一致，再决定以谁为准（R8） |
| 另计"结果之后 CLI 还在跑"的区间：每段记一条 `agent stayed running past the turn's result`（`gap_ms`、`turns`、`reason=background|queued`），汇总行加 `idle_after_result`、`held_background`、`held_queued`、`held_max_ms`、`held_total_ms`、`idle_lag_max_ms`、`no_idle_at_exit`；只有空闲时页面能看到的输出算后台动静 | 后台 agent 和排队消息会让 CLI 晚于结果才报空闲，逐条对照看不到这两种 |
| 状态事件不算本轮输出，也不往下传；一次性进程直接丢掉 | 只观测，不改行为 |

## 7 工具

| 决定 | 理由 |
|---|---|
| 宿主工具走 MCP（`--mcp-config`，能力 URL 绑定线程），由宿主执行，不经过 agentboot 的数据路径 | 各家 agent 都支持 MCP |
| 自带工具按工具组关（`ToolGroup`、`ToolsOff`），适配层换成 Claude 的工具名；`HostToolsAllowed`、`EagerHostTools` 给协调者用 | 宿主不认识 Claude 的工具名 |

## 8 代码组织

| 决定 | 理由 |
|---|---|
| `AgentService` 是唯一入口：`Run`、`Open`、`Execute`、`Support`、`CompactPrompt`……；`Agent` 接口只要 `Execute`、`IsAvailable`、`Type` | 一件事只有一条路 |
| 每次执行新建一个 `AgentTransport`（工厂） | 它带执行期的状态（累加器、路由信息），不能跨执行共享 |
| 失败用结构化错误：`ResultError`、`ProcessError`、`ProtocolError`、`SessionTerminatedError`；`PreOutputFailure` 判断能否重试 | 调用方按种类处理，不解析字符串 |
| 只供仓库内部使用：公开 API 以"tingly-box 或测试在用"为准；目录平铺，不用 `internal/`，不打版本 tag | 没有外部使用者；经 `go.work` 引用 |
| 适配层边界是 `AgentDriver`（命令行、环境）加 `AgentTransport`（分类、编码） | 第二个 agent 只写这一层（是否适合 JSON-RPC 型 agent 见待定） |

## 不采用

- 每轮起一个 CLI：后台任务和 agent 自开的轮收不到，每轮都付启动和全价首轮的代价。
- CLI 的 `--bg` / `agents` / `attach` 作为传输：它们只给了生命周期的词汇，不给宿主能驱动的接口。
- Claude Code 的 remote-control、bridge、云端会话：绑定 Anthropic 账号和云端，不中立。
- `end_session` 控制请求：关 stdin 在各版本都可用，效果相同（它还会让进程以 1 退出）。
- 每个会话一个系统级守护进程：进程本来就由宿主持有，宿主重启后靠续接恢复。
- 以提示的形式发 `/btw`：CLI 在 print 模式里拒绝它；控制请求共享缓存且不进对话。
- 在审批时用 `updatedPermissions` 把规则写进 `.claude/settings.local.json`：宿主自己持有授权规则。
- 让 `ask.Request/Result` 成为 `Prompter` 的原生类型：会造成 agentboot 与 ask 的循环依赖。
- 把 process、protocol、history、session 放进 `internal/`：试过，没有发现越界使用，反而妨碍测试。
- 用 `MessageEvent.Raw` 做中立层：中立边界放在 transcript 条目上，原始消息留给适配层。

## 待定

- **R8**：轮次结束以谁为准，我们的推断（`result`）还是 CLI 的 `idle`。后台 agent 运行期间 CLI 一直是 running，以 `idle` 为准会让线程在整段时间里显示忙。先看真实使用中 R4b 的计数。
- 第二个 agent（Codex app-server 或通用 ACP）接入时，`AgentDriver` / `AgentTransport` 这一层是否适合 JSON-RPC 型 agent（它们的会话、轮次和审批都是请求而不是流）；用不上的抽象删掉。
- 宿主何时用上 `Engine.Open`（预热）和 `State.Process`、`Mode`、`Model`（显示进程状态）：接口已有，Projects 和 IM 暂不接。

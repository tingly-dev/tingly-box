# Projects Coordinator：持久 Claude Code 会话

## 背景与目标

一个 Project 的主线程是用户与 Coordinator 的对话。Coordinator 接收用户消息和工作线程汇报，负责回答、拆分工作、跟进线程以及汇总结果；项目设置保存后不单独触发 Coordinator 回合，而在下一条输入时生效。工作线程各自运行 Claude Code，会话和工作目录互相独立。

原实现对每次触发都读取最近 40 条主线程事件，把展示事件拼成模型消息，再由 Projects 自己循环调用模型和工具。工具调用与结果只存在于当前回合；下一回合只能看到事件重建出来的摘要。模型上下文因此不等于真实执行历史，滚动窗口及变化的系统提示也不利于复用上游 prompt cache。

本设计让每个 Project 的 Coordinator 拥有一个可恢复的 Claude Code session：agentboot 和 Claude Code 负责模型请求、工具循环、原始 transcript 和上下文压缩；Projects 负责输入投递、业务工具、项目状态、用户可见事件和恢复交互。目标是连续且可追溯的协调过程，并为缓存复用创造条件。**持久 session 本身不保证任何供应商的缓存命中。**

不在范围内：将工作线程合并到 Coordinator 会话、让 Coordinator 直接修改仓库、保证跨 Claude transcript/SQLite/外部工具的恰好一次执行，或改变 Project 与 Folder 的产品语义。

## 结构与职责

```mermaid
flowchart LR
    User[用户 / IM] --> Input[主线程事件 + 持久输入]
    Worker[工作线程汇报] --> Input
    Settings[项目设置变更] --> State[保存设置及可见事件]
    State -. 下一条输入读取 .-> Queue
    Input --> Queue[按 Project 串行领取]
    Queue --> Engine[agentboot session engine]
    Engine --> Claude[Claude Code session / transcript]
    Claude --> MCP[Projects MCP 服务]
    MCP --> Actions[线程、决策、记忆和共享文件]
    Engine --> Projection[主线程事件 / SSE / IM]
```

| 边界 | 负责的事实 | 不负责 |
| --- | --- | --- |
| Claude Code session | 模型上下文、工具调用与结果、session 恢复和上下文管理 | Project 的业务状态、用户界面的权威事件 |
| Projects SQLite | Project、Thread、主线程可见事件、输入投递状态 | 重建完整 Claude 工具 transcript |
| Projects MCP | 对当前 Project 执行受控业务工具、读取受限共享文件 | 任意文件系统或 shell 访问 |
| agentboot | Claude Code 进程、常驻池、回合生命周期和事件转换 | 替 Projects 决定输入是否需要重试 |

一个 Project 的主线程有一个 Coordinator session；Folder 的普通会话和 Project 工作线程继续使用各自原有的 Claude Code session。Coordinator 的内存队列按 Project 串行唤醒；持久输入表决定待处理输入及其顺序。

## 工作目录与共享路径

Coordinator 的 cwd 优先取主线程已有的 `cwd`；为空时使用 `Layout.Dir(projectID)`，即 `<Projects 数据目录>/projects/<project-id>/`。独立版数据目录由 `--data-dir` 或 `TINGLY_PROJECT_HOME` 指定，默认是 `~/.tingly-project`；嵌入宿主时由宿主指定。旧项目保留已有主线程 cwd。这个目录是 session 的稳定锚点，**不是**某个仓库的工作树。

```text
<数据目录>/projects/<project-id>/
├── memory/       项目记忆与 MEMORY.md
├── library/      上传文件、共享资料和输出
└── threads/      项目线程设置及部分线程工作目录
```

Coordinator 通过 `read_shared_file` 和 `list_shared_files` 读取本 Project 的 `library/`、`memory/`，接受这两个目录下的相对路径以及附件事件中的绝对路径。服务端使用 `os.OpenRoot` 限定各自的共享根目录，拒绝路径穿越、逃逸的符号链接和非普通文件；列表每页 200 项，可用 `offset` 翻页，点目录照常列出，符号链接显示为 `name -> target`（不跟随）。读取支持最多 256 KiB 的 UTF-8 文本，以及最多 5 MiB 的 PNG、JPEG、GIF、WebP 图片。超出限制或其他格式需要交给工作线程处理；这不是任意格式的文件浏览器。

Coordinator 还可以用 Claude Code 的 `Read` 读取本 Project 自己的文件：Project 目录（`library/`、`memory/`、线程工作区）和 Project 的各个目录（repos）。用于回答关于代码的问题，或在派活前看清代码以写好任务。`coordinatorSettings` 为这些根目录写入 `Read(//<dir>/**)` allow 规则，任何权限模式下都直接放行；其他路径的 `Read` 会走到审批，`coordinatorPrompter` 拒绝并提示交给线程。`Bash`、`Write`、`Edit`、`Glob`、`Grep` 等仍然禁用：Coordinator 只读、不执行。真实 CLI 验证见 harness journey `coordinator-read`。

工作线程可以按其自己的设置访问工作目录和共享资料。Coordinator 的 `Read`、`Glob`、`Grep`、`Bash`、`Write`、`Edit` 等内置工具被禁止；额外权限请求由 prompter 拒绝，Projects MCP 工具除外。可发布文件的 `send_file` 仍走原有服务端路径校验。

## 一个回合的生命周期

1. 用户消息或线程汇报写入主线程事件，并在同一数据库事务中创建 `pending` 输入；项目设置变更同事务保存设置和可见 system 事件，但不创建输入、不唤醒 Coordinator。暂停或归档期间的汇报仍记录事件，但不会作为输入投递。
2. 内存队列唤醒该 Project；每次领取该项目最早的未完成输入，将它标为 `running`。Project 暂停或归档时不领取新输入。
3. 首次运行时，主线程持久化新的 session ID 和 cwd。系统向新会话提供当前 Project 上下文，以及最近历史事件中发生在当前输入之前的部分，明确标记为历史；这只是一次性迁移，不是无损还原旧工具调用。新输入按用户、系统或线程来源保留信任信封。
4. 后续回合将当前输入追加到同一 session；首次上下文含一份当前设置，之后仅在设置相对于已确认快照变化或确认状态未知时附完整替换信封（含空值）。多次修改合并，改回已确认值不重复投递。模型和启动选项取领取输入后的项目快照；回合期间再改设置时，下条真实输入使用新快照。工作线程状态可以通过 `list_threads`、`get_thread` 等工具按需读取。agentboot 有常驻进程时复用，进程被回收或重启后以保存的 session ID 恢复。Claude Code 的 init 事件记录 session 已启动，以便后续使用 resume。
5. Coordinator 的 MCP 配置文件指向仅监听 loopback 的随机 capability URL，按主线程作用域注册工具。启用 `ENABLE_TOOL_SEARCH=false`，让首个模型请求直接看到 Projects 工具；一次回合开始时记录项目配置快照和触发来源，结束后关闭该回合的工具权限。
6. MCP 调用序列化执行，并在执行前检查活动回合、项目暂停/归档状态及配置快照；配置变化时返回错误，要求模型根据新设置重新评估。用户确认仍通过 `message_thread` 的 `cite` 由系统原样引用，线程汇报和共享文件内容不能冒充用户授权。
7. 用户触发回合的文本投影到主线程事件，并向前端发布更新；报告触发的文本在回合结束后决定是否发布。`no_update` 在用户消息回合被拒绝；其他回合调用后标记静默并拒绝后续工具调用（`no_update` 表示进入等待，新信息留到下一次交互；同一回合再调 `no_update` 不算错误，返回成功），最终不发布该回合文本。它是 MCP 结果，不能假定会立即停止 Claude Code 进程。
8. 成功结束将输入标为 `done`；失败、中断或启动后结果无法确定时标为 `uncertain`，并显示错误。运行中的输入不能被越过；`uncertain` 的输入不再挡住后续输入（worker-loop.md Q4）。

工具定义与原 Coordinator 共用，包括 `start_thread`、`message_thread`、`get_thread`、`list_threads`、`read_conversation`、决策、记忆、指令更新和静默工具；MCP 层不接受模型传入的 Project ID。工作线程的 capability 不获得 Coordinator 工具。实现入口分别在 [coordinator_session.go](../internal/project/coordinator_session.go)、[coordinator.go](../internal/project/coordinator.go)、[coordinator_mcp.go](../internal/project/coordinator_mcp.go) 和 [session_tools_mcp.go](../internal/project/session_tools_mcp.go)。

更多 Projects 动作（停止/重开线程、设置、合并、diff 等）改为 MCP 工具的方案、统一的动作层、范围与风险分级见 [mcp-tools.md](./mcp-tools.md)（提案，未实现）。

## 投递、故障与恢复

```mermaid
stateDiagram-v2
    [*] --> pending: 事件与输入提交
    pending --> running: 串行领取
    running --> done: 回合成功
    running --> uncertain: 回合失败或进程重启
    uncertain --> pending: 用户检查后选择重试
    uncertain --> done: 用户选择跳过，或直接发新消息（Q4）
```

输入表记录 Project ID、主线程事件 ID、状态和时间；同一事件只有一条输入。用户输入及活跃线程报告各自按事务写入事件和输入，避免事件已经出现但投递记录没有保存。启动时将遗留 `running` 标为 `uncertain`，并唤醒有待处理或不确定输入的项目。旧版本留下的 `settings_changed` pending 输入在领取时只标记完成，不运行模型；对应可见事件保留。已运行或 uncertain 的旧输入不自动清除，仍须用户决定恢复；选择重试后也只跳过该设置通知。

每个主线程另存与 session ID 绑定的设置摘要（不存明文）。发送真实输入之前先将确认状态置为未知；成功后在同一数据库事务中保存此次快照摘要和输入完成状态。失败、重启或选择跳过均不推断外部 transcript 已收到什么，下条真实输入会保守重发一次；重试可能产生重复配置，但不会静默漏掉更新。升级时没有摘要的旧 session 刷新一次，重建 session 使用新 ID 并重新注入首次上下文；同 ID 的正常恢复保留确认状态。旧版遗留 uncertain 通知恢复时也清除确认状态。手动压缩之前先清除摘要，自动压缩的回合不确认摘要；压缩可能丢弃配置，所以下一条真实输入须重发。

Claude transcript、SQLite 和工具副作用不共享事务。例如进程可能在启动线程之后、保存成功状态之前退出，所以系统不能知道该输入是否完整执行。`uncertain` 阻止自动重放，但不挡住后续输入（worker-loop.md Q4，2026-12）：页面提示用户检查已有线程和操作，可以选择**重试消息**、**跳过消息**或**重启协调者**，也可以直接发新消息继续，新消息（以及 `/clear`）会把它记为跳过；线程汇报、定时任务等非本人的输入不会替用户做这个决定。重试可能重复已发生的操作，跳过可能留下未完成的请求；确认对话框说明相应后果。接口是 `POST /api/v1/projects/{id}/coordinator/recover`，提交 `input_id` 和 `action`（`retry` 或 `skip`）；Project 详情的 `coordinator_recovery` 提供待处理 ID。

这是一种保守恢复策略，不提供工具副作用的幂等或恰好一次保证。缺少 CLI、连接不兼容、进程失败或手动暂停造成的中断同样可能需要用户恢复。服务关闭时停止 session 并等待 Coordinator 队列收尾；暂停、归档会停止对应正在运行的 Coordinator，恢复后重新唤醒队列。

### 会话被占用、恢复与重启（卡在 busy / interrupted）

**根因。** 引擎（`agentboot/engine`）对每个 session ID 只允许一个在途回合。Claude Code 可以自己启动回合（后台任务返回结果等，引擎里的 `unsolicited` run），这时 `Engine.Start` 返回 false。旧代码把这当作回合失败：输入被标为 `uncertain`，错误是“coordinator session interrupted … : coordinator session is busy”。但消息根本没有发给模型，没有任何副作用不确定；用户却被迫走恢复接口。此外 `RecoverInput` 在 `Busy()`（队列在跑或被唤醒）时直接拒绝，而新消息又会不断唤醒队列并产生“较早输入需要恢复”的错误，于是恢复本身也会以 busy 失败。

**与线程不统一是根源。** 普通线程（`threads.go`）早就处理了这类情况：`Engine.Start` 返回 false 或回合以 `NotSent` 结束（Claude 抢先开了自己的回合）时，消息放回队列，等那个回合结束后由 `turnEnded → next` 接着发；`Unsolicited` 的结束事件不属于任何在途消息。线程没有“结果未知”的输入账本，所以几乎不会卡住。协调者有自己的一套回合循环和 `uncertain` 账本，却没有这两条处理：`Start` 失败或 `NotSent` 都被当成回合失败。本次让协调者对这两种情形与线程一致（放回队列、继续排空），并把 `OnTurnEnd` 抽成 `coordinatorSessions.turnEnded`，与线程同名同职责。

**改动。**
- 与线程同一套派发规则：`Engine.Start` 返回 false，或回合以 `NotSent` 结束（Claude 抢先开了自己的回合），结果都判为 `outcomeNotSent`（`worker_turn.go`）：没有发送任何内容，输入由 `coordinatorSessions.requeue`（`Store.RequeueWorkerInput`）放回 `pending`，不进入 `uncertain`，也不要求用户决策。若会话仍被那个回合占着，队列停下，等它结束；`coordinatorSessions.turnEnded` 收到一个不属于任何 run 的回合结束时唤醒有待处理输入的队列（对应线程的 `turnEnded → next`）。若占用已经结束，立即重试。没有轮询，也不会强行停掉 Claude 的回合。
- `Coordinator.Busy` 与 `Threads.Running` 一致，包含引擎里该会话的在途回合（不论谁开的）：Claude 自己的回合运行时页面显示“工作中”，停止按钮会停掉它，排队的消息随后运行。
- `RecoverInput` 不再检查 `Busy`：恢复只是对已存储状态的事务性修改（`uncertain → pending/done`），任何时候都可用，随后唤醒队列。
- 真正结果未知的输入（回合中途出错、进程重启）仍为 `uncertain`，绝不静默重放；错误文字改为可操作：在输入框上方选择“重试/跳过”，或重启协调者。

**后来的统一。** 协调者和线程现在是同一个回合循环（worker-loop.md P7）：项目主线程由 `Threads` 的循环驱动，只有准备回合（提示词、工具闸门、设置摘要、`/compact`）和回合结束的处理（回复、no_update、用量、`FinishCoordinatorTurn`）属于协调者角色。上面提到的 `drainSessionInputs`、`errNotStarted`、队列唤醒已随之删除，规则不变。

### 回合末尾插入的消息（Claude 自己开的回合也要有工具）

**现象（2026-12-07，项目 f6f9110d）。** 用户在协调者回合给出答复约 30 ms 后发来一条消息。它按“插入”写进了正在结束的回合（`Engine.Inject`），但 Claude Code 在这一轮的 result 之后才读到它，于是自己开了一轮来回答（引擎的 `unsolicited` run，`ended` 里 `own=false`）。工具闸门在上一轮结束时已关闭，这一轮里每个 Projects 工具都返回“No coordinator turn is active.”，协调者只好改用 Claude Code 自带的工具（例如 CronCreate，应用看不到）。真实 CLI 2.1.259 可稳定复现：最后一次模型请求生成答案期间插入消息即可（`late_insert_probe.py`）。

**为什么不靠“回合外不写入”。** 插入时回合确实在跑；Claude Code 什么时候读这条消息（本轮下一步，还是 result 之后另开一轮）由它自己决定，写入时无法知道。所以改为让那一轮成为协调者的回合：

- **引擎：** 新回调 `Config.OnUnsolicitedTurn`，在 Claude 自己开的回合的第一条记录之前、在写记录的同一 goroutine 上调用，之后的记录都属于这一轮。Claude 的回合若在上一轮的 run 还没释放时开始（上一轮在 result 之后收尾，或宿主的 `Start` 刚好抢占、随后会被拒绝），以前它根本不登记，会话在它运行期间显示空闲，队列会去发下一条（得到 NotSent）。现在它先记在 `waiting`，上一轮释放 run 时接替（`releaseRun`），并在上一轮的结束报告之后记为运行中（`takeOver`，宿主可能刚把会话记成空闲），所以会话一直是忙的；`Stop` 也会停掉它。线程的循环同样受益。
- **协调者收养这一轮（`coordinatorSessions.unsolicited`）：** 插入时记下 `answerOutsideRun`（带序号）。Claude 自己开的回合开始时若有这个标记，就登记一个 `adopted` run：工具闸门照旧打开（`coordinatorToolTurn.carry`，沿用上一轮的设置快照和插入时的来源，并且必须回复，`no_update` 被拒），回复流式推送，回合结束时由 `endAdopted` 落回复、记用量、关闸门。它没有领取任何输入，所以不动账本。
- **闸门按代次关闭：** `begin` 返回代次，`end(gen)` 只关自己那一代，上一轮迟到的结束不会关掉被收养回合的闸门。
- **标记什么时候清掉：** 被收养时、插入失败时，或我们后来某一轮的消息确实送达（该轮不是 NotSent）后结束时（Claude 在它之前已读到插入的消息）。我们的一轮仅仅“开始”不清标记：此时 Claude 可能已经先开了自己的回合，这一轮会以 NotSent 结束、放回队列。若这一轮的闸门在 Claude 回合已被收养后才打开，`begin` 把工具还给被收养的回合，并按 NotSent 处理。
- 被收养回合里引擎写的“a background task finished; Claude is following up”和“not sent: … send it again”两条说明不记到协调者对话里：协调者没有后台任务，被挡住的消息也在队列里自动等待。

测试：`coordinator_late_insert_test.go`（Claude 的回合紧跟 result 开始、在上一轮收尾之后开始、与队列里下一条消息赛跑三种顺序）、`agentboot/engine/unsolicited_follow_test.go`（上一轮释放 run 后会话仍忙、`Start` 被拒、回调先于该轮记录）。

**重启。** `POST /api/v1/projects/{id}/coordinator/restart`（`Coordinator.Restart`）：先按“停止”语义结束在途回合（消息与已产出的回复保留，输入记为已处理），再 `Engine.Restart` 关闭常驻 Claude 进程并释放 session 占用；会话 ID 与对话保留，下一条消息以 `--resume` 在新进程中继续；有待处理输入则唤醒队列。它不替用户决定 `uncertain` 输入。并发重启返回 409。界面：项目页头部的刷新图标按钮（任何时候可见）和“协调者被中断”提示条上的“重启协调者”；回合在运行时先弹确认框。

## 连接与兼容性

Coordinator 按项目的 profile、model、effort 启动。使用 profile 时由宿主的 `Launcher` 提供环境与设置；否则使用宿主提供的 Claude Code 环境和默认模型。嵌入 Tingly Box 时与工作线程一样通过宿主网关。独立版要求 Anthropic 兼容连接或可用 Claude Code profile；设置为 OpenAI 风格时明确报错，不静默改用本机的另一套登录。

模型与网关的缓存行为、TTL、断点、上下文压缩和成本仍由 Claude Code 及上游决定。这里保持 session 和历史连续，但首次请求、配置变化、压缩或缓存过期都可能产生 cache miss；不能以 session ID 判断是否命中。

已有 Project 首次进入新实现时保留主线程、显示历史和工作线程，创建独立的 Coordinator session 并一次性导入有限近期上下文；更早的内容存在时，导入文本会提示用 `read_conversation` 查询。早于导入窗口的对话仍保存在主线程；旧实现丢弃的工具调用和工具结果无法恢复。旧的自驱模型循环（`Coordinator.turn` / `LLMSource`）已删除，session 是唯一路径，不再支持回滚。

线程汇报回合末尾附一个 system 信封（`kind="check-in"`），带 `replies_since_user` 和 `minutes_since_user`，即协调者提示词里的回复预算。设置变更不会产生独立回合。

## Workspace `/clear`

`/clear` rotates the coordinator session in place, exactly as it does for a worker: `Coordinator.NewSession` closes the resident session, stores a new session ID with a durable `clear` boundary card, and keeps the main thread, its events, usage and the project. It is refused (`ErrBusy`) while a turn runs, messages are queued or an input needs recovery, and by a paused or archived project; it is never queued or sent to the model. The next input starts the new session without resume, with the project context and current settings and without the previous conversation (the boundary prevents history migration). The IM folder command retains its existing thread-switching semantics. See [session-commands.md](./session-commands.md).

## 进程生命周期

协调者和线程各有一个常驻 `claude` 进程池（`Agents.CoordinatorPool` / `Agents.Pool`），空闲超时各自配置（`project.SessionConfig`，`projects.Options.Sessions`，独立二进制的 `--thread-idle-timeout` / `--coordinator-idle-timeout`；0 取默认，负数表示不按空闲回收）。

- **默认值**：线程 30 分钟（`pool.DefaultIdleTimeout`），协调者 60 分钟。同一次工作里的暂停（回来继续问、等一个后台任务）大多数在半小时内，留一个热进程值得；再长就把每个结束线程的进程留了近一小时，常驻内存不划算。协调者等线程汇报、等用户，空闲窗口应比线程长，取线程的两倍。池上限（各 10 个）不变：缩短窗口只减少同时常驻的进程数。
- **线程在跑，协调者不回收**：协调者发出 `start_thread` 的那一轮结束后进程是 Idle，原先 10 分钟后被池回收，线程汇报到来时只能冷恢复。现在池在回收（空闲或为腾位置）前问 `pool.Config.Hold`；`Service.coordinatorNeeded` 在项目里有线程 working（含排队）、有进行中的回合（等审批也算）或有后台任务时返回 true，进程保留，空闲计时在每次清扫时重置（协调者池至少每分钟清扫一次，所以最后一个线程结束后，协调者自己的空闲超时从最多一分钟前开始算）。只在等用户、没有回合在跑的线程（如重启后被中断）不挂住协调者，否则它会永远占着一个进程。
- **回收后照旧恢复**：被回收的协调者下次需要时走原有的 resume（同一 session ID），不是重启；没有新增任何重启路径。
- **取舍**：两个池各有上限 10，所以进程总数可到 20（原先协调者和线程共用 10）；若所有空闲的协调者都被挂住，新进程拿不到位置时，`Open` 返回 `ErrFull`，该轮退回一次性进程。

## System prompt（2026-12-07）

Coordinator 用 `--system-prompt` 整个替换 Claude Code 的默认 system prompt（线程用的是 `--append-system-prompt`）。默认 prompt 的大部分是写代码的指引（Bash、Read/Edit、git、TodoWrite），而 Coordinator 禁用了这些工具，所以不整段保留。

**渐进，不一次改完。** 一次性改写加整段搬进新文件，在 diff 里看不出改了什么，没法和原文对照。所以分几步，每步的 diff 都能逐行看：

1. **本步（这个 PR）**：只改"规则放在哪"，不改规则的文字。
   - 规则原来写在 `coordinatorSystemPrompt` 里，和日期、记忆索引、线程表混在一起，作为 user 消息发送，只在首个回合、系统事件回合和手动 `/compact` 之后发。Claude Code 自动压缩后，规则只剩摘要；改了规则也到不了已经在运行的会话。
   - 现在规则原样放在同一文件的常量 `coordinatorRules`（`coordinator.go`），和原先的短 prompt `coordinatorSessionPrompt`（`coordinator_session.go`）拼成 `defaultCoordinatorPrompt`，作为 system prompt。`git diff` 里规则那一大段是未改动的上下文，改动的只有：`#3 below` → `#3 in the thread list`（线程表现在在输入里）、函数拆开，以及短 prompt 开头加了 Claude Code 自己的第一句（"You are an agent working with the user toward their goals, using your own judgment along the way…"）。
   - `coordinatorContext` 只剩日期、记忆索引和线程表，发送时机不变。system prompt 对所有项目、所有回合逐字节相同，便于缓存，不能放项目名、时间等会变的东西（`TestCoordinatorRulesAreTheSystemPromptAndTheInputCarriesTheState`）。
2. **以后**：从 Claude Code 自己的 prompt（参照 2.1.329 抓包，`vmodel/examples/capture/claude-code-2.1.329`）里一节一节搬，每节单独一个提交或 PR，改写后加进来：System（输出给谁看、提示注入、工具被拒、自动压缩）、Executing actions with care、Doing tasks、Tone and style / Text output。已经写好的一版草稿留在 git 历史里（提交 `ffdff104f` 的 `projects/internal/project/coordinator_prompt.md`），可以从那里取。不要的部分不搬：写代码和 git 细节、Bash/工具偏好、TaskCreate、hooks、权限模式、skills、auto memory、模型列表。
3. **稳定之后**：再把 prompt 抽成独立的文件或模板（go:embed 或可替换的 template），到那时 diff 只是"挪位置"，内容已经定了。

两段文字里都有 "You are the project coordinator"（短 prompt 一次，规则开头一次），这是原样拼接留下的重复，第 2 步合并。

- **生效时机**：`CustomSystemPrompt` 的哈希进了 agentboot 的启动签名（`launchSignature`，`../../.design/agent-config-ssot.md`）。prompt 一变（用户改了，或新版本改了内置文本），协调者的常驻进程就在下一回合重启并 `--resume` 同一会话，从这一回合起用新 prompt。只有协调者设置 `CustomSystemPrompt`，它在回合之间不变，所以平时不会触发重启。旧会话的对话记录里还留着一份旧规则，内容一致，无害。
- **每个项目可以改（项目设置 → 提示词 → 协调者 system prompt）**：标签叫"提示词"（en: Prompt），不叫"系统"：「系统」容易被读成系统或运行设置；之后输出风格（output style）也会放进这个标签，所以也不叫"System prompt"。卡片标题保留"协调者 system prompt"，说明这是谁的 prompt（线程的不可改）。`Project.CoordinatorPrompt`，空值表示跟随内置版本。`GET`/`PUT /projects/{id}/coordinator-prompt` 返回实际生效的 prompt、是否自定义、内置文本和长度上限（32000 字符，因为它作为单个命令行参数传给 Claude Code，上限 128 KiB）。保存的文本与内置版本相同或为空时，存成空值，项目继续跟随内置版本的更新。它不放在项目 JSON 里（`json:"-"`），所以项目列表不会因此变大。它也是项目默认设置的一个标签：`GET`/`PUT /projects/defaults/coordinator-prompt` 改的是新建项目起步的 prompt（已有项目不变）；`CoordinatorPrompt` 归为 `FieldSetting`。修改会像其他设置一样在对话里留一条 "Project settings changed: coordinator system prompt"，但不会把 prompt 内容发给模型。
  - 交互：编辑器直接放在标签页里（等宽字体、固定 18 行、内部滚动），标题栏的标签显示"内置 / 已自定义"，旁边是"恢复内置"按钮（把编辑器内容换回内置文本，保存后才生效），底部显示字符数、上限和大约 token 数；保存和放弃用标签页统一的 SaveBar，有未保存修改时切换标签页或关闭对话框会先确认。没有放进弹出的编辑器，免得在对话框里再叠一层对话框。
- **身份块还在**（2.1.259 抓包验证）：用 `--system-prompt` 时，Claude Code 仍先发 billing 头和身份块 "You are a Claude agent, built on Anthropic's Claude Agent SDK."，我们的 prompt 原样作为第三个块发送，带 cache_control，订阅渠道的识别不受影响。约 14 KB，作为命令行参数远低于单个参数 128 KB 的上限。

## 验证与已知边界

- [coordinator_session_test.go](../internal/project/coordinator_session_test.go)：连续两条消息使用相同 session ID，第二轮设置 resume。
- [coordinator_hold_test.go](../internal/project/coordinator_hold_test.go)：线程 working 时空闲协调者不被池回收、线程结束后按超时回收；哪些线程状态挂住协调者；默认值与配置。
- [coordinator_inputs_test.go](../internal/db/coordinator_inputs_test.go)：输入顺序、重启后的不确定状态、显式恢复和跨项目拒绝。
- [coordinator_mcp_test.go](../internal/project/coordinator_mcp_test.go)、[session_tools_mcp_test.go](../internal/project/session_tools_mcp_test.go)：工具发现、活动回合、项目和配置边界、静默规则。
- [coordinator_files_test.go](../internal/project/coordinator_files_test.go)：共享目录读取、跨项目路径和符号链接逃逸。
- [server_test.go](../internal/server/server_test.go)：Projects MCP 启动线程的端到端流程及恢复接口；前端 ProjectPage 测试覆盖重试确认。
- [coordinator_session_probe.py](../showcase/e2e-demo/coordinator_session_probe.py)：使用真实 Claude Code CLI 与本地脚本化 Anthropic 服务，验证 MCP 调用、共享记忆读取及第二轮保留上下文；不需要真实上游密钥。
- [late_insert_probe.py](../showcase/e2e-demo/late_insert_probe.py)：真实 Claude Code CLI，在最后一次模型请求期间插入消息；Claude 自己开的回合必须能调用 Projects 工具（修复前返回“No coordinator turn is active.”）。

上述探针不能验证生产网关或供应商的缓存命中率。共享读取目前不支持 PDF 等二进制文档，也没有大文件分页；应交由工作线程处理。全面的崩溃点注入、不同上游的缓存 token 指标和自动去重仍是后续工作。

项目设置仅在首回合、确认值改变或确认状态未知时注入；记忆索引仍只在首回合注入，线程写入的新记忆可用 `list_shared_files` 主动读取。模型与上游决定缓存效果，不能以减少重复输入保证供应商的 token 用量或缓存命中。配置比较和工具副作用不与设置保存处于同一事务，既有检查后修改及 A→B→A 竞态未解决；已执行的副作用和文字也不能回滚。模型可尝试热切换；profile、环境或其他启动签名改变时，下一回合可能重启 CLI 进程并 resume 同一 session ID，并非重建对话。

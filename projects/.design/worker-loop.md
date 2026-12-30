# Worker 循环：线程、协调者、文件夹会话共用一个回合循环

> 状态：**已批准**（2026-12-05，用户 m:1d4b819d：“按建议，开始 P1”）。Q1–Q6 均按建议决定，见第 7 节；按第 5 节的顺序实施。
> 背景：协调者卡在“interrupted / busy”（PR #2965、#2966）。根因是协调者自己实现了一套回合循环，没有照搬线程处理“会话被 Claude 自己的回合占用”的规则。用户的判断（m:711c1038）：线程、协调者、工作目录里的 Chat 和 Session 都是同一种 **Worker**，只是角色不同，循环没有理由不一样；应该先抽出通用基础，再交给各个角色。
>
> 相关：[thread-lifecycle.md](thread-lifecycle.md)（线程状态机）、[coordinator-session.md](coordinator-session.md)（协调者会话与输入账本）、[thread-runtime.md](thread-runtime.md)（隔离）、[message-channel.md](message-channel.md)、[background-tasks.md](background-tasks.md)。

## 1 目标与非目标

目标：
- 一个 Worker 只有**一个**回合循环：排队、启动、忙、NotSent、自发回合、停止、插入/打断、重启、恢复、压缩、新会话，在所有角色上行为一致，只写一次。
- 角色差异（提示词、工具、权限、槽位、工作区、汇报）做成插件或配置，不能分叉循环本身。
- 结果未知的输入绝不静默重放（这条安全约束在所有角色上一致）。

非目标：
- 不改 agentboot 引擎（`agentboot/engine`），它已经是共用的。
- 不改线程状态机的用户语义（thread-lifecycle.md），第 7 节已定的除外（Q3、Q4、Q5）。
- 不在这里重新设计 UI，只要求同一种情况在各角色上显示同一个组件。

## 2 盘点：到底有几个循环

> 第 2、3 节是 2026-12-05 动工前的盘点，保留作背景。P1–P8 已全部落地（第 8 节）：协调者现在由 `Threads` 的循环驱动，角色差异在 `worker_role.go`；协调者的输入账本是 `worker_inputs`（`AddWorkerInput` / `StartWorkerInput` / `RequeueWorkerInput`），表中的 `coordinator_inputs`、`RequeueCoordinatorInput`、`RecoverCoordinatorInputs`、`Coordinator.work` 等已不存在。门面里按 `AgentLLM` 的分派仍保留（P7 说明）。

| 用户看到的 | 后端是什么 | 回合循环 |
|---|---|---|
| 项目线程 | `db.Thread`（`Agent=claude-code`，项目下） | `Threads`（`threads.go`：`enqueue → begin → turnEnded → next`） |
| 工作目录 Session（文件夹会话） | 同一个 `db.Thread`，所属项目 `Type=folder` | **同一个** `Threads`（`sessions.go`：“shares the thread runtime”） |
| 工作目录 Chat（IM chat 绑到文件夹） | IM 消息经 `remote/agent` 端口 → `App.Post` → `Service.SendWith` → 该文件夹会话线程 | **同一个** `Threads`，没有自己的循环 |
| 协调者（项目主线程） | `db.Thread`（`Agent=llm`），每个项目一个 | **另一套**：`Coordinator.work/drainSessionInputs` + `coordinatorSessions.turn`，自己的引擎实例和进程池 |
| （另有）`/chats` 对话页（只在独立版 tingly-project 里有） | `/api/v1/conversations`，经 `internal/llm` 直接调 LLM API，SSE 按请求流式返回 | 没有 Claude Code、没有队列，一个 HTTP 请求就是一轮 |

结论：四种 Worker 里三种已经共用 `Threads`，**真正分叉的只有协调者**。业务层（`internal/project`、`internal/server`）有 21 处 `AgentLLM` 判断（`service_ops.go`、`launch.go`、`thread_cleanup.go`、`chat_commands.go`、`address.go`、`restart.go`、`background.go`……），每一处都是“协调者走另一条路”。`/chats` 不是 Claude Code 会话，是否纳入见开放问题 Q1。

## 3 职责与差异逐项对照

“本质”指差异来自角色本身，统一后作为插件或配置保留；“偶然”指只是两份代码各写各的，统一后只留一份。

| 职责 | 线程 / 文件夹会话 | 协调者 | 判定 |
|---|---|---|---|
| 排队 | 内存 `activeThread.queue`；有意排队的消息存成 `EvQueued` 卡片（held） | 持久账本 `coordinator_inputs`（pending/running/done/uncertain），每项目一个 goroutine `work` | **偶然**（两套队列）。是否持久化需要定，见 Q2 |
| 启动 / 忙 | `startMu` 加 `Engine.Start`；返回 false 就把消息放回队首 | #2966 起相同：`errNotStarted` → `RequeueCoordinatorInput` | 规则已统一，**代码仍是两份** |
| NotSent | `turnEnded`：`NotSent` 时放回队首 | #2965 起相同 | 同上 |
| 自发回合（Claude 自己开的） | `Running` 计入 `engine.Busy`；`turnEnded(Unsolicited)` → `settle`，后台任务期间的汇报先压住（hold） | #2966 起 `Busy` 计入；结束时唤醒队列；`answerOutsideRun` 把插入消息的回复落到对话里 | **偶然** |
| 停止 | `stopQueued` 丢掉排队的消息，记一行“Stopped” | `StopTurn`：输入记为完成，保留部分回复，**队列继续** | **偶然**，但两边语义不同，见 Q3 |
| 声明前停止 | `a.stopped` / `cancelCurrent` | `stopReq` / `requestStop` / `takeStop` | **偶然**（同一个竞态写了两遍） |
| 插入当前轮 / 打断后发送 | `send_modes.go`：`InsertQueued` / `InterruptQueued` | `coordinator_insert.go`：同名的两个函数 | **偶然** |
| 重启进程 | `Threads.Restart`：`restarting` 标记、暂停工具请求、让待办请求过期、改状态 | `Coordinator.Restart`（#2965）：停止当前轮再 `Engine.Restart` | **偶然** |
| 应用重启后的恢复 | `Recover`：working → waiting（“Interrupted … send a message to continue”），held 卡片移除，待答请求过期 | `RecoverCoordinatorInputs`：running → uncertain，之后的输入全被挡住，直到用户选重试或跳过 | **偶然**。安全意图相同（不自动重放），做法相反，见 Q4 |
| 失败后重试 | `Retry`：引擎还记得就原地续跑，否则静默重发 `lastAsked` | 恢复面板的 Retry（uncertain → pending） | **偶然** |
| 状态 | `Status` 字段，按 thread-lifecycle 状态机 | 不存状态，由 `coordinatorView` 推出（busy / recovery / idle） | **偶然**，见 Q5 |
| 并发槽位 | 每项目一个 `limiter`（`max_running_threads`） | 不占槽位 | **本质**（角色配置） |
| 权限 | `threadPrompter`：审批、授权、权限模式、线程自动应答 | `coordinatorPrompter`：MCP 之外一律拒绝；决策卡片和协调者自动应答 | **本质** → Policy 插件 |
| MCP 工具 | 会话工具（`tools.go`），按线程发放和收回 | `toolTurn.begin/end`，带来源（ToolOrigin） | 工具集合是**本质**；“每轮发放、轮末收回”的机制是**偶然**，可共用 |
| 工作区 | worktree / 分支 / 文件夹 / TMPDIR | `layout.Dir(projectID)` | **本质** → Workspace 插件，放在循环之外 |
| 提示词 | `threadPrompt`（转述标记、附件） | 历史迁移、项目上下文、设置摘要、check-in、信任包裹（envelope） | **本质** → Prompt 插件 |
| 设置摘要 | 无 | `BeginCoordinatorSettings` / `FinishCoordinatorTurn`（与输入完成在同一事务提交） | 摘要内容是**本质**；“回合确认态随输入完成一起提交”的机制是**偶然**，可泛化 |
| 历史迁移 | 无 | `Turns == 0` 且没有新会话分界时，带上旧对话 | **本质但属遗留**，可作为 Prompt 插件的一部分保留，以后删除 |
| 回合结束的产出 | `settle`：状态、用量、分支统计、给协调者的 Report、给 IM 的 `OnReply`、`NEEDS_INPUT`；文件夹会话不汇报 | 回复事件、`no_update` 静默、`needsUser` 折叠、`final` 推送给 chat | **本质** → Settle 插件 |
| 用量统计 | `turnTally` | `run.tally` + `recordUsage` | **偶然** |
| 记录写入适配 | `threadStore` | `coordinatorSessionStore`（只为用户触发的回合流式推送 live 回复） | **偶然**（只有“回复流式推到哪里”是角色差异） |
| 会话续接 | `SessionID` + `Turns > 0` → resume；引擎在会话不存在时自愈 | 同一引擎；另外 `MarkCoordinatorSessionStarted` | **偶然** |
| `/clear` 新会话 | `Threads.NewSession` → `RotateThreadSession` | `Coordinator.NewSession` → 同一个 `RotateThreadSession` | **偶然**（准入条件写了两份） |
| 压缩 | 排成 `queued{compact}` → `Engine.Compact` | 带命令的输入事件 → `Engine.Compact` | **偶然** |
| `/btw` 侧问 | `Threads.SideQuestion` | `Coordinator.SideQuestion` | **偶然** |
| 进程池 | `agents.Pool` | `CoordinatorPool`，带 `Hold`（有线程在干活时保持协调者进程） | **本质**（角色配置） |
| 卡住检测 | `CheckStalled` | 无 | **偶然**（协调者也该有） |

一句话：**本质差异全在“这一轮怎么准备”和“这一轮结束后告诉谁”；“消息怎么排队、怎么等会话、怎么停、怎么恢复”没有一处是本质差异。**

## 4 提议：一个 Worker 循环加角色插件

### 4.1 分层

```
Facade（Service）  按 Worker 的角色分派，取代这 21 处 AgentLLM 分支
   │
Loop（每个 Worker 一个）  排队 → 认领 → 准备 → Engine.Start → 等结束 → 判定结果 → 账本迁移 → 下一条
   │                      停止 / 插入 / 打断 / 重启 / 新会话 / 压缩 / 侧问 / 恢复，都是 Loop 的操作
   ├── Inbox（持久账本）   每条输入一行：pending / running / done / uncertain（+ held）
   ├── Role（插件）        Admit · Slot · Launch · Prompt · Policy · Settle · 恢复策略
   └── Engine（已有）      agentboot/engine，按角色配置不同的进程池
```

Worker 的身份就是 `db.Thread` 那一行。协调者已经是项目主线程，所以账本、状态、用量全部以 thread ID 为键，不再以 project ID 为键。

### 4.2 接口草图

```go
// Input 是排给某个 Worker 的一条输入（用户消息、线程汇报、系统通知、压缩请求）。
type Input struct {
    ID, WorkerID, EventID string
    Kind  InputKind // message | report | system | compact
    Held  bool      // 用户有意排到当前轮之后（“下一轮”芯片）
    Src   Source
}

// Outcome 是一轮结束的唯一判定，所有角色共用。
type Outcome int
const (
    Done       Outcome = iota // 正常结束 → done
    Stopped                   // 用户停止 → done（保留部分回复）
    NotSent                   // Start 返回 false 或 TurnEnd.NotSent → 放回 pending，等会话空闲
    NotStarted                // 取消发生在启动进程之前 → 放回 pending
    Failed                    // 结果未知 → uncertain
)

// Role 是角色插件。循环不认识“线程”或“协调者”，只调用这些方法。
type Role interface {
    Admit(w *db.Thread) error                       // 暂停 / 归档 / 已关闭时拒绝
    Slot(w *db.Thread) Slot                          // 并发槽位；协调者返回 nil
    Launch(ctx context.Context, w *db.Thread) (agentboot.ExecutionOptions, error)
    Prompt(w *db.Thread, in Input) (Prompt, error)   // 提示词，加上要随 done 一起提交的确认态（设置摘要）
    Policy(w *db.Thread) agentboot.Prompter          // 审批 / 授权 / 只允许 MCP
    Tools(w *db.Thread, in Input) ToolTurn           // 每轮发放、轮末收回
    Settle(w *db.Thread, in Input, end TurnEnd, tally Tally) // 状态、汇报、回复、IM
    Recovery() RecoveryPolicy                        // uncertain 是否挡住后续输入（见 Q4）
}
```

Loop 只有一处实现下面这些规则（目前分散在 `begin/turnEnded/next` 和 `drainSessionInputs/turn` 两边）：
- 认领：最早的 pending；如果更早的输入是 running 或 uncertain，就停下（顺序屏障）。
- 启动：`Engine.Start` 返回 false → `NotSent`；Claude 自己的回合结束时唤醒 Loop（今天线程的 `turnEnded → next`、协调者的 `turnEnded → wake`）。
- 结束：`TurnEnd` → `Outcome` → 账本迁移；`Role.Settle` 每个自己的回合只调用一次。
- 停止前的竞态（已认领但还没启动）只实现一次（取代 `a.stopped/cancelCurrent` 与 `stopReq/takeStop` 两份）。

### 4.3 输入状态机（所有角色共用）

```mermaid
stateDiagram-v2
    [*] --> pending: 收到（held 的保持 held，到它时才计入）
    pending --> running: 认领
    running --> done: Done / Stopped
    running --> pending: NotSent / NotStarted（没有发出去）
    running --> uncertain: Failed / 应用重启时仍在运行
    uncertain --> pending: 用户选重试
    uncertain --> done: 用户选跳过
```

Worker 的显示状态仍按 thread-lifecycle 推出：有在途回合是 working；有 uncertain 输入或待答请求是 waiting；失败是 failed；否则歇着（idle 或 ready）。协调者以后也写真正的 `Status`，不再靠 `coordinatorView` 现推（Q5）。

### 4.4 四种 Worker 怎样映射

| | 项目线程 | 文件夹会话 / 文件夹 Chat | 协调者 | `/chats` |
|---|---|---|---|---|
| Role | `threadRole` | `threadRole{folder}`：不汇报、不判 NEEDS_INPUT、Archive 只加标志 | `coordinatorRole` | 暂不纳入（Q1） |
| Slot | 项目 limiter | 共享 limiter | 无 | — |
| Launch | `turnLaunch` | 同左（文件夹设置） | `launchOptions` | — |
| Prompt | `threadPrompt` | 同左 | 历史迁移 + 上下文 + 设置摘要 + check-in | — |
| Policy | `threadPrompter` | 同左 | `coordinatorPrompter` | — |
| Settle | `settle` → Report / OnReply | `settle`（不汇报） | 回复事件 / no_update / needsUser | — |
| 进程池 | `agents.Pool` | 同左 | `CoordinatorPool` + Hold | — |
| Recovery | 见 Q4 | 同左 | uncertain 挡住后续输入 | — |

## 5 迁移计划（小步、每步可单独合并）

每一步都跑 `go test ./internal/project/ ./internal/server/... ./internal/db/ ./internal/harness/...`，Loop 相关测试加 `-race`。凡是改变行为的一步，都按 real-run-projects-with-scripted-model 的方法在隔离 HOME 下用真实 Claude CLI 跑一遍。

| # | PR | 内容 | 行为变化 | 怎么测 |
|---|---|---|---|---|
| P0 | 本文 | 设计 | 无 | 评审 |
| P1 | 一致性测试套件 | 同一组表驱动用例，分别对 `Threads` 和 `Coordinator` 跑：busy/NotSent 放回、自发回合唤醒、停止、插入、打断、重启、应用重启后恢复、压缩、`/clear`、侧问。今天两边不一致的地方写成显式的“已知差异”期望 | 无 | 套件本身；之后每个 PR 都把一条“已知差异”改成“相同” |
| P2 | 抽出 `Outcome` 判定和 `runTurn` 辅助函数 | `TurnEnd → Outcome`，以及 `Start` 加等待结束，两边共用 | 无 | P1 + 现有测试 |
| P3 | 统一记录写入适配和用量统计 | `threadStore` 与 `coordinatorSessionStore` 合成一个；“回复流式推到哪里”由 Role 提供；合并 `turnTally` 与 `run.tally` | 无 | transcript / usage 测试 + P1 |
| P4 | 账本泛化 | `coordinator_inputs` 加 `thread_id`（迁移时从 `main_thread_id` 回填），改名为 `worker_inputs`；store 方法以 thread ID 为键。只有协调者使用 | 无 | db 迁移测试（旧库升级）+ 恢复测试 |
| P5 | 停止 / 重启 / 新会话 / 压缩 / 侧问的准入合并 | 每个操作只留一份实现，按 Q3 的决定统一停止语义 | 取决于 Q3 | P1（相关“已知差异”消失）+ UI 测试 |
| P6 | 线程队列迁到账本 | `activeThread.queue` → `worker_inputs`；held 卡片 = held 的 pending | 取决于 Q2、Q4：线程排队的消息在应用重启后不再丢 | P1 + 重启恢复测试 + 真实 CLI 跑一遍 |
| P7 | 单一 Loop 加 Role | `coordinatorRole` / `threadRole` 落地；删除 `Coordinator.work/drainSessionInputs/turn` 和 `coordinator_insert.go` 里的重复；Facade 按角色分派，逐步删掉 `AgentLLM` 分支 | 无（P5、P6 已把行为对齐） | P1 全绿 + harness personas + 真实 CLI |
| P8 | 协调者写真实 `Status`（Q5），前端共用中断/恢复横幅 | 协调者也走 thread-lifecycle | 小 | UI 测试 + 截图 |
| P9（可选） | `/chats` 作为 API Runner 的 Worker（Q1） | — | — | — |

顺序的考虑：P1 到 P4 是零行为变化的铺垫，先合也不会有风险；会改行为的（P5、P6、P8）每一步都只对应一个开放问题，方便单独回滚。

## 6 风险

- **竞态回归**：停止和启动交错、`startMu`、已认领未启动时的停止、自发回合的结束，这些都是最近修过的缺陷来源。缓解：先有 P1 套件，`-race`，每个 PR 只动一类操作。
- **账本迁移碰真实数据库**：`coordinator_inputs` 上线已久。缓解：只增列、回填、保留旧名视图一个版本；迁移测试覆盖旧库升级。
- **线程队列持久化后多一次写库**：每条消息一次插入、一次状态更新，量级与事件写入相同，可接受；在 P6 用 perf_test 测一下。
- **热点文件冲突**：`threads.go` 有 2670 行，其他线程也常改。缓解：每个 PR 短命，尽快合并；P7 之前不搬大段代码。
- **IM 顺序**：Relay 依赖“回合结束 → 推送”的顺序，Settle 合并时不能改变推送次序。由 relay 测试守住。
- **用户可见的语义变化**：停止是否丢弃队列（Q3）、崩溃后是否挡住后续消息（Q4），用户会直接感受到，必须按用户的决定做。

## 7 决定（2026-12-05，均按建议）

用户选择“按建议”（m:1d4b819d），下列问题全部按原建议定案。后续 PR 以此为准；要改，先改本节。

| 问题 | 决定 | 落地 |
|---|---|---|
| Q1 | “工作目录中的 Chat”按绑到文件夹的 IM chat 理解，已共用线程循环；`/chats`（独立版）暂不纳入 Worker | P9 再议 |
| Q2 | 线程排队的消息持久化，与协调者一致 | P6 |
| Q3 | 停止只停当前轮，排队的消息保留（显示为芯片）；另给“清空排队” | P5 |
| Q4 | 统一成线程的做法：中断的输入不挡住后续消息；新消息即“跳过并继续”，重试才重放；横幅给出重试 / 跳过 / 重启 | P5–P6 |
| Q5 | 协调者按 thread-lifecycle 写真实 `Status` | P8 |
| Q6 | 协调者不占并发槽位，作为 Role 配置 | P7 |

以下是当时的问题与建议原文，保留作记录。


- **Q1 “工作目录中的 Chat”指什么？** (a) 绑到文件夹的 IM chat：它已经是文件夹会话，共用线程循环，不需要额外工作；(b) `/chats` 对话页：它直接调用 LLM API，不是 Claude Code。是否也要把它纳入 Worker（需要一个“API Runner”代替引擎）？建议：先不纳入，P9 再议。
- **Q2 线程排队的消息要不要持久化？** 协调者排队的输入在应用重启后保留；线程排队的消息今天会丢（held 卡片被移除，只提示“发消息继续”）。建议统一为持久化。
- **Q3 停止是否清空排队？** 线程的停止会丢掉排队的消息；协调者的停止只停当前轮，排队继续。建议：停止只停当前轮，排队的消息保留并显示成芯片，另给一个“清空排队”。
- **Q4 崩溃后是否挡住后续消息？** 协调者：结果未知的输入挡住后面所有输入，直到用户选重试或跳过。线程：只把线程标成等你，用户发新消息就直接继续（不重放旧消息）。两边都满足“不静默重放”。建议：统一成线程的做法（新消息就是“跳过并继续”，Retry 才是重放），横幅上同时给出重试、跳过、重启；这样协调者也不会再被一条中断的输入整体挡住。
- **Q5 协调者要不要有真正的状态？** 也就是按 thread-lifecycle 写 `Status`（working / waiting / failed / idle），从而在总览和 IM 里与线程完全一致。建议：要（P8）。
- **Q6 协调者占不占并发槽位？** 建议不占（与今天一致），作为 Role 配置保留。

## 8 实施记录

### P1 一致性测试（`internal/project/worker_conformance_test.go`）

每个用例对三种角色各跑一遍：项目线程、文件夹会话（工作目录的 Session，IM chat 也走它）、协调者。同一个脚本（director）扮演所有回合的模型：消息里最后一个标记决定这一轮做什么（`say:x` 回答 `ack:x`，`block:x` 挂住直到放行或被停，`fail:x` 以错误结束）。各角色调用方式不同的地方都收在适配器 `worker` 里（发送都走 `Service.SendWith`；忙、停止、重启、打断、模拟崩溃各自调用今天的接口），用例只写一遍。应用重启的恢复步骤从 `Service.Start` 抽成 `recoverInterrupted`，测试调用的就是启动时的代码。

| 用例 | 三种角色 |
|---|---|
| 回合中发来的消息排在后面，之后运行 | 一致 |
| Claude 自己的回合占着会话：显示忙，消息等它结束再运行，不需要用户决定 | 一致（#2966 之后） |
| 停止也会停掉 Claude 自己的回合 | **不同（Q3）**：线程/会话丢掉等着的消息，协调者照常运行它 |
| 回合中停止，后面排着一条 | **不同（Q3）**：同上；被停的回合都不算完成 |
| 为排队的消息打断当前轮 | 一致：当前轮停，排队的消息马上回答 |
| 重启进程后下一条消息续上同一会话（resume） | 一致 |
| 回合失败后再发一条 | **不同（Q4）**：线程/会话接着运行，协调者被那条失败的输入挡住；失败都可见，失败的消息都不会被重放 |
| 应用在回合中重启后再发一条 | **不同（Q4）**：同上；中断的消息都不会被自己重放 |
| `/clear`：忙时拒绝，空闲时换新会话，下一轮不 resume | 一致 |

差异用 `differs(t, w, "Q3", map[角色]期望, 实际)` 写出；把某个期望改掉，用例就会失败并指出是哪项决定（已验证）。落地 Q3、Q4 的 PR（P5、P6）把对应用例改成单一期望。

暂未覆盖：压缩（`/compact`）、`/btw` 侧问、把消息插进当前轮。后两者需要常驻进程池，测试环境（一次性回合）里两种角色都不可插入；P3 前补上带进程池的夹具再加。

### P2 回合结果判定（`internal/project/worker_turn.go`）

`outcomeOf(TurnEnd, userStop)` 是两边唯一的结果判定，`TestOutcomeOf` 钉住整张表：

| 引擎报告 | 用户停了这条消息 | outcome | 线程 | 协调者 |
|---|---|---|---|---|
| `NotSent`（或 `Start` 返回 false） | 否 | notSent | 放回队首 | 放回 pending |
| `NotSent` | 是 | withdrawn | 丢弃 | 记为 done |
| 任意 | 是 | stopped | 歇着，记“Stopped” | done，保留部分回复 |
| `Err` | 否 | failed | failed | uncertain |
| `Stopped`（暂停 / 归档 / 重启 / 关机 / 截止时间） | 否 | interrupted | 歇着 | uncertain（**Q4**） |
| 其余 | 否 | done | 按 NEEDS_INPUT / 后台任务 / 歇着 | done |

`userStop` 由角色给出：线程是 `activeThread.cancelCurrent`，协调者是 `run.stopped`。线程 `begin` 里 `Start` 返回 false 时不再自己放回队列，而是按 `TurnEnd{NotSent: true}` 交给 `turnEnded`，和真正的 NotSent 走同一段代码。

与原计划的出入：
- “`Start` 加等待结束”没有合成一个函数。线程靠 `OnTurnEnd` 回调结束回合，协调者阻塞等待 `run.end`，控制方式不同，合并属于 P7（单一 Loop）。P2 只共享了“`Start` 失败即 NotSent”的读法。
- 两处对齐（都在竞态窗口里，测试未覆盖到差别）：线程的回合被用户停止、同时又以错误结束时，现在按“停止”处理（协调者原本就是这样）；线程在准入检查之后、`Start` 之前被停止的消息，现在会被丢弃，而不是在后面被重新拉起。
- `NotStarted` 仍只影响线程是否计一轮，没有单列为 outcome（设计稿 4.2 的 NotStarted → pending 属于行为变化，留到 P6 一起做）。

### P3 记录写入（`transcript.go`）

- `entryEvent(engine.Entry)`：工具调用、工具结果、任务事件、引擎错误、生命周期说明在所有角色上记成同一种事件（带 subagent 的 `Parent`），“静默说明”（`quietNotes`）也只有这一份。线程的 `threadStore` 和协调者的 `coordinatorSessionStore` 都调用它；各自只保留角色特有的部分：线程有授权命令的标注、后台任务同步、文件夹会话的用量事件、`OnStep`；协调者有回复的流式推送（live 回复）、会话开始标记、压缩卡片。
- `usageOf(engine.Entry)`：两边读用量的唯一入口，累加都用 `turnTally.addUsage`（协调者的 `run.tally` 本来就是 `turnTally`）。
- 一致性测试新增“工具调用和结果在三种角色上记录相同”。

与原计划的出入：两个适配器类型没有合成一个。它们挂在不同的引擎实例上（协调者有自己的进程池），持有的状态也不同（`Threads.turns` 与 `coordinatorSessions.runs`）；合成一个属于 P7。用量的落库也仍分两处：线程在 `settle` 里随状态一起写，并且总是覆盖 `ReportedModel`；协调者在 `recordUsage` 里写，只在有值时覆盖。统一这一点会改变显示，留到 P8（协调者写真实状态）。

### P4 输入账本按 Worker 记（`internal/db/worker_inputs.go`）

- 账本类型改名 `WorkerInput`，新增 `thread_id` 列（带索引）。所有方法以 thread ID 为键：`AddWorkerInput`、`ClaimWorkerInput`、`PendingWorkerInputs`、`UncertainWorkerInput`、`ResolveWorkerInput`、`WorkersWithInputs` 等；状态常量改为 `InputPending/Running/Done/Uncertain`。设置摘要（`CoordinatorSettingsDelivery`）仍是协调者专有，挪到 `coordinator_settings.go`。
- 迁移：旧行的 `thread_id` 用其项目的 `main_thread_id` 回填；`TestWorkerInputsFromBeforeThreadKeysMigrateToTheMainThread` 从一个没有该列的库升级来验证。
- 协调者通过缓存的 `mainOf(projectID)` 取主线程 ID（主线程只在建项目时写入，之后不变）。启动恢复按 thread 列出有输入的 Worker，再唤醒其项目的队列。
- 只有协调者写这个账本；线程队列在 P6 迁入。

与原计划的出入：
- 表名保持 `coordinator_inputs`（`TableName()`）。改名对用户没有价值，却要在真实数据库上做表重命名并保留旧名视图；类型名和方法名已经是 Worker 的，表名留到不得不动时再说。
- `AddWorkerInput` 不再检查“事件属于项目主线程”，改为检查线程存在，因为 P6 起线程也会写入。协调者的调用方本来就只给主线程写；原来的“外来事件”测试换成“线程不存在时拒绝，事件也不落库”。

### P5 停止只停当前轮（Q3）与清空排队

行为变化（真实 CLI 验证见下）：
- **Stop**：线程、文件夹会话与协调者一致，只结束当前轮（已产出的保留），排队的消息留在“待发”里，当前轮结束后接着运行。`Threads.Stop` 只标记当前消息（`activeThread.cancelCurrent`）；丢弃排队改由新的 `activeThread.cleared` 表示，只有 `StopAndClear`（暂停 / 归档 / 关闭 / IM `/clear`）会设置它。
- **清空排队**：`DELETE /threads/{id}/queue` 对任何 Worker 都可用，主线程即协调者。线程把所有 held 芯片设为 `removed`；协调者把用户本人仍在排队的消息记为 done，并把事件改成 `removed` 芯片，使对话记录和以后的会话都不把它当作已发送；线程汇报和系统通知不收回。返回被收回的文本（从早到晚），页面把它放回输入框。线程页和协调者对话共用 `HeldMessages`：每条待发消息一行（时钟标记、可截断的预览、操作图标：插入当前轮、编辑回输入框、移除），没有单独的标题行；**清空 / Clear**（撤回图标）放在最后一行末尾，只有一条且该行已能编辑时不显示。
- **为排队消息打断**：被点的消息排到其他待发消息之前，其余消息不再被丢弃。`InterruptQueuedError` 及 409 响应里的 `held` 字段删除，因为已经没有被丢弃的消息需要交还。
- **重启**：线程重启也保留排队，与协调者一致。重启期间 `next()` 不取队列（`Threads.restarting`），等进程拆完、状态改完、说明写完以后，`Restart` 再调用 `next`，让排着的消息进入新进程（同一会话 resume）。说明文字随之改为“Session restarted. The messages that were waiting go to the new process.”。

明确保留丢弃语义的入口：协调者的 `stop_thread`。用户通过协调者要求的是“停下这个线程”，不是停一轮；如果保留排队（其中常有协调者自己转发的后续消息），线程会接着干活，这个工具就失去了作用（golden 测试里结果会变成“stopped; the thread is now working”）。暂停、归档、关闭、IM `/clear` 同理。

验证：
- 一致性测试中 Q3 的两个“已知差异”改成单一期望；新增“清空排队在三种角色上收回消息、返回文本、都不运行”。
- 真实 Claude Code CLI 2.1.259 + 真实 tingly-project，隔离 HOME，脚本化模型（慢回合可被停止）。在文件夹会话上依次验证：停止慢回合后排队消息运行；清空返回两条文本，之后都不运行；重启后排队消息在新进程、同一会话里运行。

### P6a 中断的输入不挡路（Q4）

- `ClaimWorkerInput` 只被 `running` 挡住，`uncertain` 不再挡住后面的输入。它留着等用户决定：重试会把它放回 pending，排在最前面。
- 本人（网页或 IM）发新消息，包括插入当前轮，或者 `/clear`，都会先调用 `SkipUncertainWorkerInputs`，把中断的输入记为跳过（done）。和跳过一样不推断 transcript 收到了什么，所以设置摘要作废，下一轮重发。定时任务、线程汇报、系统通知不替用户做决定。
- 协调者的输入框和决策卡片不再因为“有中断的输入”而禁用；横幅文案说明可以重试、跳过、重启，或直接发新消息继续。错误文本改为面向用户：“the coordinator was interrupted (…); its last message may have been partly handled: retry it, skip it, or send a new message to go on”。
- 一致性测试里 Q4 的两个“已知差异”改成单一期望，另外检查新消息之后没有遗留的中断输入。`differs` 辅助函数随之删除：套件里已经没有角色差异。
- 真实 CLI 验证（隔离 HOME，脚本化模型）：协调者的回合以 400 失败后，横幅出现、状态为 waiting，新消息得到回答，中断的输入被清掉；在慢回合进行中用 `kill -9` 杀掉服务器再启动，中断的输入出现，旧消息没有被重放，新消息得到回答。

### P6b 线程排队的消息持久化（Q2）

- 线程的队列仍在内存里（`activeThread.queue`，P7 才换成单一 Loop），但每次变化后由 `saveQueue` 整体写进账本（`SaveWorkerQueue`）：队列里的事件按队列顺序为 pending（`created_at` 按位置重写，所以打断时提前的消息也按新顺序），其他仍 pending 的行记为 done（已开跑或被收回）。线程的行只用 pending / done，不用 running：在途的那一轮在重启后照旧走线程自己的 interrupted 等待（Q4，不重放）。
- 一条消息靠它的事件存下来：held 的是卡片（`queued` 事件，带附件和 compact 标记），其他的是已写进对话的 user 事件（IM、`message_thread` 发给忙碌线程的消息）。卡片轮到时变成 user 事件，`eventID` 随之改成新的 user 事件，以便 NotSent 放回队列后仍能存下。没有自己事件的不存：Retry 的静默重发、已离开卡片的 `/compact`（只在 Claude 抢先开轮的瞬间）。
- 写库只在队列非空或曾经非空时发生（`Threads.saved`）：大多数回合后面什么也没排，不多写。文件数据库上一次约 0.42 ms（`BenchmarkSaveWorkerQueue`，3 条）。
- 启动：`Threads.Recover` 先把 working 改成 interrupted 等待，跳过已保存的 held 卡片（不再改成 removed），最后 `restoreQueues` 按账本放回队列并调用 `next`；主线程的行仍归协调者，`recoverInterrupted` 只为主线程唤醒协调者。线程已不能接收消息（项目暂停、归档或线程关闭）时丢弃，卡片改为 removed。
- 正常退出（`Shutdown`）设 `closing`：`next` 不再从队列开新一轮，只把线程从 `active` 移除，账本保持原样。此前退出时被打断的回合结束后会在旧进程里立刻开跑下一条排队消息。
- 测试：一致性用例 `QueueSurvivesAnAppRestart`（三种角色同一期望：排队的消息在重启后按顺序各回答一次，被截断的那一轮不重放；去掉 `restoreQueues` 时线程和会话两个角色失败，已验证），另有 held 卡片在轮到前保持 held、暂停项目丢弃、无卡片消息不重复写入，以及 `SaveWorkerQueue` 的存储测试。
- 真实 CLI 验证（Claude Code 2.1.259，隔离 HOME，脚本化模型）：文件夹会话里慢回合进行中排两条 held 消息，`kill -9` 服务器后再启动，两条按顺序在同一会话里得到回答，卡片都是 sent，慢回合没有重放；用 SIGTERM 正常退出再启动，结果相同，退出时旧进程没有发出排队的消息（模型日志里没有请求）。

### P7 单一 Loop（Q6）

- 协调者的回合循环删除了：`Coordinator.work`、`drainSessionInputs`、`queue`（running / woken）、`coordinatorSessions.turn`，以及 `stopReq / requestStop / takeStop / stopRunning`（声明前停止的第二份实现）。项目主线程现在和线程、文件夹会话一样由 `Threads` 的循环驱动：`enqueue / next → begin → turnEnded → next`，停止走 `markStopped / cancelCurrent`，忙和 NotSent 走同一处。
- 角色只在两处分叉（`worker_role.go`）：`begin` 交给 `coordinatorSessions.begin`（准备提示词、工具闸门、设置摘要、`/compact`，在协调者自己的引擎里 `Start`），回合结束交给 `coordinatorSessions.ended`（回复、no_update、needs_user 折叠、用量、`FinishCoordinatorTurn`）。线程的 `begin / settle` 不变。`engineOf` 选引擎：协调者仍有自己的进程池（`CoordinatorPool` + Hold，§4.4 的本质差异）。
- 协调者不占并发槽位（Q6）：它的 `begin` 不取 `limiter`。
- 协调者的账本仍是生产者先写（`AddWorkerInput`：用户消息、线程汇报、设置通知、重试），`wake` 变成 `syncInputs`：按账本里 pending 的顺序重排循环的内存队列（已处理的丢掉），再 `next`。`next` 认领时把该输入记为 running（`StartWorkerInput`），所以应用在回合中途退出时，启动后它是 uncertain（Q4）。启动时 `Threads.Recover` → `restoreQueues` 对主线程调用 `syncInputs`。暂停或归档的项目：`next` 发现后把主线程移出 `active`，输入留在账本，恢复时 `wake`。
- `insertLock` 换成循环的 `claimMu`：`next` 认领、`syncInputs`、强制插入、清空、为排队消息打断、`/clear` 新会话都在这把锁下，一条输入不会既插进当前轮又自己开一轮。
- `Busy` = `Threads.Running(主线程)`；`StopTurn` = `Threads.Stop`；`Restart` 先 `Stop` 再 `Engine.Restart`，然后 `wake`；关闭时 `Coordinator.shutdown` 设 `closing`，排队的输入不在旧进程里开跑。
- 门面（`Service`）里按 `AgentLLM` 的分派保留：设计里写的是“逐步删掉”，它们是调用入口，不是循环；后续在 P8 和之后按需要收。两个记录适配器（`threadStore`、`coordinatorSessionStore`）也保留，因为挂在不同引擎上。
- 测试：一致性套件、协调者的全部测试（停止、插入、打断、重启、恢复、压缩、配置变更、自发回合、汇报）不改期望即通过；只有直接拨弄旧 `queues` / `drainSessionInputs` 的五个测试改成用循环（`occupyCoordinator`、`wake`）。`-race -cpu 1,4` 跑整个包。顺手修了 `TestRepeatedFailureDoesNotLoop` 自身的数据竞争（计数器改为 atomic）。
- 真实 CLI 验证（Claude Code 2.1.259，隔离 HOME，脚本化模型）：协调者上，慢回合后排两条消息，停止后按顺序回答；重启后排队的消息在同一会话回答；慢回合加排队消息时 `kill -9`，重启后排队的消息回答，被截断的不重放，中断输入出现在横幅；Q4 脚本（失败的回合、`kill -9`）通过；文件夹会话的 Q2 脚本通过。

### P8 协调者写真实状态（Q5）

- 主线程那一行的 `Status` / `WaitReason` 现在是真的：`Coordinator.publishState`（协调者状态每次变化都经过它）调用 `writeStatus`，按 thread-lifecycle 重算并写入。waiting（有中断的输入）优先于 working，同线程回合中途等审批一致；没有 failed（Q4 把失败变成中断）。项目详情接口直接返回这一行，`coordinatorView` 现推删除；`GET /threads/{主线程}` 读到的也一样。
- 只写两列（`Store.SetThreadStatus`），不整行保存：协调者的会话、轮数、用量由各自的调用写，不走线程的行锁，整行保存会把它们写回旧值（一次实现里出现过：`TestConfigurationSessionResumeAndRecreation` 偶发失败，旧会话被写回）。写状态的调用串行，并在锁内重读状态，所以最后一次写的就是最新状态。
- 启动：`recoverInterrupted` 对仍是 working / waiting 的主线程各重算一次，所以 Claude 自己开的回合在崩溃时被截断（没有输入去唤醒）也不会一直显示 working。
- 用量落库统一：`turnTally.record` 给两种角色共用；只有回合报告了模型时才覆盖 `ReportedModel`。线程因此在一轮报告模型之前就被停下时，保留上一次的模型，不再变成空（P3 记下的差异）。
- 前端：线程面板里“为什么在等你”的提示抽成 `WaitNotice`，协调者的中断提示也用它（等待标记、文字、带边框的按钮：重试 / 跳过 / 重启），不再是单独的警告条。文字仍走 i18n。
- 测试：一致性用例 `StatusFollowsTheLifecycle`（三种角色：回合中 working、之后歇着、应用中途退出后 waiting、发新消息后歇着；关掉 `writeStatus` 时协调者失败，已验证）；服务器测试改为真的让一轮失败，再检查项目详情和 `GET /threads/{id}` 都是 waiting，新消息之后是 idle。
- 真实 CLI（隔离 HOME，脚本化模型）：Q4 脚本在 P8 上通过，并直接读主线程那一行：失败后 waiting，新消息后 idle，慢回合中 working，`kill -9` 重启后 waiting（带原因），新消息后 idle。

### 补记：Claude 自己开的回合与插入的消息（2026-12-07）

- 引擎：Claude 自己开的回合若在上一轮的 run 尚未释放时开始，先记在 `waiting`，上一轮释放时接替（`releaseRun`），会话不会在它运行时显示空闲；所有角色共用。新回调 `OnUnsolicitedTurn` 在该轮第一条记录之前调用。
- 协调者：回答“插入得太晚、上一轮没读到”的消息的那一轮被收养为协调者回合（工具闸门打开、必须回复、结束时落回复），不再拒绝所有 Projects 工具。线程的工具不按回合发放，不需要这一步。详见 [coordinator-session.md](coordinator-session.md)“回合末尾插入的消息”。

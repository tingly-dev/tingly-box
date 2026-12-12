# 线程生命周期：状态机顶层设计

> 状态：**现行设计**（2026-11-21）。线程的状态、转移、谁能关闭线程，以本文为准。
> 改状态、加入口、加规则之前先改本文，再改代码；代码与本文不符时按缺陷处理。
>
> 相关文档：
> - [thread-events.md](thread-events.md)：哪些事件触发什么流程、传给谁（第一版：PR 合并、关闭、冲突；未实现）。
> - [thread-lifecycle.pencil.md](thread-lifecycle.pencil.md)：本设计落地前的代码现状图，含每条转移的行号、判定树、实测结果、缺口 G1–G14。
> - `projects.md` §4.3：本文的摘要。
> - [list-order-and-numbering.md](list-order-and-numbering.md)：编号 `#N` 在 resolve / archive / reopen 中不变；删除后永不复用。
> - [`../../.design/thread-cleanup.md`](../../.design/thread-cleanup.md)：归档和删除（释放 worktree、删分支）。
> - [`../../.design/chat-mode.md`](../../.design/chat-mode.md)：项目之外的只读聊天。它复用线程数据面（`Thread` / `ThreadEvent`）并跑 Claude Code 的只读档位（`Read` / `Glob` / `Grep`，无写/执行/MCP），只使用 `working` / `idle` / `failed` 子集，不进入协调者、waiting、ready 流程。
> - `mcp-tools.md`：工具 URL 的发放和收回；`github-tools.md`：PR 记录（Links）和合并。

## 1 目的与原则

一个线程是一段 Claude Code 会话加上它的工作区。用户在 Overview 上靠状态回答三个问题：**谁在干活、谁在等我、什么做完了等我看**。状态机只为回答这三个问题服务。

四条原则，后文每条规则都能追到其中一条：

1. **一个状态只回答一个用户问题。** 同一个状态不同时表示两件事；显示的状态只由记录下来的事实决定，不由“走了哪条路”决定。
2. **一个规则只写一处。** 同一个判断（例如“歇着时是 ready 还是 idle”）只有一个函数，所有路径都调用它。
3. **关闭可撤销，不删工作。** 关闭只收起会话；worktree、分支、对话记录都保留，Reopen 即恢复。
4. **只有用户能关闭线程。** 系统不自动关闭线程，合并也不关闭线程，线程不能关闭自己，协调者只在用户要求时关闭。做没做完要看工作的实际情况（还有没有未合并的提交、开着的 PR、未提交的改动、后续任务），这个判断属于用户。

## 2 模型

### 2.1 状态字段

线程只有一个状态字段 `Status`，取六个值之一：

| 值 | 一句话 |
|---|---|
| `working` | 在干活 |
| `waiting` | 在等用户 |
| `failed` | 上一轮出错了 |
| `ready` | 歇着，有提交等审阅 |
| `idle` | 歇着，没有要审阅的 |
| `resolved` | 已关闭 |

`ready` 和 `idle` 合称**歇着**：没有一轮在跑，也不在等用户。

### 2.2 事实（决定或解释状态，但不是状态）

| 字段 | 是什么 | 谁写 |
|---|---|---|
| `CommitsAhead` · `FilesChanged` · `Uncommitted` | 分支相对**本地** base 的提交数、改动文件数、是否有未提交改动 | 每轮结束时用 git 读（`Stats`） |
| `MergedAt` | 分支在 Overview 的 Merge 对话框里合并的时间；之后有了新提交就清空（§3.1） | Merge 对话框写；`settle` 清空 |
| `ResolvedAt` | 关闭时间 | 只有关闭（§6） |
| `WaitReason` | waiting / failed 的原因，给用户看 | 写 waiting / failed 的地方 |
| `Links` | 线程用工具碰过的 PR / issue，及其 GitHub 状态 | 只有 Links（后台每分钟刷新开着的） |
| `Queued` · `RunningTasks` | 在排队等并发槽位；后台任务数（从活进程读，不入库） | 线程调度 |

`ArchivedAt`（归档）与状态正交：它只表示“收起来不看”，不改状态，不在本文范围（见 `thread-cleanup.md`）。

## 3 状态契约

| 状态 | 回答的问题 | 契约 | 用户的下一步 | Overview 分组 |
|---|---|---|---|---|
| `working` | 它在干活吗？ | 一轮在跑；或在排队等槽位（`Queued`）；或后台任务在跑 | 等；Stop | Working |
| `waiting` | 它在等我吗？ | 需要用户才能继续；`WaitReason` 必须有内容，并说清用户该做什么 | 回答问题，或发一条消息 | Waiting on you |
| `failed` | 它出事了吗？ | 上一轮出错，`WaitReason` 以 `Failed` 开头 | Retry；或发一条消息 | Failed |
| `ready` | 有东西等我审阅吗？ | 歇着，且 `RestingStatus` 为 ready（§3.1） | 看 diff、开 PR、合并 | Ready for review |
| `idle` | — | 歇着，且 `RestingStatus` 为 idle | 发消息；判断做完后 Resolve | Idle |
| `resolved` | 它结束了吗？ | `ResolvedAt` 有值；没有进程，工具 URL 已收回 | Reopen | Resolved |

### 3.1 歇着规则（唯一）

```go
// db.RestingStatus
ready  ⇐ CommitsAhead > 0 && MergedAt == nil
idle   ⇐ 其余
```

分支上有还没合并的提交，就是有东西等审阅。所有让线程歇下来的路径都调用它：一轮正常结束、Stop、后台任务结束、Reopen、`/clear`、文件夹会话归档、Merge 对话框合并。

`MergedAt` 表示“分支**现在的样子**已经从 Overview 合并”。所以一轮结束时，如果提交数比合并时多了，`settle` 会清空 `MergedAt`：新提交没合并，线程回到 ready，Merge 按钮重新可用。

PR 在 GitHub 上合并、或线程自己用 `merge` 工具合并，都不写 `MergedAt`，线程照样是 ready。这类合并如何让线程和协调者知道，见 [thread-events.md](thread-events.md)。

### 3.2 waiting 与 failed 的分界

- **waiting**：线程停在“用户做一件事就能接着走”的地方。三种来源：
  - 待答的审批 / 提问（进程活着，用户回答即继续）；
  - 上一轮最后一行是 `NEEDS_INPUT: <问题>`；
  - 没有问题可答、但发一条消息就能继续：重启时这一轮正在跑；重启时待答的问题已过期；建 worktree 失败。这时 `WaitReason` 必须写明 “Send a message to continue”，不能留着一个答不了的问题。
- **failed**：上一轮以错误结束（轮次出错、profile 不可用、会话启动失败）。**failed 是可重入状态，不是终态**：发一条消息、Retry、Restart、Resolve/Archive 都允许（§13）。Retry 在原处重跑这一轮；本进程不记得这次失败时（重启后，或失败发生在回合启动之前），Retry 把线程最后一次收到的消息（没有则任务）作为新回合重发。发消息总会恢复：会话文件不存在时，下一轮改为开新会话，而不是永远失败（§13.2）。

不做超时：在等用户的线程，等多久都还在等用户。

## 4 状态图

```mermaid
stateDiagram-v2
    [*] --> working: 创建
    working --> waiting: 提问 · NEEDS_INPUT
    working --> failed: 出错 · 启动失败
    working --> resting: 正常结束 · Stop
    waiting --> working: 回答 · 发消息
    failed --> working: Retry · 发消息
    resting --> working: 发消息 · 后台任务开始
    waiting --> resting: /clear
    failed --> resting: /clear
    resting --> resting: Merge 对话框合并（记 MergedAt）
    state resting {
        ready
        idle
    }
    note right of resting: 进入时由 RestingStatus 选 ready 或 idle
    working --> waiting: 重启（Recover）
    working --> resolved: 用户关闭
    waiting --> resolved: 用户关闭
    failed --> resolved: 用户关闭
    resting --> resolved: 用户关闭
    resolved --> resting: Reopen
```

一条线程依次经过四个阶段：

1. **创建**：协调者 `start_thread`、用户采纳提议卡、用户新建、IM 开新会话。从 working 开始。
2. **运行**：在 working 与 waiting / failed 之间往返，直到一轮正常结束或被停下。
3. **歇着**：ready 或 idle。发消息、后台任务开始都回到 working。合并只记录事实，不离开歇着。
4. **关闭**：resolved，只由用户决定。发给它的消息一律拒绝（`ErrResolved`：“reopen it first”）；Reopen 后回到歇着。

## 5 转移表（完整）

表外没有别的转移。加一行先改这里。

| # | 从 | 到 | 触发 | 写状态的函数 |
|---|---|---|---|---|
| T1 | — | working | 创建线程 | `Threads.Start`、`startFolderThread` |
| T2 | working | waiting | 审批 / 提问挂起 | `threadPrompter.wait` |
| T3 | working | waiting | 最后一行 `NEEDS_INPUT:`（项目线程） | `settle` |
| T4 | working | failed | 轮次出错；profile 不可用；会话启动失败 | `settle`、`turnLaunch`、`startFolderThread` |
| T5 | working | 歇着 | 一轮正常结束、后台任务也结束；Stop | `settle`、`stoppedBeforeTurn`、`release`（后台报告）→ `RestingStatus` |
| T6 | waiting | working | 回答审批 / 提问 | `threadPrompter.wait`（收到回答后） |
| T7 | waiting · failed · 歇着 | working | 发消息（网页、IM、协调者 `message_thread`）；Retry（只对 failed） | engine `SetRunning`；`Retry` |
| T8 | 歇着 ⇄ working | | 后台任务在歇着的线程里开始 / 全部结束 | `syncBackground` → `RestingStatus` |
| T9 | waiting · failed | 歇着 | `/clear` 开新会话 | `db.RotateThreadSession` → `RestingStatus` |
| T10 | working | waiting | 重启时这一轮正在跑 | `Recover` |
| T11 | waiting | waiting | 重启时待答的问题过期：原因改写为可继续的说明 | `Recover` |
| T12 | working | waiting | 创建时建 worktree 失败（这一轮还没开始） | `Threads.Start` |
| T13 | 歇着 | 歇着 | Merge 对话框合并：记 `MergedAt`，按 `RestingStatus` 重选（通常 idle）。waiting / failed 的线程状态不变 | `markMerged` |
| C1 · C2 · C3 | 任何非 resolved | resolved | 关闭（§6） | `close` |
| O1 | resolved | 歇着 | Reopen | `Reopen` → `RestingStatus` |

## 6 关闭与重开

### 6.1 谁能关闭

| # | 谁 | 入口 | 条件 |
|---|---|---|---|
| C1 | 用户 | 线程菜单 Resolve；看板多选批量 Resolve | 无 |
| C2 | 用户 | 项目线程 Archive（关闭并释放 worktree） | 不在跑、不在排队、没有未提交改动（`thread-cleanup.md`） |
| C3 | 协调者 | `resolve_thread` | 只在用户要求时（工具描述：“a merged PR alone does not mean the thread is done”）。工具本身不检查（§11） |

以下**都不**关闭线程：

- **系统**：没有任何定时或事件规则会关闭线程。（原先 idle 7 天自动关闭的规则已删除。）
- **合并**：Merge 对话框、线程的 `merge` 工具、GitHub 上的合并，都只记录事实（T13、Links）。合并有风险，合并之后还可能有未合并的提交、别的开着的 PR、未提交的改动、后续任务，要由用户看过再决定。
- **线程自己**：做完是用户的验收，线程只知道自己交了什么。

**重开**（O1）只有用户能做：线程菜单 Reopen。协调者没有重开工具。

### 6.2 关闭做什么（唯一路径）

所有关闭入口都经过同两个函数，副作用完全一致：

```
endProcess(t)   停当前一轮（等它收尾，最多 SessionCloseTimeout）→ 回收进程
close(t, mark)  写 resolved + ResolvedAt（已有则保留）+ mark 的附加字段，一次保存
                → IM 绑定交还父线程 → 删 library/.tmp/<thread> → 收回工具 URL
```

调用方持有线程的 lifecycle 锁，期间不会有新会话启动。各入口只在 `mark` 里加自己的字段：

| 入口 | mark | 额外 |
|---|---|---|
| Resolve（C1、C3） | — | — |
| Archive（C2） | `ArchivedAt`、`WorktreeFreedAt` | 保存前释放 worktree；记一条系统事件 |

不删的：worktree（Archive 除外）、分支、对话记录、Library 的上传和产出。

### 6.3 重开做什么

`Reopen`：只对 resolved 的线程生效（其他状态原样返回，不写任何东西）；清空 `ResolvedAt`，按 `RestingStatus` 回到 ready 或 idle，记一条 “Reopened.”。进程和工具 URL 在下一轮重新建立；IM 绑定不迁回，`#N` 仍可直达。项目主线程不能重开（`ErrNotWorker`）。

### 6.4 合并做什么（不关闭）

`Threads.Merge`（Merge 对话框）：

| 情况 | 做什么 |
|---|---|
| squash 成功 | PR 记为 merged；`markMerged` 记 `MergedAt`，歇着的线程按 `RestingStatus` 重选，记一条 “Squash-merged PR #N …”。进程、工具 URL、IM 绑定都不动：线程还能接着干活 |
| 线程已用 `merge` 工具合并过，且分支之后没动（没有开着的 PR、本地没有未推送的提交，`mergedAsPushed`） | 不再请求 GitHub，只 `markMerged` |
| 合并后又有新提交 | 走正常合并：推送、开新 PR、squash |
| merge request | 只开 PR，线程不变 |
| GitHub 拒绝 | 如实报错，PR 保持打开，线程不变 |

## 7 系统规则

系统只在启动时改状态（`Recover`），而且只改“这一轮”的部分，从不关闭线程：

- working → waiting，原因 “Interrupted when tingly-project stopped. Send a message to continue.”
- 待答的审批 / 提问标为 expired，线程原因改为 “The question expired when tingly-project stopped. Send a message to continue.”
- 排队中的消息保留（worker-loop.md Q2）：队列每次变化都写进 worker inputs 账本，启动后按原顺序放回，第一条随即开跑（线程回到 working）；held 卡片在轮到之前一直是 held，可以收回。暂停、归档或关闭了的线程则丢弃它们，与当时 Stop 的效果相同。正常退出时队列不再在旧进程里开跑。

**协调者（项目主线程）。** 它也写真实的 `Status`（worker-loop.md Q5），只用其中一部分：有中断的输入等用户决定时是 waiting（原因 “An interrupted message needs your decision …”，优先于在跑的回合，同线程回合中途等审批一样），有回合在跑或排着时是 working，否则 idle。没有 failed（失败的回合让输入成为中断，Q4），也不会 resolved。只写 `status`、`wait_reason` 两列（`SetThreadStatus`），每次协调者状态变化（`publishState`）时重算；启动时 working / waiting 的主线程各重算一次。

另有每分钟的 `CheckStalled`：working 且 20 分钟无活动时报告协调者，**不改状态**。

## 8 通知

| 转移 | 协调者 | IM 聊天 |
|---|---|---|
| 一轮正常结束（T5） | 收到报告 finished | 协调者在线时由它回复；离线时推 “Finished: …” |
| NEEDS_INPUT（T3） | 收到报告 needs_input | 推 “Needs you … Reply with #N” |
| 审批 / 提问（T2） | 不收 | 推审批 / 提问卡 |
| 出错（T4） | 收到报告 failed | 推 “Failed: …” |
| 20 分钟无活动 | 收到 stalled | 不推 |
| Merge 对话框合并（T13）、关闭、重开、重启 | 不收；下一轮从线程列表看到 | 不推 |
| 线程开的 PR 在 GitHub 上被合并 / 被关闭（`merge` 工具合并也算）。**不改状态** | 收到 github 事件 pr_merged / pr_closed（线程已 resolved、项目暂停则只记录） | 不直接推；协调者在线时由它的回复到达 |
| 线程开的 PR 进入合并冲突。**不改状态** | 默认不收：卡片上显示冲突和“解决”按钮，线程表里有 `merge=conflicts`（thread-events.md §11）。项目打开“冲突通知协调者”时收到 pr_conflicts（`needs_user`，同一 PR 30 分钟内最多一次，记在链接上；离开冲突只记录） | 默认不推。开关打开时协调者发决策卡；离线、或它没发卡也没回复时推一行折叠消息 |

哪些事件值得送给线程、协调者或用户，见 [thread-events.md](thread-events.md)。

## 9 其他线程种类

| | 项目线程 | 文件夹会话 | 项目主线程（协调者） |
|---|---|---|---|
| 状态机 | 本文 | 本文，差异如下 | 不适用 |
| NEEDS_INPUT | 是 | 否：一轮结束直接歇着 | — |
| Archive | 关闭并释放 worktree | 只加标志，不关闭；working / waiting 改为歇着，其余保留（failed 仍 failed） | — |
| 给已关闭的线程发消息 | 拒绝 | IM 发来时在同一文件夹开新会话；网页拒绝 | — |

纯 Chat 复用线程的数据面，但只使用 `working` / `idle` / `failed` 三个值：没有协调者、`ready`（无提交）或 `waiting`（只读工具免审批），跑 Claude Code 的只读档位；见 [`../../.design/chat-mode.md`](../../.design/chat-mode.md)。

项目主线程的显示状态由协调者队列推出（`coordinatorView`：忙时 working，有中断的输入待决定时 waiting，否则 idle），从不 resolved。

## 10 不变量与测试

harness 在每个场景结束时检查（`internal/harness/invariants.go`）：

| 名字 | 规则 |
|---|---|
| `status.resolved-consistent` | resolved ⇔ `ResolvedAt` 有值 |
| `status.rests-by-one-rule` | ready / idle 的线程，状态等于 `RestingStatus` |
| `status.ready-has-commits` | ready 的线程分支上有提交 |
| `wait.has-reason` | waiting 的线程有原因 |

单元测试覆盖本文的每条规则（`thread_rest_test.go`、`threads_test.go` 的 Merge 用例）：
- 歇着规则；
- Stop 后有提交是 ready；
- Merge 对话框合并过的线程，Reopen 和新一轮都是 idle；
- 合并不关闭线程、不收回工具；合并后的新提交回到 ready，再合并会开新 PR；
- 合并不改变 waiting 的线程；
- 线程用工具合并过后点 Merge，只记录、不再请求 GitHub；
- 重启后不留答不了的问题。

每条都做过变异检查：把对应改动退回，测试失败。

## 11 已知限制与暂缓

**已知限制**（现有行为，本文不改）：

- Retry 不认本进程没见过的失败：重启后，或失败发生在回合启动之前（profile 不可用、sandbox 起不来），Retry 不能“在原处重跑”，改为把线程最后一次收到的消息（没有则任务）作为新回合静默重发（§13.3）。原回合里已经发生、没落进 transcript 的阶段不会被重放；这与发一条同样的消息等价。
- `CommitsAhead` 对本地 base 计算。GitHub 上 squash 合并后本地 base 不变，没走 Merge 对话框的合并不会让线程变成 idle。
- 协调者 `resolve_thread` 的“只在用户要求时”只写在工具描述里，工具本身不检查（G5）。
- 协调者没有 Retry/Restart 工具：恢复失败线程靠 `message_thread`（发消息总会恢复，§13.2）。给协调者加重试入口是产品决定，暂缓。

**暂缓**（新需求，本轮不引入；要做先改本文的模型）：

- 让 GitHub 上的合并、关闭、评审、CI 变化被线程和协调者感知（G1、G2、G13）：见 [thread-events.md](thread-events.md)。
- 协调者的重开工具（G6）。
- 建 worktree 失败改记 failed（G9）：要先让 Retry 对没跑过的轮次有意义。

**不做**（用户决定，2026-11-21）：

- 任何自动关闭：合并后自动关闭、空闲若干天自动关闭（G3、G4 的方向）。
- 线程声明“做完了”或关闭自己（G12）。

## 12 本次合理化（2026-11-21，PR #2733）

落地前的代码与上面的设计不一致的地方，已按设计改正，只用已有的状态和规则：

| 缺口 | 之前 | 现在 |
|---|---|---|
| G10 | Stop 后一律 idle，有提交也不进 ready | Stop 后按 `RestingStatus` |
| G11 | ready / idle 有两种算法：轮次结束只看提交，Reopen 和 `/clear` 还看 `MergedAt` | 一个 `db.RestingStatus`，所有路径调用 |
| G14 | 关闭路径各写各的；Merge 对话框关闭时不回收进程、不收回工具 URL | Resolve 和 Archive 共用 `endProcess` + `close`；合并不再关闭 |
| — | Merge 对话框合并后线程自动 resolved；idle 7 天自动 resolved（会关掉有开着的 PR 或未提交改动的线程，G4） | 都删除：只有用户能关闭线程 |
| — | `MergedAt` 一旦写上就不变，合并后的新提交显示 idle，Merge 只说 “already merged” | 合并后的新提交清空 `MergedAt`，回到 ready，可以再合并 |
| G8 | 重启后问题已过期，线程原因仍是 “Approve: …” | 原因改为可继续的说明 |
| — | 协调者工具描述：“用户说了，或工作已合并”时可以关闭 | “只在用户要求时”，合并本身不代表做完 |

G7（重启中断）保留 waiting：发一条消息即可继续，符合 §3.2；改成 failed 会出现一个重启后用不了的 Retry 按钮。

## 13 失败线程的恢复（2026-11-29）

### 13.1 问题

线程以错误结束（`failed`）后，发消息仍然失败，于是“既不能继续，也不能重试，重启也没用”。复现：第一轮在 CLI 写出会话文件之前就出错（进程启动失败、模型认证失败、上游不可用、崩溃），`Turns` 已 +1；之后每一轮都用 `--resume <session-id>` 续一个并不存在的会话，CLI 报 “No conversation found with session ID …”，线程再次 `failed`。发多少次消息都一样。Retry 另有一个缺口：引擎只在内存里记失败（`engine.lastTurn`），应用重启后、或失败发生在回合启动之前，Retry 报 `ErrNoFailedTurn`。

根因都在“恢复动作把线程又送回同一个失败”：

| 位置 | 问题 |
|---|---|
| `threads.go` `begin`（`t.Turns > 0` 决定 `resume`） | 失败也计入 `Turns`；`Turns` 只说明“跑过一轮”，不说明“会话文件存在” |
| `agentboot/engine/turn.go` `runTurn` | resume 失败被当成普通回合失败，没有“会话不存在就开新会话”的兜底 |
| `threads.go` `Retry` | 引擎不记得这次失败时直接返回 `ErrNoFailedTurn`，UI 上的 Retry 变成死按钮 |

### 13.2 发消息总会恢复（引擎自愈）

`runTurn` 里，如果这一轮用了 `--resume` 却以“会话不存在”结束（Claude Code 的 “No conversation found with session ID …”，且错误里带着**本会话的 id**），引擎**丢弃 resume，用同一个 session id 重新启动一轮**（`--session-id`，全新会话），只重试一次，并在 transcript 记一行说明。会话加载不到就说明这一轮什么都没做，重跑安全（没有副作用）。一次性回合和常驻进程两条路径都走这个兜底；prompt 为空的恢复启动（resume-interrupted）没有可重发的内容，不做兜底。要求匹配 CLI 原文并带本会话 id，是因为 “session not found” 也出现在无关错误（OAuth/MCP 的会话）里，那些回合可能已有副作用。协调者（主线程）走同一个引擎，因此这条兜底也覆盖“向协调者发起任务后进程立刻挂掉、重试时会话文件已不在”的情况。

因此：failed 线程发一条消息（网页、IM、协调者 `message_thread`）总会开始一轮；会话还在就续上，不在就新建。哪些失败仍不可恢复见 §13.5。

### 13.3 Retry 的两条路

- 引擎记得这次失败（本进程内）：沿用原语义——有输出就 resume 中断的回合，没有输出就重发 prompt。
- 引擎不记得（重启后，或 `Turns == 0` 的启动失败）：Retry 取线程**最后一次收到的用户消息**（没有则 `Task`），静默地作为一个新回合重发（不新增用户事件）。文本、附件和来源都按原消息还原：协调者的消息仍标记为转述，agent 不会把它当作用户的授权。等价于用户自己再发一遍。这不是“在原处重跑”，不会重放原回合里未落盘的阶段；UI 文案按“重试”呈现即可。

Retry 与发消息走同一套准入（`sendable`）：项目暂停 / 归档、线程归档 / resolved 时同样拒绝，不会在暂停后面偷偷开一轮。

Restart 不变：关掉进程，下一轮在新进程里 `--resume`；若会话已不存在，§13.2 的兜底会开新会话。Resolve / Archive 不变（Archive 仍要求没有未提交改动）。

### 13.4 槽位与风暴

- 失败回合结束时 `turnEnded` 照常 `slot.release()`、清 `active`；不会占着并发名额。测试覆盖：limit=1 时失败的线程让出槽位，排队的线程随即开始。
- 没有新的自动重试：失败不会自己再跑一轮；§13.2 的兜底只在一次回合内部重试一次（“会话不存在”），不会形成失败-重启风暴。Retry/Restart 都需人工触发。

### 13.5 边界（仍然不可恢复）

- 仓库目录或 worktree 被删、分支被删：新一轮无法启动，线程保持 failed，原因里写明；恢复要用户修好目录或重开线程。
- 项目暂停 / 归档、线程归档 / resolved：分别按既有规则拒绝（`ErrPaused` / `ErrArchived` / `ErrThreadArchived` / `ErrResolved`）。
- 持续性的上游 / 配置错误（profile 不可用、密钥失效）：每次尝试都会如实失败；系统不自动重试，原因可见，用户修好后 Retry 或发消息即可。


## 14 线程启动：准入、排队与失败原因（2026-12-05）

### 14.1 现象与根因

2026-12-05 08:57–10:09 UTC 多个新线程刚创建就 `failed`，报告只有 “agentboot: claude process exited with code 1: exit status 1”，看起来像崩溃。服务日志里每一次都是：`runner.Open: starting claude (persistent)`，几秒后 `runner.Execute: starting claude`，约 300 ms 后 exit 1。

根因不在项目的并发上限（`limiter` 一直是排队的，见 §2.2 `Queued`），而在它下面的**进程池**：

1. 线程的常驻进程池（`threadPoolConfig`）全机只有 `MaxRunningSessions = 10` 个位置，所有项目、所有文件夹共用；而项目各自的并发上限（当时 else-pack 12、tb-perf 8、tb 6……，最大可设 100）之和远大于 10。项目的 limiter 放行了一轮，池却满了（全是在跑回合的进程，没有可驱逐的空闲进程）。
2. 引擎的 `openPersistentTurn` 先 `agent.Open`（进程已带着 `--session-id X` 和 prompt 启动），**之后**才 `pool.Open`；池满返回 `ErrFull`，引擎关掉刚启动的进程，按“什么都没发出去”的约定退回一次性 `Execute`。
3. 但那个进程已经收到 prompt、写了会话文件。一次性回合用同一个 `--session-id X`（不带 resume）启动，Claude Code 立即拒绝：`Error: Session ID X is already in use.`，exit 1（`$TMPDIR` 隔离 HOME 下用真实 CLI 复现过）。
4. 这句 stderr 没人读（进程 stderr 直接接到服务的 stderr），所以报告只剩 “exit status 1”。

“10:07 同时开了好几个”正好让池满；稍后给同一线程发消息能成功，是因为那时池里有了空位。start_thread 返回 “Project settings changed while this response was running” 是另一件事：协调者回合期间项目设置变了，工具调用被拒一次（#2897），什么都没做，也没有建线程。

### 14.2 修复

| 层 | 改动 |
|---|---|
| `agentboot/pool` | 新增 `Reserve` / `Unreserve`：先占位置（必要时驱逐空闲进程），再启动进程；`Open` 填自己的预留，不再在池满时拒绝已启动的进程。预留计入 `MaxSessions`。 |
| `agentboot/engine` | `openPersistentTurn` / `openResident` 先 `Reserve`。池满时**还没启动任何进程**，退回一次性回合是安全的（session id 没被占），一轮照常跑在池外——即“池满走 one-shot”这条既有约定真正成立。 |
| `agentboot` 进程层 | `Execute` / `Open` 给进程 stderr 套 `stderrTail`（照旧转发到原去处，同时保留最后 2 KB）。`ProcessError.Stderr` 带上它，`Error()` 末尾附 `; stderr: …`；常驻进程意外退出时 terminate reason 同样附 stderr（主动 Close 的不附）。 |
| `projects` 失败文案 | `crashText`：`Claude Code exited with code N: <stderr 摘要>`；没有 stderr 时写明 `and printed no reason`；常驻进程中途退出写 `Claude Code stopped before the turn finished (…)`。卡片 `wait_reason`、协调者的 failed 报告都用它。 |
| `projects` 排队可见 | limiter 的等待者带线程 id，`place(id)` 给出位置；`db.Thread.Queue`（不入库，`Annotate` 填）= `{position, waiting, running, limit}`。系统提示、`list_threads`、`get_thread` 里排队线程读作 `status=queued(position 2 of 3 in line, 4/4 threads running; starts on its own)`，`list_threads status=queued` 可筛。线程卡副标题：`Queued #2 of 3 · limit 4/4 running`。 |
| `start_thread` 结果 | 等 `begin` 做完准入决定（`activeThread.admitted`，最多 2 s，决定本身不做 I/O）后回答：`started thread #N …` 或 `queued thread #N …; it has not started. Queued: 4/4 threads running in this project (its thread concurrency limit), position 2 of 3 in line. It starts on its own when one finishes.`；structured content 加 `state`（started / queued）和 `position`。 |
| 设置变更拒绝 | 文案改为说明改了哪些设置、这次调用什么都没做、不是线程失败、再调一次就会通过。 |

### 14.3 线程启动的状态与转移

```
start_thread / 发消息
   │
   ▼
 begin ──limiter 有位──▶ working（回合在跑）──▶ turnLaunch ──▶ engine
   │                                                       │
   └─limiter 满──▶ working + Queued（status=queued，位置可见）│
                     │ 有回合结束 / 上限调高                  │
                     └──────────────▶ working ─────────────┘
engine：Reserve 池位 ─有位─▶ 常驻进程
                    └─池满─▶ 一次性进程（池外，同一 session id 安全）
回合结束：成功 → ready/idle/waiting；进程退出 → failed（exit code + stderr）
协调者工具因设置变更被拒：不建线程、不改状态，协调者重试即可
```

`Queued` 只是 `working` 的一个事实（§2.2），不是新状态：卡片、分组、通知都不变，只多了位置。机器级的池上限不对外显示为“排队”：池满时这一轮以一次性进程运行，用户设定的项目上限才是用户可见的那个上限。

### 14.4 与 Worker 基座的关系

另一线程在设计 Thread / Coordinator / 工作区 Chat 共用的 Worker 循环（`coordinator-session.md` 与新的 worker-loop 设计）。本次改动只落在准入层：`limiter`（项目上限、位置）和引擎的“先占池位再启动”。在 Worker 基座里，这对应 Worker 的 admission 阶段：`acquire slot → reserve process → launch`，它的结果（started / queued + place / failed + 原因）就是 Worker 对调用方的启动回执。`Admission` / `admitted` 是这个回执的雏形，搬进基座时可以原样成为 Worker 的接口；`crashText` 属于 Worker 的失败归因，三种 Worker 共用。

### 14.5 测试

- `agentboot/engine/pool_full_test.go`：仿 CLI 的 agent（同一 session id 第二次不带 resume 启动即 exit 1 并在 stderr 说明）。修复前失败且报错与线上一字不差，修复后池满的新会话以一次性回合完成，且没有为它启动常驻进程。
- `agentboot/pool`：`Reserve` 计入容量、驱逐空闲进程、`Open` 填预留、`Unreserve` 归还。
- `agentboot/stderr_tail_test.go`：一次性与常驻两条路径的错误都带 stderr。
- `projects/internal/project/thread_admission_test.go`：上限 1 时 start_thread 依次返回 started / queued(1) / queued(2)，`list_threads`、系统提示、`Thread.Queue` 显示位置，槽位释放后排队线程自己开始、位置前移；崩溃回合的卡片和报告带 exit code 与 stderr。
- `configuration_test.go`：设置变更拒绝文案说明“什么都没做”和改了什么。

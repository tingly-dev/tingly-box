# Projects（协调者 + 线程）设计

> 调研：[`.research/claude-projects.md`](../.research/claude-projects.md)。本文是 tingly-project 对**新版 Claude Projects**（2026-09 重新设计）的复刻设计。
> 旧版"文件夹式 Projects"（知识库、项目对话）的实现被本设计取代并移除。
> 线程编号 `seq`、列表展示顺序与处理顺序的区分见 [list-order-and-numbering.md](list-order-and-numbering.md)。

## 1. 产品定位

一个本地运行的"幕僚长"：用户把一串持续冒出来的工作丢进**一个对话**，协调者把它们拆成并行的**线程**（Claude Code 会话），
每个线程在自己的 git worktree 分支上干活，做完向协调者汇报。用户走开，回来只看 **Overview 里"等你处理"** 的部分，并在本地 review diff、合并。

和官方的差异定位（官方当前的空白，见调研 §7.8）：

| | 官方 | tingly-project |
|---|---|---|
| 线程跑在哪 | 云端（本地需 Remote Control） | **本机**，每个线程一个 git worktree |
| 模型 | 仅 Anthropic | 任意：通过 Tingly Box 网关路由，协调者和线程可分别选模型 |
| 代码托管 | 仅 github.com | 任意本地 git 仓库；有 remote 时线程可推送自己的分支并开 PR（见 §4.5） |
| 入口 | 网页、桌面、手机 | 本地网页（P2：IM） |

## 2. 体验要素（必须复刻）与 MVP 取舍

| 体验要素（调研 §4） | MVP | 说明 |
|---|---|---|
| 一个对话入口 + 协调者路由（就地回答 / 新线程 / 交给已有线程 / 一条多任务拆多线程） | ✅ | 协调者 = LLM + 工具 |
| 线程卡片出现在对话里（标题 + 状态，可点开） | ✅ | |
| Suggested threads（提议后由用户启动，可全部启动） | ✅ | `propose_threads` 工具 |
| 线程 = 完整 Claude Code 会话，独立分支 | ✅ | agentboot + git worktree |
| Overview：按状态分组，"Waiting on you" 为核心，按钮带小红点 | ✅ | |
| 打开线程：看过程、直接发消息、回答审批、停止 | ✅ | |
| 审批只在线程内回答；"仅此一次 / 本线程同类都允许" | ✅ | |
| 线程完成后向协调者汇报，协调者发更新 | ✅ | |
| 项目指令（≤16,000 字符，线程与协调者都收到） | ✅ | |
| 项目记忆 = 文件（`MEMORY.md` 索引 + 文件），Claude 自己写，设置里可看可改 | ✅ | 协调者 `remember/forget` 工具；线程直接写记忆目录 |
| 自然语言调节自主度，偏好写入记忆 | ✅ | 由协调者提示词 + 记忆实现，不做开关 |
| "缺东西就说缺什么然后停下"，线程需要输入时进入 Waiting on you | ✅ | 线程以 `NEEDS_INPUT:` 行结尾 |
| Goal（一句话目标） | ✅ | |
| 仓库（本地路径）、文件库 Library（上传文件 + 线程产出） | ✅ | |
| 协调者模型 / 线程模型分别设置 | ✅ | |
| Pause / Archive / Delete | ✅ | 暂停和归档都会停止全部线程、关闭其会话进程并撤销其工具入口（MCP capability URL，见 `mcp-tools.md`）；恢复或取消归档后，线程的下一轮用新进程和新入口；归档另外解绑 IM 聊天并告知。删除是软删除：先做归档的全部步骤，再从应用中隐藏（记录保留、可恢复），磁盘上什么都不删，只列出剩下的路径（不给命令），见 [project-deletion.md](project-deletion.md) |
| 用量按线程 / 按模型 | ✅ 基础版 | 记录 token |
| Review：diff + 合并（"Merge…"：squash 或 merge request，仅此二种） | ✅ | 见 4.7 |
| 线程推送自己的分支并开 PR（任务、项目指令或用户要求时；不自行合并） | ✅ 仅靠 prompt | 由模型自己选工具；失败如实报错 |
| PR 自动修 CI / 回复 review | P2 | |
| Routines（定时） | P2 | |
| Setup recommendations / 首个项目自动探索线程 | P2 | |
| 从已有会话 "Continue as project" | P2 | |
| IM 通知与审批（imbot） | P2 | tingly-box 已有能力 |
| 共享 / 多用户 | ✗ | 官方也是单用户 |

## 3. 概念与命名（全局唯一，UX 原则 3）

- **Project**：一个长期目标及其工作流。
- **Conversation**（项目对话）：用户 ↔ 协调者的唯一对话。UI 文案：英文 "Conversation"，中文"项目对话"。
- **Coordinator**：项目对话里的 Claude。
- **Thread**：一个工作会话（Claude Code）。不叫 session/task/agent。
- **Overview**：线程状态面板。
- **Library**：上传文件 + 线程产出文件。
- **Memory**：记忆文件。**Instructions**：项目指令。**Goal**：一句话目标。

## 4. 架构

```
Browser ──REST──▶ HTTP modules (project / thread / channel；独立版另有 settings / conversation)
   ▲                        │
   └──SSE /projects/:id/events ◀── Hub（项目内事件广播）
                            │
                 ┌──────────┴───────────┐
           Coordinator（项目主线程）       Threads（共用回合循环，worker-loop.md）
           Claude Code 会话 + Projects MCP   agentboot/engine → claude CLI
                 │                         git worktree / prompter / 汇报
                 └────── Store (SQLite) + 项目目录（memory/、library/、worktrees/）
```

### 4.1 项目目录（`$DATA/projects/<id>/`）
```
memory/MEMORY.md, memory/*.md   记忆（Claude 写，用户可改）
library/                        上传文件；线程产出写到 library/outputs/<thread-slug>/
worktrees/<thread-id>/          旧线程的 git worktree 和无仓库线程的空工作目录；新线程的 worktree 在仓库的 .claude/worktrees/（见 workspace.md）
threads/<thread-id>.settings.json  线程的 Claude Code 设置（additionalDirectories 等）
```

### 4.2 数据模型
> 统一线程模型后的变化见 `../../.design/projects-sessions.md`：项目对话不再有单独的表，是主线程的事件；`worktree` 改名 `cwd`；工作目录是 `type=folder` 的项目。下面按新名字写。

- `projects`: id, name, type(project|folder), path(folder 的规范化路径), main_thread_id, goal, instructions, repos(JSON `[{path, base_branch}]`), coordinator_model, thread_model, thread_permission_mode, paused, starred, archived_at, timestamps。
- 项目对话 = 主线程（`agent=llm`）的 `thread_events`：kind(user|assistant|thread_started|suggestions|thread_update|error)，没有 role，由 kind 推出。旧的 `project_messages` 表迁移后只读保留一个版本。
- 线程回报（`thread_update`）照常传给协调者；对话里按发生的先后各占一条很淡的折叠行（状态、线程名、结果，点开看回报正文），线程卡片只负责实时状态；对话下方有前端开关可隐藏这些行（仅存本机 localStorage）。
- `threads`: id, project_id(必填), parent_id, seq(项目内序号，主线程为 0), agent(llm|claude-code), title, task, status, wait_reason, repo_path, base_branch, branch, cwd, session_id, model, last_report, commits_ahead, files_changed, input/output tokens, origin(coordinator|suggestion|user), pinned_at(置顶时间，按它排“最新置顶在前”；只由 `SetThreadPinned` 写，不改 `updated_at`), timestamps, resolved_at。
- **线程自己的启动设置**（`profile_override` / `model_override` / `effort_override` / `permission_mode`）：线程创建时（`Threads.Start`）从项目当前的 `thread_profile` / `thread_model` / `thread_effort` / `thread_permission_mode` **复制**到线程行上，之后每一轮、`--resume`、终端接管（Handoff）都只读线程自己的值，不再回看项目。所以改项目的“线程默认设置”只影响之后新建的线程；单个线程在自己面板里的修改也只改它自己。空的模型/effort 表示该 profile（或连接）的默认值，不再表示“跟随项目”；“项目默认”选项（`SetWorkerProfile inherit`、`SetPermissionMode("")`）是**一次性重新复制**项目当前的值，不是链接。字段名保留 `*_override` 只是为了接口兼容。
  - 项目设置 → 模型配置 → **重置所有线程的模型选择**是显式例外。先保存模型，再预览受影响数和目标，确认时事务复核默认值和数量；只把该项目工作线程的 `profile_override` 和 `model_override` 置为 `NULL` 和空串。这个组合表示每轮、`--resume` 和 Handoff 都读项目当前的 profile 和模型，直到线程重新独立选择。非空指针指向空串仍是固定使用连接。无需解析失效的旧引用；不动协调者、历史、effort、权限或正在执行的轮次。普通 `SaveThread` 不写这两列，防止旧快照撤销重置。
  - 起因：#2274 起这些字段为空即“继承项目”，于是项目默认一改，所有没单独设置过的老线程（含已运行的）下一轮都跟着变，会话中途换模型还会让 prompt cache 失效。
  - 迁移（`db.pinThreadSettings`，只跑一次，标记 `migrations.thread_settings_pinned`）：以前“跟随”的线程拿到**迁移时**项目的当前值（创建时的值从未存过，这是能得到的最接近的值）；线程自己已设的 profile / 模型 / 权限模式保留；协调者主线程不动。空的 effort 与“跟随”无法区分，同样取项目值。folder 线程只补权限模式（它们的模型和 profile 本来就存在线程上）。
  - 模型 / profile 变更与 prompt cache：线程自己改模型仍走 `set_model`，缓存失效是用户显式换模型的代价；只有明确重置为跟随项目的线程才会随项目改动。
- `thread_events`: 线程过程。kind(user|assistant|tool_use|tool_result|approval|ask|system|error|report|thread_started|suggestions|thread_update), content, payload, source(空=网页|im|thread|system), source_ref, source_platform, source_chat_id, created_at。
- 新线程的目录是 `threads/<thread-id>/`（旧线程保留 `cwd` 里记的 `worktrees/...`）。
- 新增配置项放在文件、`projects` 列还是独立表，按 [config-storage.md](config-storage.md) 的判据决定；不要把每张设置卡片做成一张表。

### 4.3 线程状态（与官方 Overview 分组一致）

摘要。状态、转移、谁能关闭线程以 [thread-lifecycle.md](thread-lifecycle.md) 为准，改状态先改那里。

| 状态 | 进入条件 | Overview 分组 |
|---|---|---|
| `working` | 一轮在跑、排队等槽位，或后台任务在跑 | Working |
| `waiting` | 有待回答的审批/提问；或上一轮以 `NEEDS_INPUT:` 结尾；或重启时正在跑、问题已过期、建 worktree 失败（`wait_reason` 说明发消息继续） | **Waiting on you** |
| `failed` | 上一轮出错（`wait_reason` 以 `Failed` 开头）；Retry 或发消息继续 | Failed |
| `ready` | 歇着（一轮结束或被停下），分支上有没从 Overview 合并过的提交（合并后的新提交也算） | Ready for review |
| `idle` | 歇着，无待审内容 | Idle |
| `resolved` | 只由用户关闭（线程菜单、批量、Archive）；协调者只在用户要求时。系统不自动关闭，合并也不关闭 | Resolved（可重开） |

（官方的 Landing 对应"PR 已批准排队合并"，本地合并是同步动作，MVP 不需要该状态。）

### 4.4 线程运行
- 线程用 `agentboot/engine` 跑，和原来 Tingly Box 的 Desk 是同一个会话引擎（Desk 现已并入 Projects，成为工作目录）（`claude` CLI，stream-json，`--resume` 续会话，`PermissionPromptTool: stdio`）。引擎负责进程、转换和后台任务；本仓库只做线程这一层：排队、项目并发上限、线程内审批、每轮汇报。引擎按 Claude 会话 id 认线程（`Thread.SessionID`）。
- **常驻进程**：每个线程保留一个常驻 `claude` 进程（池上限 10，默认空闲 30 分钟回收，可用 `--thread-idle-timeout` 或 `projects.Options.Sessions` 配置，之后的轮次带 `--resume` 重开；协调者的常驻进程另有一个池和更长的空闲时间，见 `coordinator-session.md` 的“进程生命周期”）。后台任务（后台命令、子代理）因此能活过发起它的那一轮；任务结束后 Claude 自己接着跑的那一轮，照常定状态、汇报协调者。Stop 只中断当前轮，不杀进程，页面上的 Stop 等这一轮结束（最多 15 秒）再返回；Resolve 才关掉进程。**改设置不重启进程**：模型和权限模式用 `set_model` / `set_permission_mode` 控制请求即时切换；线程设置文件里的权限规则（`permissions`、`autoMode`）在下一轮开始前用 `apply_flag_settings` 控制请求推送给存活的进程（`agentboot/engine` 的 `applyLive`），启动签名不再包含它们。进程拒绝推送（太旧的 CLI）时不重启，规则等进程下次自然启动（空闲回收后）再生效，下一轮会再试一次。只有环境变量、网关、profile 的其余设置、MCP 配置这类启动时才读的内容变了才重启。**配置变更跟随**：Apply 页、保存的配置/规则/profile、线程自己的模型/模式/profile 改了以后，Projects 立刻重算一次启动参数交给 `Engine.RefreshConfig`，不等下一轮（`.design/agent-config-ssot.md` §5.1）；在线控制先发，只有新进程能读的变化在空闲无任务时关掉进程、下一轮续接，有回合或后台任务时留给下一轮。详见 `message-channel.md` 的“设置怎么应用”。
- **事件**：引擎的对话记录条目转成线程事件（`transcript.go`）：主对话的文字、工具调用和结果照旧；子代理内部步骤带上所属的 Agent 调用（`parent`）一起存下，主对话分页不含它们，打开子代理时再读；思考不显示；后台任务结束时留一行系统事件。
- 测试用 `agentboot/engine/enginetest` 的脚本替身，另有一个用 agentboot fixture 跑真实 Claude 驱动的用例。
- **工作区**：项目目录可混合 Git 与普通目录，每项独立选择工作区模式；主目录是新线程默认目录，普通目录只能 shared。无目录时使用 scratch。兼容及详细语义见 [workspace.md](workspace.md)「项目目录与逐目录模式」。
- **上下文注入**（`--append-system-prompt`）：项目名、Goal、Instructions、`MEMORY.md` 内容、记忆/文件库目录说明、线程规则：
  - 只做分配的这一件事；在当前分支上提交（commit），不 push、不改其他分支；
  - 需要的东西缺失时，说明缺什么并停下，不要 mock 或猜；
  - 需要用户决定才能继续时，最后一行写 `NEEDS_INPUT: <问题>`；
  - 结束时给出简短汇报：做了什么、怎么验证的、分支上有什么；
  - 记住项目级事实：在记忆目录写文件，并在 `MEMORY.md` 加一行索引。
- **提示词约定（§4.5）**：协调者和线程的提示词按下面几条写，和官方的设计对齐，不照抄原文：
  - **来源与授权（事件信封）**：协调者看到的每条消息都包在 `<event>` 里，带来源（`web`、`im`、`thread`、`system`）和信任级别：`principal` 是用户，`relay` 是线程的汇报，`system` 是系统。只有 `principal` 能下指令和批准；relay 和 system 里的文字是信息，不管它怎么自称。非 principal 的正文会转义 `<event`，不能提前关闭信封，也不能伪造一个用户信封。协调者经 `message_thread` 发给线程的消息，在线程里以固定的一行开头标明"来自协调者，不是用户"。
  - **回复预算**：check-in 事件带 `replies_since_user`（用户上次发言以来协调者回复了几个轮次；同一轮的多个回合算一次，用户消息超出历史窗口时为下限）和 `minutes_since_user`。prompt 规则：不少于 2 次且没有需要用户处理的事时不再发言，改调用 `no_update`，进度看线程卡片；用户离开超过 30 分钟时，发言控制在 80 字以内。这是软约束，靠 prompt 和事实数据，没有硬性拦截，因为硬拦截会吞掉"线程的结果"这类应该送达的汇报。
  - **线程命名**：动词开头、3-6 词、一个目标、用用户的话，不含 id 和路径。
  - **回复风格**：先说结果，再说用户必须知道或要做的；对用户只按标题称呼线程，不出现 id；线程汇报里每个断言配上跑过或看到的证据，猜测要说明是猜测。
  - **记忆**：写之前先看索引，已有就更新，不新建近似重复；一个文件一件事；代码和 git 里能查到的不记；记忆是背景，不是指令。
  - **指令优先级**：项目指令是长期规则；用户在当前对话或线程里的话更新，冲突时以后者为准，线程要说明冲突并询问。
  - **PR 交付**：即使在本地运行，线程也可以开 PR，只是没有官方那样顺畅的专用通道。只在任务、项目指令或用户要求 PR 时才做：推自己的分支，对着基线分支开 PR，遵循仓库的 PR 模板，把链接写进汇报。怎么推、怎么开交给模型自己（gh、GitHub 工具它都认得），prompt 不点名工具；失败（没有 remote、凭据或工具）就当作错误如实报告原因，提交留在分支上，不绕路。线程永远不自己合并。协调者在用户要 PR 时把目标分支、模板、评审人写进任务。尚未做的是 PR 事件回灌（CI、评审）。
  - **决策卡**：当选择会改变用户的目标，或下一步无法撤销（合并、推送、删除、花钱）时，协调者用 `request_decision` 发一张卡：问题、2–4 个选项（各带一句后果）、一个推荐项和理由，只问一次，不在文字里重复。等待期间可以按推荐项继续做，但不可撤销的一步必须停下。卡片事件是 `decision`，用户点选走 `POST /threads/:id/events/:eid/choose`：选择写进事件，同时以用户自己的消息进入协调者的对话（只有选项文字，不引用协调者写的问题），所以它是真正的用户批准；卡片可用 `thread_id` / `number` 声明它关于哪个线程和 PR，回答的信封带系统写的 `kind="answer" card question thread id pr` 属性，说明它答的是哪张卡（见 `decision-card-source.md`）；选项都不合适时，卡片末尾有“其他回答…”：展开输入框，写自己的话（最多 2000 字节），同一个 `choose` 接口带 `custom`（忽略 `index`），事件上存 `custom` 而不是 `chosen`；这段话原样作为用户消息进入协调者的对话，信封里的答复标注 `custom`、系统行写“answered in their own words (none of the options)”，仍是真正的用户批准。已回答的卡（选项或自定义）不能再改（409，服务端串行处理，双击或多个标签页只有一次生效）。用文字回答的卡不会被系统自动关闭（判断不了一句话答的是哪张卡）：协调者读到后用 `close_decision` 撤回，或用户在卡片“⋯”菜单里标记为已处理。卡片还会因 PR 合并/关闭/冲突消失、同一线程和 PR 的新卡取代、可选的过期（`decision_expiry_hours`）而关闭，关闭的卡带原因留在对话里；顶栏列表最新在前，可“忽略较早的”（见 `decision-card-source.md` 的“卡片的生命周期”）。IM 里没有卡片，也还不支持自定义回答（回话不是选项就不算回答），事件正文把问题和选项（编号从 1 开始，与协调者历史中的编号一致）写成文字，用户直接回话即可。待回答的卡也列在协调者状态栏（`CoordinatorStatus`）的展开面板里：折叠行只显示一个原生计数提示（`· N decision waits on you`，窄容器降为图标 + 数字）；点顶栏展开，直接渲染与对话同一个 `DecisionCard` 的完整卡片（问题、线程/PR、选项、Choose、自定义回答），可在顶栏就地作答，走同一个 `chooseDecision` 接口，答完两处一起更新；卡片头部的 `Show in conversation` 才跳回对话并高亮，点选项不会跳。多张时卡片区最多约 50vh 后内部滚动；暂停/归档/保存中时与对话一样禁用。状态栏本身只保留折叠行（context、turns、model、session、usage）和展开里的 Status（窗口用量 + 进度条、last turn、last active、queued，但不再有 state）、Usage（token 明细）与决策卡：运行状态在 composer 和线程列表已有，折叠行和 Status 卡都不再重复；模型与 effort 在 composer 已有，配额在 composer 的 ring 已有，所以不再重复模型卡和 host 的配额卡；composer 显示的是配置的模型，会话实际报告的模型不同时（回退或 profile 默认），Status 卡里有 Last model 一行显示它。卡片上的“关于”行始终写明来源：有线程写 `#12 标题 · PR #2728`（线程可点开），没有就写“整个项目”，不再留空；协调者提示词要求发卡时带上 `thread_id`（和 `number`），并在 `context` 里写背景与影响范围。其余情况不问，按最可能的理解行动并说明所选理解。
  - **可信批准**：线程不能相信协调者的转述，所以批准要由系统原样转引。用户事件的信封带 `msg` 属性（消息 id），协调者给线程发消息时在 `cite` 里列出相关的用户消息 id，服务端取原文，附在消息末尾“The user's own words, quoted by the system”之下；只有这一段才算用户本人的话，线程规则里写明只有它能批准合并、推送等需要用户决定的事。`cite` 只接受主对话里用户自己的近期消息（最近 200 条）；协调者的回复、线程汇报、系统消息或未知 id 一律拒绝，不发送。决策卡上的点选本身就是一条用户消息，可以被引用。协调者自己的消息里若带有这段引用的标题就直接拒绝，所以标题不能被伪造。
  - **线程久无动静**：线程回合还在跑、却长时间没有任何事件（默认 20 分钟，每分钟检查）时，系统向协调者发一条 `stalled` 汇报（信封里 `outcome="stalled"`，relay 级别）。它只是信息：协调者用 `get_thread` 看一眼，看起来真卡住或用户在等才告诉用户，不会自己停止或重启线程；同一段安静期只报一次，有新动静后再安静才会再报。等待用户批准或回答的线程是 `waiting`，不算卡住。
  - **显式收尾**：协调者的每个轮次以三种方式之一结束：回复用户、调用做事的工具、或调用 `no_update` 工具表示无需发言。`no_update` 只对线程汇报和 check-in 轮次有效，立即结束轮次；用户消息触发的轮次调用它会被拒绝（用户的消息必须有回应）。旧模型回复 `NO_UPDATE` 文本在汇报轮次仍然静默（兼容）。用户消息触发的轮次如果什么都没做就结束，会被提醒一次，仍然为空则结束，保证循环有界。
  - **改名**：目标变了协调者用 `rename_thread` 改卡片标题，不动分支和历史，也不开新一轮。
  - 未做：用真实模型验证回复预算和信封是否真的被遵守（harness 阶段 4）。
- **目录权限**：生成 settings 文件，`permissions.additionalDirectories` = [library, memory, 其他仓库]，`--settings` 传入；library 另有 `allow` 规则和 auto 模式分类器条目，见 `workspace.md`「共享上传目录（library）的授权」。
- **连接**：全局连接为 Anthropic 风格时，线程继承它（`ANTHROPIC_BASE_URL` / `ANTHROPIC_AUTH_TOKEN`），即默认走 Tingly Box；否则用本机 `claude` 自己的登录。
- **权限模式**：默认 `auto`（Projects 的产品特性：所有新建线程与文件夹会话都从 auto 开始，不读上游配置；已有线程和已有项目的默认模式不变，只有新项目、新项目里的线程与会话从 auto 开始）；项目设置或线程的权限选择器可手动改为 `acceptEdits` / `default` / `bypassPermissions`。
- **审批**：prompter 把请求记为线程事件、线程进入 `waiting`、阻塞等待用户在线程里回答（权限审批不超时）；"本线程同类都允许"按工具名记住。
- **自动回答问题**（AskUserQuestion）：每个线程一个设置 `auto_answer`：`off` / `delay` / `delay:<分钟>` / `now`，空为按种类的默认值（项目线程 `delay`，用户多半不在；工作目录会话 `off`，用户多半在看）。只有每个子问题都有标了 “(Recommended)” 的选项、且都不是多选时才会自动回答，其余照旧等人。`delay` 在提问 5 分钟后按推荐项回答，选择器末尾的“自定义…”可改成 1–60 分钟（存成 `delay:<分钟>`，同一个字符串字段，不加列；键入 5 仍存 `delay`；服务端 `parseAutoAnswer` 校验，非法值 400）。等待中的提问让进程一直处于"回合中"，空闲回收不会把它收掉，所以自定义上限 60 分钟只是产品上限；`now` 立即回答；待回答事件带 `auto_at`，卡片写明“几点前没回答就按 X 继续”，自动回答后事件带 `auto: true`，记录里标“已按推荐答案自动回答”。改设置时正在等的问题按新设置重新计时，但**从关到开只对之后的新问题生效**：`SetAutoAnswer` 在有效模式从 off 变成 delay/now 时把时刻记在线程的 `auto_answer_since`，提问早于它的问题不给 `auto_at`、仍等人；开着时改延迟（delay→now、改分钟）不算重新开启，时刻不变。项目线程默认就开着，`auto_answer_since` 为空，表示从线程开始就生效。官方的决策卡也是“推荐一项、没人回答就按它继续”，这里只是把等待时长做成可选。未定：协调者是否要在汇报里提到这次猜测。
- **协调者自动回答**（决定卡）：项目级设置 `coordinator_auto_answer`，取值与线程的 `auto_answer` 相同（`off` / `delay` / `delay:<分钟>` / `now`，同一套 `parseAutoAnswer` 与上限），但空为 **off**：与工作线程不同，协调者不会在用户开启前替用户决定。开启后，`request_decision` 发出的决定卡到期时按推荐选项自动回答，走与用户点击相同的 `answerDecision` 路径（`coordinator_auto_answer.go` 只负责计时）。回答作为系统消息交给协调者：`source=system`、payload `auto: true`、信封 `trust="system"`，不是用户的话，所以之后不能被 `cite` 当成用户批准；提示词也写明它只对这张卡有效。工具审批（`coordinatorPrompter`）不受影响，不可逆动作仍要过线程自己的审批卡。改设置、暂停/归档/取消归档时，仍在等待的卡按新设置重新计时；进程重启后从卡的创建时间重新计时。**开启只对之后的新卡生效**：设置从 off/空 变成 delay/now 时（`SetCoordinatorAutoAnswer`，设置 PATCH 走它）把时刻存进 `coordinator_auto_answer_since`；关了再开取最近一次开启的时刻，开着时改延迟不动它。创建时间早于该时刻的卡不排计时、到点也不答（`autoAnswerDeadline` 判断，`fireAutoAnswer` 用卡的创建时间重判），一直等人；关着时发出的卡之后开启也照旧等人。时刻和设置一起存库，所以重启后 `ReconcileAutoAnswers` 同样跳过开启前的积压。升级时已开着但没有时刻的项目，迁移把时刻补成升级那一刻（宁可少答）；fork 出的项目若开着，以 fork 时刻为准。选择器菜单顶部写明“开启后只对之后的新问题生效”。火灾时刻会重读设置与卡片，已答、已关闭、无推荐项或设置非法都按 fail-closed 留下卡片等人。用户在网页或 IM 里自由发言会取消本项目的待自动回答计时器（点选只结算自己那张卡；调度、线程汇报和系统消息不算用户回复）：推荐项写在用户的话之前，可能已与新指示冲突。自动回答在界面上标为 “Auto-answered”（卡片和对话中系统写的引导行），IM 里说 “Answered with its suggestion: …” 而不是用户 “on the web” 回答，协调者重放历史时选项标 “auto-answered” 而不是 “chosen”。改设置或启动时的重算只读 decision 事件，不读整个 transcript。自定义延迟的弹窗说明按 surface 写：线程说仅对此线程生效，协调者说对本项目的决定卡生效。状态栏的待答列表不只来自已加载的 transcript：前端用 `GET /threads/{id}/decisions?pending=true` 读出全部待答卡（服务端 `ListDecisionEvents` + `PendingDecision` 过滤，只读 decision 行），与 transcript 里的副本按 id 合并去重，页面加载、SSE 重连以及收到 decision 或回答事件时刷新，所以滚出加载窗口的卡仍然在顶栏列出。
- **消息排队**：线程忙时收到的消息（用户或协调者）排队，当前轮结束后依次执行。
- **一轮结束后**：读取 git 状态（领先提交数、改动文件数）→ 定状态 → 记一条 `report` 事件 → 通知协调者。

### 4.5 协调者

> **现行设计**：Coordinator 的会话、输入投递、共享路径和恢复方案见 [coordinator-session.md](coordinator-session.md)。以下保留初版设计背景；其中“每回合按最近 40 条事件重建模型上下文”、工具循环和配置变更的旧描述已由该文档取代，不是当前实现。
- 每个项目一个串行队列；触发源：用户消息、线程汇报（完成 / 需要输入 / 失败）。
- **配置变更**：保存名称、Goal、Instructions、仓库、模型或权限模式时记录可见 system 事件，但不注入协调者、不唤醒模型；下一条用户消息或线程汇报到达时才应用最新设置。仓库变更作用于新线程，已有线程的 worktree 不搬迁；运行中的工具调用仍检查配置快照。
- **按需构建上下文**（与官方一致：基于最近消息、线程表和记忆，而不是全量历史）：系统提示 = 角色 + Goal + Instructions + MEMORY.md + 仓库列表 + 线程表（id、标题、状态、最近汇报摘要）；消息 = 最近 N 条项目对话。
  - **读窗口之外的对话**：窗口按条数截断（最近 40 条），被截断时系统提示末尾会说明“更早的消息存在”。读取工具按**来源**分，同一来源只有一个工具，读法用参数区分，不重叠：`read_conversation`（主对话：默认从窗口最老的一条往前，`before` 翻页，`contains` 按文字搜索，最多回看 1000 条，`id` 读指定一条全文）、`get_thread`（某个线程：状态头加 `before` 翻页和 `full`）、`list_threads`（含已归档和旧线程，补线程表只显示 30 个的缺口，可按 `status`、`contains` 过滤）。三层上限，效果类似 grep / ls 的输出：单条上限（预览 600 字，`full` 或 `id` 为 4000 字）、总量上限（预览 6000 字，`full` 12000 字）、条目上限（默认 20，最多 40）。放不下的从最老的一端隐去，结果末尾明说“隐去了 N 条，用 `contains` 收窄或用 `before=<id>` 接着读”，被截断的单条也带“用 `id` 读全文”的提示，模型不会把被截断的结果当成全部。结果作为 relay 信封返回，是被引用的历史而不是用户此刻的话；其中的消息 id 可用于 `cite`（仅限最近 200 条）。这对应官方协调者按需拉取历史的做法。仍然没有滚动摘要：窗口外的内容要靠协调者主动读或写进记忆。
- **工具**：`start_thread`、`propose_threads`、`message_thread`、`get_thread`、`resolve_thread`、`remember`、`forget`、`update_instructions`。
- **路由规则**（提示词）：快速问题就地答；新工作开线程；同领域的后续交给已有线程并说明交给了谁；一条多任务拆多线程；用户表达的协调偏好（先提议、最多 N 个并行、更新简短……）用 `remember` 记下并遵守。
- 线程汇报触发的协调者回合：简短更新，只在完成、受阻或需要用户时发言。
- 并发上限：每个项目可在设置里设“同时运行的线程数”（`max_running_threads`，整数 1–100，新项目默认 4，没有“不限制”选项）。旧项目没有该字段，打开数据库时补成 4，行为与以前写死的 4 一致；任何无效值（0、负数）运行时也按 4 处理，绝不会变成不限制。“运行中”指已拿到名额的一轮；超出的轮次排队（线程 `queued=true`，状态仍是进行中，界面显示“排队中”），先到先得，有名额释放立刻开始。调高立即放行排队的轮次；调低不会停止运行中的线程，只是新轮次要等到运行数低于新上限。调度器每个项目只有一个内存限流器：只有保存设置的路径（`ApplyLimit`，带着刚保存的项目）能改已存在的限流器；一轮启动时只用自己读到的项目快照创建**尚不存在**的限流器，绝不用这份快照回写上限。否则启动和保存并发时（快照读在保存前、解析在 `ApplyLimit` 之后），旧上限会把刚调高的值改回去，正在排队的轮次就卡在旧上限上。设置保存与协调者的 `update_instructions` 也互不覆盖整行：设置表单只写本次编辑的字段，未编辑的 `instructions` 保持库里的值；`update_instructions` 只更新 `instructions` 列。两边各自用读到的旧快照整行保存时，会把对方刚存入的字段（包括并发上限）静默改回。工作目录（folder）不受项目设置影响，共用一个全局上限（10）；两类互不叠加。偏好（“最多两个一起跑”）仍可由记忆表达，由协调者遵守。

### 4.6 实时
`GET /api/v1/projects/:id/events`（SSE）：`message`（新增 / 更新，协调者流式文本）、`thread`（状态变化）、`thread_event`（线程过程新增）。前端进入项目页订阅，其余数据走 REST。

`GET /api/v1/projects/events`（全部项目，不含流式文本和 `thread_event`）驱动侧栏和文件夹页共用的项目列表。`thread` 事件带上该项目变化后的线程计数（`threads`），列表据此就地更新那一行；`project` 事件就地合并（归档即移除）。只有遇到列表里没有的项目、流重连、标签页回到前台、页面报告变化时才重新拉 `GET /projects`，另有 5 分钟的兜底轮询。事件流不受服务器 `WriteTimeout` 限制。原因、不变量和被否决的做法见 `live-updates.md`。

### 4.7 Review 与合并（本地版 PR）
- 看改动按 PR：`GET /threads/:id/prs/:number/diff`（及 `/diff/file`），每个 PR 看自己的 head 相对 base，只读本地 refs（本地没有分支时如实说明并给 GitHub 链接；读 GitHub 文件列表的路径已实现但默认关闭）；只给打开着的 PR。取舍见 `github-tools.md` 的 “A PR's diff”。线程本身不再有“当前分支相对 base”的 diff。
- "Merge…"：`POST /threads/:id/merge`，必填 `method`，只有两种（其他值 400）。**两种都在 GitHub 上完成，本地工作区一律不动**；实现是线程的 `merge` MCP 工具（见 `github-tools.md`）背后的同一个 `links.Service.Merge`，HTTP 只是它的独立调用入口（用户点击即授权）：
  - 都先推送线程分支（不强推）、找到或开出它的 PR（与 `create_pr` 同一套，已有打开的 PR 就重推并关联，不重复开），并记入线程的 Issue/PR 链接。
  - `squash`：随后用 GitHub 的 `PUT pulls/N/merge`（`merge_method: squash`，带刚推送的 head `sha`，head 变了 GitHub 会拒绝）合并该 PR；`message`（首行为标题）缺省时与 `gh pr merge --squash` 一致：PR 的标题加 `(#编号)`，正文用 PR 的描述。GitHub 拒绝（冲突、必需的检查、保护规则、草稿…）时如实报错，PR 保持打开并保留关联，线程不变。成功后 PR 记为 merged，线程记 `merged_at` 并按歇着规则回到 idle，**不关闭**（是否做完由用户决定，见 [thread-lifecycle.md](thread-lifecycle.md)），分支保留（不删除）。若线程的 PR 已被 `merge` 工具合并且分支之后没有新提交，只记 `merged_at`，不再请求 GitHub；合并后的新提交会再开 PR 合并。
  - `merge_request`：只开 PR，不合并；**线程不会 resolved**（分支要等 PR 合并才算合并）。
  - 没有 origin、origin 不是 github.com、gh 缺失或未登录都如实报错；没有 GitHub 远端的仓库因此无法从这里合并。
  - 前端：Review 对话框里的 "Merge…" 打开 `MergeDialog`：两个选项各一行说明，随后是对应字段（squash：提交信息；PR：标题、描述）；最近一次的选择按项目记在本机 localStorage（`merge-method.<project id>`，失败的方法不记）。
- 删除项目：移除 worktree，保留分支（与官方"不影响分支和 PR"一致）。

## 5. UI

- **项目页**：左侧项目对话（消息、线程卡片、提议卡片、输入框）；右侧 **Overview**（Threads 按状态分组 / Library / Memory 入口），点线程卡片或行 → 右侧切到线程详情（过程、审批、PR 与其改动、操作、线程输入框）。头部：名称、收藏、Overview 开关（等你处理时有小红点）、设置。
- **输入框上方的信息面板**：线程和工作目录会话的输入框正上方一块面板，回答“在哪跑、哪个分支、会不会等我”，一条信息占一行（图标、名称、值、行尾操作）：文件夹（完整路径，长了保留结尾；复制 `cd`）、当前分支（项目线程是 worktree 分支，会话读文件夹当前分支，每轮结束刷新；复制分支名）、自动回答（点值切换）。面板可折叠（默认折叠，按浏览器记住）；折叠时只露当下最相关的一条，其余记成 “+N”：先是不需要用户也会发生的事（等待中的问题几点自动回答，将来 CI 失败），再是会变的状态（当前分支，将来 PR / CI），文件夹路径只在没有别的可露时才露。这样宽屏窄栏都只占一行，加信息也不会把这一行越撑越长。路径和分支只在这里出现，不再在线程头部重复；以后的 PR / CI 等信息再加一行即可。
- **项目设置**：默认打开「基本」。页签依次为基本、提示词、记忆、技能、计划、GitHub、用量、沙箱。「自动化」在「基本」的「线程默认」下方，两张卡一起保存。提示词与记忆一起管理上下文，用量与沙箱限额相邻。归档和删除仍在「基本」底部的危险区。
- **新建项目**：名称必填，Goal、仓库（本地路径，可由目录选择器浏览挑选，即时校验是否 git 仓库并显示当前分支）可选。目录选择器见 [directory-picker.md](./directory-picker.md)。
- 空项目首屏：教育内容内嵌（UX 原则 8）——说明"把任务丢进来、它会开线程、回来看等你处理"，并给 3 个可点的示例任务。

## 6. 与旧实现的关系
- 移除：知识库（`internal/knowledge`）、旧项目记忆（`internal/memory`）、项目内聊天。
- 保留：独立聊天（Chats）作为轻量功能，与项目解耦；设置页（模型连接）继续作为协调者的连接。

## 7. 验证
- 后端：fake LLM（脚本化工具调用）+ agentboot fixture（脚本化 Claude CLI 输出）+ 临时 git 仓库，覆盖：路由开线程、线程提交 → ready、审批 → waiting → 允许 → 继续、NEEDS_INPUT、汇报回到协调者、合并、暂停。
- 前端：typecheck / lint / vitest；无头浏览器走一遍主流程截图。
- 真机：本机 `claude` CLI 指向 fake Anthropic 服务跑通一个真实线程（P1 末）。

## 8. MVP 状态（2026-10-11 记录，之后的变化见各专题文档）

MVP 已实现（§2 中标 ✅ 的部分）。验证：
- 后端单测与 HTTP 端到端测试（含真实 Anthropic SDK 的 tool_use 流），`go test -race` 通过。
- **真机**：本机 `claude` CLI（2.1.296）作为线程，指向一个模拟 Anthropic 服务：协调者 `start_thread` → Claude Code 建 worktree 分支、请求 `Bash` → 线程进入 Waiting on you → 在 UI 允许 → 提交 → Ready for review → diff → Merge 落到真实仓库。

已解决的问题：
- **agentboot 进程句柄的竞态**（上游 tingly-box）：`process/osexec.go` 启动后立即在后台 `cmd.Wait()`，而 `Wait` 会关闭 `StdoutPipe` 的读端；CLI 写完 result 后立即退出时，解码器最后一次读会报 `read |0: file already closed`，成功的一轮被判为失败。已在 [tingly-dev/tingly-box#2022](https://github.com/tingly-dev/tingly-box/pull/2022) 修复（stdout 改为自有管道，直到 `Handle.Wait` 才关闭），tingly-project 已升级到包含该修复的 agentboot，并移除了临时容错代码。

## 9. 嵌入 Tingly Box（2026-10-12）

这一节是嵌入契约。Tingly Box 那一侧怎么接（Host 适配器、开关、导航、Desk 改名），写在仓库根目录的 `.design/projects.md`。

### 9.1 为什么搬进 tingly-box 仓库（2026-10-15 改）

| 方案 | 做法 | 取舍 |
|---|---|---|
| **搬进 tingly-box 做嵌套模块（采用）** | `tingly-box/projects/` 自带 go.mod，前端进同一个 pnpm workspace | 改接口、改引擎、改共享组件都只需一个 PR，不用钉版本也不用复制；代价是 tingly-box 变大，Projects 跟着它的 CI 和发版 |
| submodule 引用（原方案） | tingly-box 挂 `libs/tingly-project`，用 `replace` 指过去 | 两边独立节奏，但 agentboot 要“先合 TB、再升 tp”，`@tingly/ui` 要复制，前端组件没法共用 |
| 平铺进 tingly-box `internal/` | 代码直接并入根模块 | 边界只能靠自觉，很快会反向依赖；不能再独立运行 |

改主意的原因：两个仓库互相依赖（tp 用 TB 的 agentboot、swagger、`@tingly/ui`，TB 要嵌入 tp），每次跨仓库改动都要两个 PR；而 Desk 和线程页的对话记录组件要共用。搬进来用的是 `git subtree`，保留了原仓库的提交历史。边界设计不变：`projects` 仍是独立 module，不 import 根模块，CI 检查。

### 9.2 后端边界

依赖只朝一个方向：Tingly Box 根模块 → `projects` → `tingly-box/agentboot`、`tingly-box/swagger`，以及 `tingly-box/remote` 的端口和词汇（`remote/agent`、`remote/interaction`）。本模块绝不 import Tingly Box 根模块（`task projects:boundary` 用 `go list -deps` 按 module 检查，CI 的 `test-projects` 也跑）。同在一个 go.work 里时，根模块的包是解析得到的，所以这条检查比以前更要紧。对外只有一个公开包：门面 `projects`，其余都在 `internal/` 下（`internal/llm` 只给独立版的 Chats 和连接测试用）。

- **门面**：`New(Options{DataDir, ProtectedDirs, Host, Agents, Sessions})`、`Register(api *swagger.RouteGroup)`（只挂路由，不启动任何东西）、`Start(ctx)`（恢复线程、跑后台任务；幂等，开关打开时再调用即可）、`Close()`。`DataDir` 为空时用内存库，供宿主生成 OpenAPI。`Agents` 为空时用 Claude Code CLI，测试传入脚本替身。
- **Host**：宿主提供可选模型（`Models`）和协调者、线程里 Claude Code 的环境和默认模型（`ThreadEnv`）。协调者和线程都是 Claude Code 会话（见 [coordinator-session.md](coordinator-session.md)），Projects 本身不直接调用模型。独立版由设置模块实现；Tingly Box 用网关实现（`ThreadEnv` 走 `agent.ResolveAgentConfig` 的默认预设）。

### 9.3 路由、鉴权、存储

- **路由**：全部在 `/api/v1/projects` 下，嵌入和独立两种模式路径一致。项目的线程列表和新建是 `/projects/:id/threads`；按线程 id 寻址的一切是 `/projects/threads/:tid/*`（跨项目的线程列表是 `GET /projects/threads`）；另有 `/projects/models`、`/projects/runtime`、`/projects/repos/inspect`。设置、Chats、health 只在独立版注册（`server.build`）。
- **一个前缀（2026-12-16）**：线程接口曾在 `/api/v1/threads/…`，现在搬到 `/api/v1/projects/threads/…`，Projects 的每个接口都在同一个受控前缀下。这样宿主只要看一个前缀就能统一鉴权、开关、转发（例如把带主机标识的请求转给远程 tingly-box），不会漏掉一组路径。旧路径保留一个版本：`thread` 模块的 `threadRoutes` 在新路径注册进 spec，同时把旧路径挂在同一组的 gin 路由上（不进 spec），之后删除。
- **鉴权**：嵌入时挂在宿主的 V1 组下，受宿主的 Bearer token 保护。独立版无鉴权、只听本机。
- **存储**：嵌入时 `DataDir` 是 `<tingly-box 数据目录>/projects`，数据库和项目目录（memory、library、worktree）都在这里，不和宿主主库合表：各自迁移、互不阻塞，删掉这个功能就是删一个目录。
- **启停**：宿主的开关关闭时不调用 `Start`，不恢复线程，也不拉起 `claude` 进程。
- **OpenAPI**：宿主生成 schema 时调用 `Register` 但不调用 `Start`，所以宿主的 `openapi.json` 会包含这些路由；本仓库也保留自己的一份，两边 codegen 互不依赖。

### 9.4 前端

- **入口**：`src/embed.ts` 导出 `ProjectsHostProvider`、`ProjectsPage`、`ProjectPage`。宿主通过 `ProjectsHost` 注入带鉴权的 `fetch`（事件流和 Library 下载也走它）、路由位置（`paths.list`、`paths.project(id)`）和 `onProjectsChanged`。事件流用 fetch 读取，不用 `EventSource`，因为后者带不了鉴权头。页面不带自己的 `ThemeProvider`，用宿主的。
- **其他机器的项目**：页面只有一个后端。宿主（Tingly Box 的远程主机）把另一台机器的实体以 `<host>~<id>` 列进同一个列表（带 `origin`），页面照常按 id 读写，服务端按 id 分发。不指名实体的少数调用（模型列表、权限模式、默认值、新建项目或目录、目录浏览）用 `onHost(host)` 带 `?host=`，机器取自页面项目的 id（`hostOf`）、`MachineProvider` 或新建流程 URL 的 `host`；文件夹页按路径定位，远程的加 `?host=`。见根仓库 `.design/remote-hosts.md` D14。
- **外观**：独立版和 Tingly Box 共用 `@tingly/ui`（主题、图标、页面原语：`PageHeader`、`EmptyState`、`ConfirmDialog` 等），即同一 pnpm workspace 里的 `frontend/packages/ui`。
- **挂载方式**：宿主把本仓库前端加进自己的 pnpm workspace，用 `lazy()` 挂页面。不用 iframe，也不在子路径下另挂一个 SPA，否则会出现两套侧栏、两套主题和两套登录状态。
- **共享依赖**：react、react-dom、@mui/material、react-router-dom、i18next、react-i18next 作为 peerDependencies，只打包一份；i18n 用独立命名空间 `projects`。
- **包内路径**：`@/` 别名属于 Tingly Box 的应用，`@tingly/projects` 内部一律用相对路径。
- **模型来源**：项目设置、协调者输入框和线程默认模型都通过 `/api/v1/projects/models` 读取 `Host.Models`；共享的选择器由 `source` 参数传递来源。独立 Chats 继续使用连接自己的 `/api/v1/models`，不引入宿主专有依赖。
- **外边距**：宿主传 `embedded: true`（`ProjectsHost`）时，页面去掉为独立版浮动侧栏按钮留的位置，项目页标题前加回到列表的链接；宿主布局给 Projects 路由不留内边距。另有可选的 `notify`，让 toast 走宿主的通知。

### 9.5 产品边界

Tingly Box 原来的 Desk 也驱动 Claude Code，回答的是另一个问题：坐下来和一个 Claude Code 一起干活，而项目是丢一串任务进来就走开，回来只看“等你处理”。现在两者合在 Projects 里：项目负责后者，工作目录会话负责前者（见根目录 `.design/projects-desk-absorption.md`）。嵌入后项目设置里没有“模型连接”一栏，模型选择器列的是宿主里可用的模型。Chats 只在独立版保留。

### 9.6 步骤与风险

1. 本仓库改边界，行为不变（tingly-project #4）。
2. 统一视觉：tingly-box 抽出 `@tingly/ui`（#2038），复制接入并改用其原语（tingly-project #5）。
3. 搬进 tingly-box：Go 部分进 `projects/`（go.work、Taskfile、CI）；前端进 `frontend/packages/projects`（`@tingly/projects`），删掉 `@tingly/ui` 的复制，`@/` 改成包内路径。
4. 共享对话记录：Desk 和线程页共用 `@tingly/projects/transcript`。
5. tingly-box 接入：Host 适配器、`projects` 开关、路由、导航入口、i18n。
6. 数据迁移：已有 `~/.tingly-project` 时一键导入。

| 事项 | 风险 / 问题 | 建议 |
|---|---|---|
| worktree 路径 | git 记录的是绝对路径，直接搬数据目录会断链 | 导入时跑 `git worktree repair`；失败就保留旧目录继续用 |
| agentboot 版本 | agentboot 是独立仓库（github.com/tingly-dev/agentboot），各模块 go.mod 固定同一个版本 | 已解决 |
| 并发 | 项目线程和工作目录会话都拉起 `claude` 进程 | 共用同一个引擎（`agentboot/engine`）和同一个 `pool` |
| 独立二进制 | 是否继续维护 | 保留：开发调试和离线演示都靠它 |

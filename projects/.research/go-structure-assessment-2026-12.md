# Projects Go 子项目结构评估（2026-12-24）

只做分析，不改代码。基于 origin/main `d6368dadd`。这里只覆盖 Go 模块 `projects/`。
上游评估是 `.research/backend-refactor-assessment-2026-12.md`（分支 `tp/assess-backend-refactor-with-tin-853d18`）中的 W4。
用户的规则是：文件大不是问题，内容属于一起就保留，不为体积拆分。

方法：
- 文件级依赖图用 `go/packages` 做类型检查后统计，每条边都附带被引用的标识符。
- 死代码候选是全模块非测试代码中从未被引用的包级声明。
- 脚本和原始输出放在项目库 `outputs/assess-go-projects-subproject-st/`：`tools/filedeps.go`、`tools/groups.py`、`tools/deadcode.go`、`file-edges.txt`、`deadcode-candidates.txt`。
- 结构概览用 `tingly-go outline`。`tingly-go prune <pkg>` 只报告整个包的使用情况，给不出单个符号的结果，所以符号级死代码用自写脚本统计。

## 1 地图

模块：`github.com/tingly-dev/tingly-box/projects`，用 replace 引用 agentboot、agentskills、swagger、imbot、remote、sandbox。
`boundary-projects.sh` 保证它不 import 根模块。

| 包 | 非测试 文件/行 | 测试 文件/行 | 作用 |
|---|---|---|---|
| `projects`（根） | 2 / 384 | 3 / 304 | 门面：`New/Register/Start/ConfigChanged/Close`、`Host`；约 20 个类型别名转出 `project.*`（Launcher、MCPLauncher、Handoffer、OutboxHost、CommandSource、ProfileSource、Launch*）；`chat.go` 实现 `remote/agent.Chat` |
| `internal/project` | **100 / 28.2k** | **141 / 28.9k** | 运行时：Service、Threads、Coordinator、Relay、Links、Scheduler、Hub、Layout |
| `internal/db` | 17 / 4.6k | 25 / 3.5k | GORM/SQLite Store（自己的 DSN，见 W3） |
| `internal/server` + `module/*` | 约 6.2k | 约 5.4k | HTTP：project 2.9k、thread 1.7k、conversation、settings、channel、apierr；`server_modules.go` 是唯一的接线点 |
| `internal/harness(+live)` | 2.4k | 2.5k | 场景 harness，`cmd/tingly-project harness` 子命令 |
| `internal/coordtest` | 281 | — | 测试脚本化协调者 |
| `internal/llm`、`internal/config` | 374、40 | | 只给独立版用（Chats、连接测试、数据目录） |
| `cmd/tingly-project` | 353 | 0 | 独立二进制，含 `harness.go`（222 行） |

**纠正上游评估中的数字**：`internal/project` 的"57k 行"包含测试。生产代码约 28k 行、100 个文件，测试约 29k 行、141 个文件。
另外按前缀分组的文件并不多：
- `library_*` 6 个文件，约 1.2k 行。
- `github_*` 4 个文件，约 0.85k 行。
- `coordinator_*` 12 个文件，约 3.5k 行，加上 decision/autostart 约 4.5k 行。

### 1.1 `Service` 已经是组合根

`NewService`（`service.go`）构造 `Hub`、`Threads`、`Coordinator`、`Relay`、`Links`、`Scheduler`，然后用回调把它们接起来：
- Coordinator 的回调：`coord.OnFinal/OnDecided/OnCardSettled = relay.*`。
- Threads 的回调：`threads.OnWait/OnSettled/OnReply/OnStep`。
- Links 的回调：`Links.approve/events/changed`。

所以组件之间已经部分解耦，问题集中在少数双向依赖上。

### 1.2 包内分组之间的依赖

先按文件分组，再统计组间引用的标识符个数。下表只列关键的边，完整数据见 `file-edges.txt` 和 `groups.py`。

| 组 | 主要文件 | 对外依赖（引用数） | 被依赖 |
|---|---|---|---|
| hub | hub, envelope, message_order, clip | **无** | 几乎所有组 |
| git | git, diff | `weburl.RemoteURL`、`remote.nonInteractiveEnv`（共 2 个） | links 29、threads 11 |
| layout | layout | `library_root.libraryOrigin`（1 个） | 37 个文件 |
| library（文件系统部分） | library_root/archive/folder/search/access, workspace_files, attachment, tool_images | layout 22；工具函数 `jsonString`/`slugify`（在 threads.go）；`copyRootFile`/`walkAssets`（在 fork.go） | threads 17、coord 7 |
| library（服务部分） | published_file(s), sent_files, library_copy | Service、Hub、Relay | tools、fork |
| github | github, remote, weburl, github_repos | `clip`（在 coordinator.go）、git | links |
| links | links, github_gate | Approval/Approver（approval.go）、`MergeSquash` 等常量（threads.go）、envelope、`githubToolRule` | threads 16、coord 15 |
| links 胶水 | links_events（`Coordinator` 的方法）、links_resolve（`Service` 的方法）、github_tools（`sessionToolsMCP` 的方法）、pr_diff（`Threads` 的方法） | 核心 | — |
| schedule | schedule_time（纯函数）、scheduler、schedule_run | `Coordinator.Post`、`Service.Store`、`ErrArchived/ErrPaused` | coord 4 |
| sandbox | sandbox | `Threads.layout/store`、`UploadOwner`、`setEnv` | threads 2 |
| **核心** | threads, coordinator*, decision, relay/bind/chat_*, tool_server/tools/session_tools_mcp, service*, fork*, commands, cite… | 互相依赖：coord→threads 122、threads→coord 23、relay→threads 49 / coord 33、tools↔coord/threads | — |

结论：
1. **核心不可拆，也不该拆。** Threads 与 Coordinator 是同一个 Worker 循环。worker-loop P7 已经把协调者并入 `Threads` 的循环，角色差异集中在 `worker_role.go`。Relay 与 MCP 工具（tools）对核心的依赖都很重，核心反向依赖它们的地方很少，但 Service 负责构造它们。核心约 21k 行，内容属于一起，按用户规则保留为一个包。
2. **可以无环抽出的叶子**：hub、git、github、library（文件系统部分）连同 layout、links、schedule 中的纯函数部分、sandbox，合计约 6–7k 行。抽出它们的价值在于边界更清楚，并且可以单独测试，不在于减小核心的体积。

### 1.3 阻碍拆分的共享状态

真正的阻碍是包内私有符号的互相引用，加上测试夹具共享，主要不在 Service 结构体：
- **零散工具函数放在不相关的文件里**：
  - threads.go 里有 `jsonString`、`slugify`、`firstLine`、`writeFileIfChanged`、`makeWritable`。
  - coordinator.go 里有 `clip`、`short`、`shortIDs`。
  - attachment.go 里有 `dirExists`。
  - remote.go 里有 `nonInteractiveEnv`。

  library、github、links 都依赖这些函数。
- **测试夹具**：
  - `threads_test.go` 里的 `newRepo`/`run`、`tools_test.go` 里的 `toolsFixture`、`coordinator_test.go`、`helpers_test.go` 被几十个测试文件共用。
  - links 的测试大多通过 `toolsFixture` 构建完整的 Service 和 MCP client，属于端到端测试，应留在核心包。只有 `remote_test`、`links_manual_test` 的一部分、`github_repos_test`、`weburl_test` 是测私有函数的单元测试，可以跟代码一起搬走。
  - 所以每次抽包时都要把测试文件拆成两类：单元测试随代码搬走，集成测试留在原包。

## 2 问题清单

### 2.1 重复

- **截断和短 ID 的工具函数有 6 份**：
  - `clip`（coordinator.go:568）
  - `firstLine`（threads.go:2487）
  - `oneLine`（relay.go:476，截断时用 "..."，其余用 "…"）
  - `truncateRunes`（conversation/stream.go:254）
  - `short`（coordinator.go:553）与 `shortID`（permission_tool.go:385）功能相同
  - harness/live 里另有一份 `short`
- **HTTP 错误映射分成三套**：
  - `apierr.Store` 把所有非 NotFound 的错误映射成 500。
  - `thread.fail`（thread/handler.go:605）把约 20 个 `rt.Err*` 映射成 409/404。
  - `libraryErr`、`libraryFolderErr`、`blocked`、`profileAnswer` 各写一份。

  后果是同一个 `rt` 错误，在 project 模块返回 500，在 thread 模块返回 400 或 409。
- **project 与 thread 两个模块里成对的 handler**：
  - `refreshLinks`、`uploadAttachments`、`listFiles` 两边各写一份，加上 `uploadLibrary`，上传逻辑共有三份。
  - 协调者的排队插入或打断（`insertCoordinatorQueued`/`interruptCoordinatorQueued`，在 project/handler.go:959,977）与 `thread.insertQueued`/`interruptQueued`（thread/handler.go:1037,1051）语义相同。P7 之后协调者也只是主线程，这两条路径可以合并。
- **`AgentLLM` 分支残留**：`internal/project` 与 `internal/server` 共 11 个文件、24 处。worker-loop P7 明确把它们留给"P8 之后按需要收"。
- 两个记录适配器 `threadStore` 与 `coordinatorSessionStore` 并存。P7 说明是因为挂在不同的引擎上，这是有意保留的。

### 2.2 放错位置

- **业务逻辑写在 handler 里**：
  - `project/handler.go` 的 `update` + `applySettings`（约 1075–1400 行）：设置组合校验、旧格式目录转换、在 git 上检查目录、约 15 项字段校验，并且直接返回 `(int, string)` HTTP 状态码。
  - `readRemotes`（691–741 行）：自己开 4 个 goroutine 调 git，写 store，再发 Hub 事件。
  - `threadModelReset`；`libraryTree` 在 handler 里查 thread 标题。
- **`Handler.updateMu`**（project/handler.go:352）用 HTTP 层的锁保护 `db.Project` 的读-改-写，覆盖 `update`、`readRemotes`、`updateDefaults`、`threadModelReset` 四个 handler。别的入口（MCP 工具、IM 命令）改同一个项目时不受这把锁保护。这是正确性风险，不只是代码组织问题。
- handler 三处 `h.svc.Host.(rt.Launcher)` 类型断言。应由 Service 提供能力查询。
- `cmd/tingly-project/harness.go` 和 `internal/harness` 会打进生产二进制。这可以接受，只是需要知道。
- `project/handler.go` 混了多组资源。其中 Library 和 Files（1717–2085 行，约 370 行）是一组独立的资源，模块里已经有 schedules.go、profiles.go 等按资源拆出的先例。这是按资源拆分，不是按体积拆分，做不做由用户决定。
- threads.go 2500–3113 行是 ask/approval 的 prompter（`threadPrompter`、`threadAsks`、auto-answer），主题和线程生命周期不同，和 approval.go、decision.go 更接近。是否移到独立文件同样由用户决定。

### 2.3 注释和文档不准

- `projects.go:3-6` 的包注释和 `:156-158` 的 `App.Register` 注释说"All paths start with /projects or /threads"。实际所有路由都在 `/api/v1/projects` 下，`/threads` 只是规范外的旧别名（CLAUDE.md 41 行）。
- `projects.go:69` 和 `service_ops.go:484` 引用 `.design/custom-composer-commands.md`，这个文件在仓库根的 `.design/`，不在 `projects/.design/`。
- **`.design/worker-loop.md`**：第 2–3 节的盘点表（38、39、46 行）还写着"两套队列 / 代码仍是两份 / `RequeueCoordinatorInput` / `RecoverCoordinatorInputs`"，而第 8 节记录 P1–P8 已经全部落地。按 ADR 的要求，应该把现状改到正文里，旧状态只作为背景保留。
- `.design/coordinator-session.md:97`：`errNotStarted`、`RequeueCoordinatorInput` 在代码里已不存在（`ErrFull` 是 agentboot/pool 的，没错；`Threads.settle` 也存在，receiver 名是 `m`）。126 行的 `LLMSource` 是历史写法。
- `.design/thread-runtime.md:136,305,310` 中的 `OSExecFactory`、`Broker`、`SessionReader`、`AddDirectories` 在本模块中不存在，需要确认它们是在 agentboot 里还是从未实现。
- `.design/list-order-and-numbering.md:42-43` 引用了带行号的位置，大概率已经过时。
- `.design/projects.md`：
  - §4 架构图只列了 project/thread/settings，漏了 channel/conversation，还写着"Coordinator（每项目串行队列）"，这是旧设计。
  - §8 是"状态（2026-10-11）"，已经过时。
  - §9.2 的 `Options` 少了 `ProtectedDirs` 和 `Sessions`，也没提对 remote 模块的依赖。

### 2.4 死代码候选

条件：全模块非测试代码中没有任何引用。已经排除接口实现、GORM 的 `TableName`、只被测试使用的测试工具包。

- **完全无引用**（全模块 grep 只命中定义及其注释）：
  - `db.Store.SaveConversation`
  - `db.Store.SaveProjectWithWorkerInput`
  - `project.ProjectFieldKind`
  - `Threads.RestoreSession`（threads.go:2222）
  - `Threads.QueuePlace`（threads.go:575）
- **只有测试使用**（逐个判断：删掉，或改成测试辅助函数）：
  - `ParseBtw`、`Coordinator.StopTurn`（4 个测试文件）、`Threads.Send`（26 个测试文件，实际是测试入口）
  - `Threads.NextPrompt`、`Relay.enqueue`、`parseGitHubRemote`
  - `ValidateScheduleCadence`、`NormalizeScheduleTimezone`、`DefaultCardActions`、`Coordinator.RegisterCardAction`
  - `ToolOrigin.IMGroup`、`toolListAgents`、`queuedPrompt`、`limiter.counts`、`libraryCopies.wait`
  - `db.EventRole`、`db.DefaultProjectConfig`、`Store.CountMessages`、`Store.ClaimWorkerInput`
  - `settings.Service.CoordinatorEnv`
- 清单是静态分析的结果。反射、模板或 swagger 注册不会被它看到，删除前要逐个确认。

### 2.5 测试缺口

- `module/conversation` 没有测试，只在 `server_test.go:198-211` 被间接覆盖。`apierr` 和 `module/channel` 没有本模块的测试。
- `update`/`applySettings` 的校验只有 HTTP 级测试，没有单元测试。逻辑下沉到 Service 后，可以改成服务层测试。
- `internal/project` 本身的测试和代码约为 1:1，测试量不缺。问题是夹具共享，这会提高抽包的成本，见 §1.3。

## 3 建议方向

### 3.1 目标布局（保守）

```
internal/project/            核心运行时：Service、Threads、Coordinator、decision、Relay(IM)、MCP tools、fork、commands
internal/project/hub/        Hub、Event 类型（零依赖）
internal/project/gitx/       git、diff、RemoteURL、nonInteractiveEnv
internal/project/github/     GitHub 接口、ghCLI、remote URL 解析、weburl、repos
internal/project/links/      Links（issue/PR 跟踪、刷新、审批闸门），依赖 github + gitx + 一个小的 Approver 接口
internal/project/workspace/  Layout + library 文件系统操作 + workspace_files + attachment + tool_images
internal/project/schedule/   cadence/timezone 纯函数（scheduler 本体可以后再定）
internal/project/sandbox/    沙箱参数（把 Threads 方法改成显式参数）
internal/textutil 或 project 内部 text.go   统一 clip/firstLine/oneLine/short
```

胶水留在核心：`links_events.go`（Coordinator 方法）、`links_resolve.go`、`github_tools.go`、`pr_diff.go`、`published_file(s).go`、`sent_files.go`、`library_copy.go`、`schedule_run.go`。

### 3.2 PR 顺序

每个 PR 只做纯搬移或只改逻辑，不混在一起。搬移用 `tingly-go move --dry-run` 生成报告后执行。
每个 PR 的验证：
- `go build ./...` + `go vet`
- `go test -race ./internal/project/... ./internal/server/... ./internal/db/...`
- `script/ci/run changed`（projects 的 go 检查和 boundary 检查）
- 搬移类 PR 再加一次 `-cpu 1,4` 的全包测试，因为 flaky 测试较多，见下文 §3.4 和 memory `projects-flaky-test-hunting`。

| # | 类型 | 内容 | 依赖 |
|---|---|---|---|
| 0 | 文档 | 修正 §2.3：门面注释、worker-loop/coordinator-session/message-channel/projects.md 现状、custom-composer-commands 链接 | 无 |
| 1 | 删除 | §2.4 完全无引用的 5 个符号；只有测试使用的逐个确认后删除，或改成测试辅助函数 | 无 |
| 2 | 搬移（包内） | 零散工具函数集中到 `text.go`/`fsutil.go`（同包内移动文件，不改行为） | 无 |
| 3 | 逻辑 | 合并 6 份截断函数（输出字符可能变化："..." 和 "…"，要先看测试和 IM 文本） | 2 |
| 4 | 测试 | 抽出测试工具包（`internal/project/internal/gittest`：newRepo/run），叶子包的测试可以复用 | 无 |
| 5 | 搬移 | `hub/` | 2 |
| 6 | 搬移 | `gitx/`（先把 RemoteURL、nonInteractiveEnv 移进 git 文件） | 2、4 |
| 7 | 搬移 | `github/` | 6 |
| 8 | 搬移 + 小接口 | `workspace/`（Layout+library 文件系统操作）；fork.go 的 `copyRootFile/walkAssets` 先移过来 | 2 |
| 9 | 逻辑（小） | Approval/Approver、Merge* 常量移到 links 能 import 的位置；pr_diff 的 Threads 依赖改成参数 | 7 |
| 10 | 搬移 | `links/`（单元测试随代码搬走，toolsFixture 集成测试留在核心） | 9 |
| 11 | 搬移 | `schedule/` 纯函数、`sandbox/` | 8 |
| 12 | 逻辑 | handler 的 `update/applySettings/readRemotes/threadModelReset` 下沉到 Service，`updateMu` 改成服务层的项目锁；补服务层测试 | 无，可与 5–11 并行 |
| 13 | 逻辑 | 错误映射统一：`rt` 的哨兵错误到 HTTP 状态码的映射表放进 `apierr`，两个模块共用 | 12 之后更容易做 |
| 14 | 逻辑 | 合并成对的 handler（协调者排队插入/打断复用 thread 路由的实现；上传/列文件只保留一份） | 13 |

可选（第二阶段，需要用户决定）：
- Relay(IM) 抽包：Service 不再构造 Relay，改由门面和 server 注入。
- MCP tools 抽包。
- 收掉 `AgentLLM` 残留分支。

### 3.3 不要做的

- 不拆核心（Threads、Coordinator、decision），也不为体积拆 threads.go、links.go、handler.go。
- 不在同一个 PR 里既搬移又改逻辑。不把搬移和 worker-loop、DB 统一（W3）的工作混在一起。
- 不要为了抽包把核心的私有字段导出。宁可传回调或小接口，参照 Links 已有的做法。
- 抽包时不要顺手改 API、openapi 或路由。门面 `projects.go` 的类型别名保持不变，宿主不受影响。

### 3.4 风险

- **flaky 测试**：这个包的竞态测试多（memory `projects-flaky-test-hunting`）。搬移 PR 如果在 CI 上失败，先在 origin/main 上用 `-race -count=15 -cpu 1,2` 复现，再判断是不是本 PR 的问题。
- **热点文件冲突**：threads.go、coordinator*、handler.go 经常被其他线程修改。搬移 PR 要短，尽快合并，并且尽量避开正在进行的大改动。
- **测试搬移的成本高于代码搬移**：141 个测试文件共享夹具，links 尤其严重。
- **符号可见性**：叶子包把私有函数改成导出时，命名要谨慎，避免变成新的工具大杂烩。
- 与 W3（DB 统一）和 W5（配置 apply）同时进行时，`internal/db`、`settings` 可能出现冲突。

## 4 待用户决定

1. 抽叶子包这件事做不做，做到什么程度：
   - (a) 只做 PR 0–4 和 12–14（文档、死代码、去重、handler 下沉），不抽包；
   - (b) 再加 hub/gitx/github/workspace/links 五个叶子包；
   - (c) 连第二阶段的 Relay、tools 也抽。

   建议 (b)。
2. 新包放在 `internal/project/<x>` 下，还是平级的 `internal/<x>`（例如 `internal/github`）？建议放在 `internal/project/` 下，表明它们只为运行时服务。
3. 截断函数合并后，IM 和 UI 里的省略号统一成 "…" 可以吗？
4. `project/handler.go` 的 Library/Files 组，以及 threads.go 的 ask/prompter 段，要不要按资源或主题移到独立文件？两者都不是因为体积。
5. 只有测试使用的符号（`Threads.Send`、`Coordinator.StopTurn` 等）：删除并让测试走真实入口，还是改名成测试辅助函数保留？
6. 合并 handler 的错误码（project 模块的部分 500 会变成 409 或 400）属于用户可见的变化，要单独批准吗？

## 5 新包命名提案（2026-12-25，待讨论）

用户选了 (b)：修复项加五个叶子包，但包名要重新讨论。原来提议的名字是 hub、gitx、github、workspace、links，本节给出替代名。schedule 和 sandbox 两个包不在这次范围内，继续留在核心包。

取名原则：
- 包名用来说明里面放的是什么。
- 包名不和产品词汇撞车。产品词汇是固定的：Project、Thread、Library、Memory 等。另外 `.design/workspace.md` 里的 "workspace" 指线程工作区。
- 包名不和导入的包名或常用变量名撞车，例如 `gh`、`repo`。
- 导出名不重复包名（避免 `hub.Hub`、`github.GitHubRepo` 这种写法）。

| 原提议 | 建议 | 备选 | 理由 |
|---|---|---|---|
| hub | **`live`** | `pubsub` | 只装 Hub 和 Event，就是 `.design/live-updates.md` 说的实时事件流。写出来是 `live.Hub`、`live.Event`。`events` 不合适，会和持久化的 `db.ThreadEvent` 混淆 |
| gitx | **`gitcli`** | `gitrepo` | 内容是调用 git 命令行：worktree、分支检查、统计、diff。所有调用都带 `GIT_OPTIONAL_LOCKS=0`。`gitx` 看不出里面是什么。`repo` 和到处都有的 `repo` 变量冲突 |
| github | **`github`**，同时去掉类型名里重复的前缀 | `ghclient` | 它是 GitHub 的接口加上 gh CLI 的实现，名字准确。类型改名：`GitHubRepo/Item/Rate/Credential` → `github.Repo/Item/Rate/Credential`，接口 `GitHub` → `github.Client`。不用 `gh`，因为 `gh` 是现有的字段名和参数名 |
| workspace | **`projectfs`** | `projectdir` | 内容是 `Layout`（项目在磁盘上的布局：memory、library、skills、线程目录、设置文件），加上 library、上传和文件 tab 的文件读写操作。library 的操作都是 `Layout` 的方法，必须和 `Layout` 放在同一个包里。`workspace` 在设计文档里已经表示线程工作区。`library` 只覆盖其中一部分 |
| links | **`threadlinks`**，类型 `Links` → `threadlinks.Tracker` | `prlinks` | 管的是线程开出的 issue 和 PR，对应 `db.ThreadLink` 和表 `thread_links`：创建、合并、定时刷新、审批闸门。`links` 太泛。`prlinks` 漏掉了 issue |

已有的包不改名：
- `internal/project`：39 个文件 import 它，handler 里已经约定别名 `rt`，改名的代价大于收益。
- 截断和工具函数不建新包，只在 project 包内集中到 `text.go` 和 `fsutil.go`，避免出现 util 包。

导出名去重前缀（例如 `GitHubRepo` → `Repo`）用 `tingly-go rename`，单独提 PR，不和搬移 PR 混在一起。

## 6 第一轮落地（2026-12-25）

用户定的范围：拆出 gitx 和 github，加上 (a) 里的修复；hub、workspace、links 先不动。
gitx 最终名为 `gitcli`；github 保留包名，并去掉类型名里重复的前缀。

### links 为什么不单独成包，也不并入 github

links 的内容确实只和 GitHub 有关（线程开出的 issue 和 PR），但 `Links` 不是 GitHub 客户端，而是建在客户端之上的运行时逻辑。它依赖这些：
- `db.Store`：`thread_links` 表。
- `Approver`：线程审批，见 approval.go。
- `githubToolRule`：线程的权限规则。
- `changed`：重发线程页。
- `events`：通知协调者 PR 已合并或关闭。
- 合并方式常量，以及线程回合结束时的 `afterTurn`。

如果并进 `github`，`github` 就要依赖 db 和线程审批，不再是一个纯粹的客户端。所以 links 留在核心包，只把真正属于客户端的部分搬进 `github`：
- `Client` 接口与 `CLI` 实现。
- `Repo/Item/Rate/File/Credential`。
- 从 origin 读出仓库身份。
- 工具自己的 git（`Remote`）。
- `Redact`。

### 提交（分支 tp/assess-go-projects-subproject-st-f690a5，基于 origin/main 5cf7e8e16）

1. docs：修正门面注释、custom-composer-commands 链接，以及 worker-loop、coordinator-session、projects.md 的现状描述。
2. 删除 5 个完全无引用的声明。
3. 包内准备：为 gitcli 导出需要的符号、把函数挪到对应文件（tingly-go move/rename --verify）。
4. test：新增 `internal/gittest`（Run/NewRepo，后来加了 MarkerScript/AssertNotRun）。
5. 纯搬移：git.go、diff.go、weburl.go → `internal/project/gitcli`。除 package 行外逐字节相同，测试随代码搬走。
6. 包内准备：为 github 导出符号；GitHubFile 从 pr_diff.go 移到 github.go；github.go 改用自己的 `clipMessage`；remote_test 拆成单元测试和端到端测试两部分。
7. 纯搬移：github.go、remote.go → `internal/project/github`。
8. 重命名：去掉 `GitHub` 前缀（`Repo/Item/Rate/Auth/Credential/File/Remote/IsHost/ErrUnavailable`，接口改名为 `Client`），同时更新设计文档里的旧标识符。

### 验证

- 每一步：`tingly-go … --verify`（声明集合只发生搬移或改名），然后 `go vet ./...`。
- `openapi.json` 在 gitcli 和 github 两次搬移后都重新生成过，结果不变。
- `go test -race`：`internal/project/...`、`internal/server/...`、`internal/db`、门面包，全部通过。
- `script/ci/run changed`（quick 模式）：全部通过，compile-gui 因缺 gtk4 被环境跳过。

### 本轮没做（等用户决定）

- 合并截断函数（Q3：省略号是否统一）。github 里新加的 `clipMessage` 会在那一步一起合并。
- handler 逻辑下沉、`updateMu` 改为服务层的锁、错误映射统一（Q6：错误码有用户可见的变化）、合并成对的 handler。
- 只被测试使用的符号（Q5）。

## 7 第二轮：utils 与 links（2026-12-25，分支 tp/projects-links-utils，叠在 #3408 上）

用户决定：
- 共享的辅助函数放到模块级 `projects/internal/utils`；
- links 搬到 `internal/project/links`，类型改名为 `links.Service`；
- 逐字节等价的重复函数直接合并；`oneLine` 和 `truncateRunes` 的省略号不同，等 Q3 再处理。

提交：
1. 辅助函数纯搬移到 `utils`（`text.go`、`fs.go`）；
2. 合并三份等价副本：`shortID`、harness/live 的 `short` → `utils.Short`，`clipMessage` → `utils.Clip`；
3. 包内把 `Links` 收拢到 links.go，其余文件不再被它依赖：
   - `View` 的 envelope 包装移到调用方；
   - `afterTurn` 改为只传线程 ID；
   - 审批的规则名通过 `newLinks` 注入；
4. 导出运行时和测试要用的符号；
5. 搬到 `internal/project/links`，在新包里按原来的划分拆成 `gate.go`、`events.go`、`followup.go`、`pr.go`；
6. 改名：`links.Service`、`links.New`。

协调者那一侧（`onPRChanges`、线程笔记）、view 的 envelope、工具注册留在核心包。

验证：
- 每一步都用 tingly-go `--verify` 并跑 `go vet ./...`；
- openapi.json 重新生成，没有变化；
- `go test -race`（project、links、server、harness、门面）通过；
- `script/ci/run changed` 全部通过，含 harness-projects-live；compile-gui 因环境缺依赖被跳过。

## 8 第三轮：设置逻辑下沉（2026-12-25，分支 tp/projects-settings-service）

更正 §2.2 的一个说法：`updateMu` 当时**没有**造成实际竞态。
- 所有整行写 `projects` 的调用方都在这个 handler 里，并且都持有 `updateMu`。
- 写在别处的只有按列写入：协调者的 `update_instructions`（设置保存时用 keep 保留它）、`thread_seq_watermark` 与 `deleted_at`（模型上标成只读）、`TouchProject`。

问题在于锁放错了层：只有整行写入恰好都在 handler 里，这把锁才管用。

本轮改动：
- **设置逻辑移进 runtime**：项目 PATCH、默认值 PATCH、线程模型重置、重读 remote 的逻辑移到 `Service.UpdateProject`、`UpdateDefaults`、`ResetProjectThreadModels`、`ReadRemotes`，handler 只做绑定参数和映射错误。
- **锁**：handler 原来的单个 `updateMu` 改为 runtime 里每个项目一把锁，默认值另有一把：
  - 提示词、输出风格、删除走 `EditProject`；
  - 默认值的几个 setter 和 `RestoreProject` 在方法内部加锁。
- **状态码不变**：`StoreError` 按 store 原来的方式返回（404/500），`ErrDirectoriesChanged` 是 409，`ErrResetNotActive` 是 403，其余是 400，错误文字也一样。
- **类型移动**：`UpdateProjectRequest` 和 `ProjectView` 移进 runtime，openapi.json 不变。
- **新增服务层测试**：覆盖各类错误，以及同一项目上两个并发编辑；把锁去掉后并发测试会失败。

## 9 第四轮：省略号与只有测试用的符号（2026-12-26）

- **Q3**：`relay.oneLine` 改用 `utils.Clip`（原来截断时写 "..."），删掉 `conversation.truncateRunes`（与 `utils.Clip` 重复）。现在所有截断都是 "…"。
- **Q5**：§2.4 清单里同包测试才用的符号，原样搬进测试文件，不删测试：`ParseBtw`、`Coordinator.StopTurn`、`NormalizeScheduleTimezone`、`ValidateScheduleCadence`、`DefaultCardActions`、`Coordinator.RegisterCardAction`、`ToolOrigin.IMGroup`、`queuedPrompt`（project，进 `helpers_test.go`）和 `db.EventRole`（进 `db/testonly_test.go`）。
- 没动：`Store.ClaimWorkerInput`、`CountMessages`、`db.DefaultProjectConfig`（别的包的测试在用，搬不了）；`toolListAgents`（和 `toolSendMessage` 同在一个 const 组，文档注释连着）；`Threads.Send`（26 个测试的入口，实为测试 API）。
- §2.4 的零引用清单（`SaveConversation` 等五个）在此之前已经不在代码里。

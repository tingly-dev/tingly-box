# 在 Projects 里直接用 Design：方案讨论

> 状态：**讨论稿，未实施**（2026-12-30；同日补充方案 E「skill 接入」，以及第 6–9 节：agent 操作等效对比、积木方向、design plugin、三个目标）。第 4 节的推荐已被第 9 节取代；第 10 节的问题**均未决定**。Design 默认开启已随 #3494 合并。待用户拍板第 6 节的问题后再拆 issue。
> 依据：TB `origin/main` f78989519；TD `origin/main` 5244a60e（TB 引用的 npm `0.261228.1632`、Go `go/v0.8.0` 与之同一提交，之后 8 个提交未动 `go/`，不存在新老版本混用）。
> 相关：[power-ups.md](./power-ups.md)（Design 默认开启、可关闭）、[image-workspace.md](./image-workspace.md)（Design 在 TB 的现状）、`projects/.design/projects.md`、`projects/.design/mcp-tools.md`、TD `.design/agent-host-integration.md`、TD `.design/agent-scope.md`、TD `.design/cli.md`。

## 1. 目标

用户在 Projects 里说「给发布会做一套幻灯片」「把这张海报改成竖版并导出 PNG」，由协调者派线程完成，人在 Projects 里审阅、批准、预览、打开继续改。符合两条原则：

- **AI 来做、人来把控**：设计由线程（Claude Code）产出，人看预览、审批越界请求、决定是否继续。
- **一份核心实现**（TD：Go 经 Goja 调用 core，后端只做 I/O）：TB 不重写 TD 的提示词、边界、检查、渲染规则，只做宿主 I/O 与接线。

## 2. 现状

### 2.1 Projects（`projects/` 模块）

- 协调者和每个线程都是经 agentboot 运行的 Claude Code 会话；协调者只能经 Projects MCP 工具行动（`projects/CLAUDE.md`）。线程在仓库的 git worktree 里工作（`projects/.design/workspace.md`）。
- 一个 MCP 服务 `tingly-projects`（`projects/internal/project/tool_server.go`）：协调者有 start_thread / message_thread / request_decision 等；线程有 send_file、notify_coordinator、request_permission 和 GitHub 工具。每个线程一个能力 URL，线程结束即吊销。
- 项目数据在 `~/.tingly-project/projects/<p>/`：`memory/`、`library/uploads/`、`library/outputs/<slug>/`、`library/.tmp/<thread>`。`send_file` 只收 cwd 或 library 下的文件，生成 `file` 事件、在对话里显示为附件，线程发的会转到协调者对话（`sent-files.md`）。
- 预览：Library 能内联显示图片、PDF、Markdown、代码；**HTML/SVG 只显示源码**（`library-tree.md`），所以 `.dc.html`、幻灯片页无法在 Projects 里预览。
- 对话引用：URL、PR、`thread #N`、library 路径会变成链接（`chat-references.md`）；**没有 Design 作品这种引用**。`ProjectsHost`（`frontend/packages/projects/src/host/ProjectsHost.tsx`）没有自定义附件渲染的插槽。
- 宿主注入：`Host.ThreadEnv`、`MCPLauncher.LaunchMCP`（TB 的 MCP 配置档）等（`projects/projects.go`）；**没有让宿主追加 skills 目录或额外 MCP 服务的接口**。
- 线程能用哪些 skill（[composer-skills.md](./composer-skills.md)「Skills the agent itself uses」）：Claude Code 自己加载 cwd（仓库或 worktree）的 `.claude/skills`、每个 `--add-dir` 目录的 `.claude/skills`，以及 `~/.claude/skills`；只列在 settings `additionalDirectories` 里的目录、以及 `.agents/skills` 不加载（`TestRealClaudeLoadsSkillsOfAddDirsOnly` 实测）。Projects 已经把项目的其它仓库作为 `--add-dir` 传给工作线程（`otherRepoDirs`，`projects/internal/project/threads.go`），它们属于启动签名，列表一变常驻进程就重启。项目自己的 `.agents/skills` 只进输入框菜单（点选后展开成消息），不到 Claude Code。MCP 下发的 skill 在 `claude -p` + 自定义 base URL 下会被忽略，文件形式的不受影响。协调者以 `CustomSystemPrompt` + `StrictMcpConfig` 启动，只经 MCP 工具行动，不写文件。

### 2.2 Design 在 TB

- 后端：`internal/server/server_design.go` 以固定目录 `~/.tingly-design/projects` 打开 TD Go 模块的 `Handler`，挂在 `/api/v1/design/*`，按 `_global.design` 开关逐请求放行（关闭即 403，事件流 1 s 内断开）；工作区在第一次请求时才打开。
- Agent：`internal/server/module/design/agent.go` 是 TD `AgentRunner` 的执行器，在 agentboot 上跑一轮 Claude Code，env 复用 Projects 的 `ThreadEnv`。它不建 Projects 线程（`image-workspace.md`）。TD 文档指出 TB 驱动尚未按 TD 的宿主契约更新（审批透传、`acceptEdits` 问题，TD `agent-scope.md`）。
- 前端：`frontend/src/features/design/*` 挂 SDK 的 `DesignProvider`/`DesignEditor`，`ProjectPreview` 画静态缩略图；`/design-render` 供无头 Chrome 画关联页面（PNG）。
- **Projects 与 Design 之间目前唯一的联系是复用 `ThreadEnv` 与网关**；目录、引用、预览、路由都不相通。本会话里线程能看到 dc-canvas 等 skills，是因为项目把 TD 仓库加为额外仓库（于是成为 `--add-dir`），不是 TB 提供的，且这些 skills 指向 TD 仓库内的 `projects/`，不是 `~/.tingly-design/projects`。

### 2.3 TD 已有的平台接口

| 接口 | 内容 | 能否直接用于 Projects |
| --- | --- | --- |
| Go `Handler.Brief(project, ask)` | 给宿主自己的 agent 一份简报：`dir`、`prompt`、`systemPrompt`（含该类型的 skills）、`tools/allowedTools/disallowedTools/addDirs`、`scope`；规则在 core（Goja） | **能**：正是「宿主的 agent 改设计」的契约 |
| Go `Handler.Lease(project, holder)` | 宿主 agent 工作期间占住项目，内置 agent 得到 409 `agentHeld` | **能** |
| Go `Options.Pages`（PageRenderer） | 把一页画成 PNG；TB 已有 Chrome 实现（`pages.go`） | 可复用来做「看一眼」截图 |
| HTTP 路由 | 建/列/改项目、文件、SSE 事件、history、references、ZIP 导出 | 能（同进程直接调 Handler） |
| Node CLI / MCP（`tingly-design mcp`） | `projects`、`open`（可新建）、`check`、`look`、`export`（PNG/PDF/MP4/PPTX）、motion/content 工具、skills 资源 | **不能**：只在 Node；Go 没有 MCP、`check`、导出；TB 不能为此起 Node 进程或照抄一份 |
| Go 内嵌 skills（`go/skills/{dc-canvas,slides,motion,docs,dashboard,design-system}`） | 内置 agent 与 `Brief` 运行时由 `writeSkills` 写到一个临时目录（`.claude/skills/<kind>/…` 布局），经 `AddDirs` 交给 agent；包内 `agentSkills` 未导出 | 能：`Brief(...).AddDirs` 里就有这个目录；单独取用要 TD 导出一个函数 |
| SDK `/react/preview`、`/react/portal` | 静态预览卡、项目列表 | 能，用于对话卡片 |
| iframe host 协议 2 | `hello/open/ready/set-theme`… `save-file/open-external/notify` 尚未实现 | TB 用 React SDK，不走 iframe，暂不需要 |

## 3. 方案

### A. Design MCP 工具：协调者与线程经工具操作作品

TB 提供一个 `tingly-design` MCP 服务（与 `tingly-projects` 并列），工具大致为 `design_list`、`design_open`（按 kind 新建或打开，返回目录与简报）、`design_check`、`design_look`（PNG）、`design_export`。线程用自己的文件工具改文件，再 check/look，最后 `send_file` 交付。

- 体验：用户只和协调者对话；线程交回作品与截图；最自然的「AI 来做」。
- TD 要改：**把 Node MCP 的工具逻辑（open/check/look 的规则、校验、export 的编排）下沉到 core**，Go 暴露对应方法（或直接提供 MCP 工具表），宿主只做 I/O（Chrome、ffmpeg 留给能提供的宿主）。这是 TD「一份实现」的必经一步，不下沉就只能在 TB 重写，违反原则。
- TB 要改：Projects 需要一个「宿主追加 MCP 服务」的接口（现有只有 TB 的 MCP 配置档）；TB 在同进程里实现这个服务，调用 Go Handler；线程的文件权限要扩到被打开的设计项目目录（`--add-dir` + 拒绝规则，按 Brief 的 scope）。
- 复用：Go Handler、`Brief`/`Lease`、TB 的 Chrome 渲染器、send_file。
- 改动量：TD 中—大（core 下沉）；TB 中。
- 风险：线程在 git worktree 里，同时又要写 `~/.tingly-design/projects/<p>`，两套边界叠加，越界审批要两边一致；PDF/MP4 导出依赖 Chrome/ffmpeg，Go 宿主未必有。

### B. 设计线程：线程直接在设计项目里工作（Brief + Lease）

协调者用 `start_thread` 的一个新形态（如 `kind: design` + 作品类型/已有作品名）开线程；TB 先经 `Handler.Brief` 拿简报、经 `Lease` 占住项目，再按简报原样启动线程：cwd 为设计项目目录（无 git worktree），`systemPrompt`、`tools`、`addDirs`、`permissionMode` 全来自简报，越界请求走 Projects 现成的审批卡（`request_permission`/线程审批）。线程结束释放 Lease。

- 体验：线程卡片就是「一件作品的制作过程」，有审批、可插话、可停止；完成后的作品在 Design 里能继续手改。
- TD 要改：基本不用（Brief/Lease 已在 go/v0.8.0），可能补：简报里给出 look 的方法、Lease 续租的建议周期；`.transcript.jsonl` 在宿主接管时不写（TD §11 Q3，推荐）。
- TB 要改：Projects 的线程启动要能接受「宿主给的 cwd 与启动参数」而不是 worktree（Projects 模块的新宿主接口）；TB 实现该接口调用 Brief/Lease；线程状态（ready 依赖分支领先）对非 git 线程要有对应规则。
- 复用：Projects 的线程生命周期、审批、IM 远程、通知；TD 的边界规则与 skills（都在 core）。
- 改动量：TD 小；TB 中（主要在 `projects/` 的线程运行时）。
- 风险：非 git 线程是 Projects 的新形态，影响 status、合并、PR 等假设；Lease 需要续租，线程挂起时要能失效。

### C. 在 Projects 里预览与打开作品

对话与 Library 认识 Design 作品：线程产出或提到的作品显示为卡片（SDK `ProjectPreview` 静态缩略图 + 标题 + 类型），点击打开 `/design/<name>`（新标签或侧栏）；`send_file` 发出的导出 PNG/PDF 照常预览。可选：Library 里 `.dc.html` 等用预览卡代替源码。

- 体验：人能在对话里直接看到并打开作品，是「人来把控」的那一半。
- TD 要改：无（`react/preview` 已有）；若要在 Projects 页内嵌编辑器，受「一页一个编辑器」限制，建议只做跳转。
- TB 要改：`ProjectsHost` 加附件/引用渲染插槽；对话引用加 `design:<name>` 类型；TB 宿主实现用 SDK 预览。
- 改动量：小—中，全部在前端。
- 风险：低；Design 关闭时要退化为普通文本。

### D. Library 与 Design 项目目录打通

把设计项目放进 `library/outputs`，或把 library 软链进 `~/.tingly-design/projects`。

- 体验：「一个地方看到全部产物」。
- 问题：Design 的项目目录是 TD 的数据格式与历史（journal、trash、references），Library 是 Projects 的附件区，两边的删除、权限、git、0700 规则不同；TD 只跟随一跳软链；跨用户/跨项目的可见性会混乱。用 C 的引用卡就能得到「看得到」，不需要搬目录。
- 结论：**不推荐**。如需归档，可由线程 `export` 后 `send_file` 一份 PNG/PDF/ZIP 到对话（已有能力）。

### E. skill 接入：线程经 TD 的 skills 获得设计能力

不加工具：Design 开着时，TB 让 Projects 工作线程启动时多一个 `--add-dir`，指向 TD Go 模块写出的 skills 目录（与内置 agent 用的是同一份文件），并允许线程读写 `~/.tingly-design/projects`（或其中指定的作品）。线程按 skill 的格式说明直接写作品文件；Design 后端监视文件，打开的编辑器一秒内看到改动并记入 journal。

**注入：能做，缺一个宿主接口。** Claude Code 已经会加载 `--add-dir` 里的 `.claude/skills`，Projects 也已把其它仓库作为 `--add-dir` 传入，缺的只是「宿主追加目录」这一步：

- Projects（`projects/`）：在 `projects.go` 加一个可选宿主接口，例如 `SkillDirs(ctx, projectID) ([]SkillDir, error)`（目录、可写与否、来源名），在 `threads.go` 组装启动参数处把它并入 `opts.AddDirs`，可写的进 settings `additionalDirectories`，只读的加 Edit/Write 拒绝规则；顺带进启动签名，开关一变下一轮重启；Library/设置页的 skill 来源列表显示「Design（宿主）」。约 60–100 行 + 测试（沿用 add-dir 的真 Claude 测试）。
- TB（`internal/server/module/projects`）：实现该接口；Design 关闭时返回空。skills 目录向 TD 取。约 40 行。
- TD：导出 skills（如 `design.WriteSkills(dir)` 或 `design.Skills() fs.FS`，现在只能借 `Brief(...).AddDirs` 间接拿到）；skills 正文里有独立版的语境（「`projects/<name>/`」「`pnpm dev` 编辑器」「按编辑器自带方式运行 `tingly-design`」），宿主用时需要一段由 TD 提供的宿主前言（项目根在哪、怎么新建、没有 CLI 时怎么办），否则线程会照着 TD 仓库的路径写。小。
- 协调者不需要 skill（它不写文件）；只需在协调者提示里多一句「Design 开着时，设计类任务交给线程，线程有 Design skills」，同样经宿主接口、按开关给出。

**作品的四条路径：**

| 步骤 | skill 方式下怎么走 | 与「一份核心实现」 |
| --- | --- | --- |
| 新建 | 线程按 skill 写出最小文件（`deck.json`、`canvas.json`…）。更稳的做法是借 TD 的建项目规则：Go 已有 HTTP 建项目路由，但线程没有调用途径；要么 TD 在 skill 里写清最小合法结构，要么等 B/A 提供入口 | 直接写文件属于 I/O；格式规则在 TD 的 skill 文本里，TB 不另写 |
| 编辑 | 线程用自己的文件工具改，Design 后端监视并记 journal | 合规 |
| 检查 | skill 让线程跑 `tingly-design check`（Node CLI）。TB 不带 Node CLI：用户装了同版本 npm `tingly-design`（0.261228.1632）才能用，版本不一致会按不同规则检查；否则没有检查，只能靠人在 Design 里看（方案 C） | 不能在 TB 写检查器；要么用 TD 的 Node CLI，要么等 TD 把 `check` 的规则下沉到 core 由 Go 调用 |
| 导出 | 同上，PNG/PDF/MP4/PPTX 只在 Node CLI；没有 CLI 时交付物就是作品本身（在 Design 打开），或由人在 Design 的导出菜单导出 | 同上 |

**风险：**
- 写权限比 B 宽：线程在 worktree 之外还能写设计项目根目录。可以收窄到协调者指定的那一件作品（启动线程时带上作品名），但 skill 方式本身没有选作品的入口。
- 没有 Lease，和 Design 内置 agent 或正在编辑的人可能同时改同一件作品（Design 按文件监视，后写者覆盖）。
- 线程得不到 TD 给内置 agent 的边界（`Brief` 的 tools/scope），只有 Projects 线程原有的权限模式。
- skill 里引用的 CLI 不存在或版本不符时，线程会尝试 `npx` 或报错，需要宿主前言说明。
- 隔离：skills 目录只读，用户自己的 `~/.claude/skills` 和仓库的 skills 不受影响，同名时的优先级要验证（Claude Code 对同名 skill 的取舍）；Design 关闭时不加这个目录。

改动量：TB 小—中（两处接口，主要在 `projects/`），TD 小（导出 skills + 宿主前言）。复用：Claude Code 的 skill 加载、Projects 的 `--add-dir` 机制、TD 内置 agent 同一份 skills、Design 的文件监视。

### 对比

| | 体验 | TD 改动 | TB 改动 | 原则 | 风险 |
| --- | --- | --- | --- | --- | --- |
| A 工具 | 最顺，协调者全程驱动 | 中—大（core 下沉 MCP 逻辑） | 中 | 需先下沉才合规 | 双重边界、导出依赖 |
| B 设计线程 | 好，制作过程可见可控 | 小（已有 Brief/Lease） | 中（非 git 线程） | 合规 | 线程运行时新形态 |
| C 预览打开 | 补齐「人来把控」 | 无 | 小—中 | 合规 | 低 |
| D 目录打通 | 表面统一 | 无 | 中 | 数据格式混用 | 高 |
| E skill 接入 | 普通线程即可做设计，最快可用；无检查/导出（除非装了同版本 CLI） | 小（导出 skills、宿主前言） | 小—中（宿主追加目录接口） | 合规（规则在 TD 的 skill 与 CLI） | 写权限偏宽、无 Lease、CLI 版本 |

组合关系：E 解决「线程会做」，C 解决「人看得见、能接着改」，两者互补且都小，合起来就是一条可用的闭环（线程写作品 → 对话里出卡片 → 点开在 Design 里审阅与手改）。B 是 E 的加固版：同样靠 skill（`Brief` 的 `AddDirs` 就是同一个 skills 目录），再加上 TD 的精确边界、Lease 和作品绑定，所以 E 先做不会白做，B 直接复用 E 的注入接口。A 只在需要线程自检（check/look）和服务端导出时再加，前提仍是 TD 把这些下沉到 core。

## 4. 推荐（已按方案 E 更新；已被第 9 节取代）

1. **E + C 先行**，都是小改动、都不违背「一份实现」：
   - E：`projects/` 加「宿主追加 skills 目录 / 协调者提示」接口；TB 在 Design 开着时提供 TD 的 skills 目录与设计项目根的写权限（先收窄到协调者指定的作品，见问题 2）；TD 导出 skills 并补宿主前言。
   - C：`ProjectsHost` 加渲染插槽、`design:<name>` 引用和 SDK 预览卡，点开进 Design。
2. **B：加固**。复用 E 的注入接口，改为按 `Brief` 原样启动（精确的工具与目录边界）并持有 `Lease`，越界请求走 Projects 的审批卡；同时把 TB 内置 Design agent 的驱动按 TD 契约修正。
3. **A：最小工具集**。TD 把 `check`、`look`（以及导出编排）下沉到 core 并在 Go 暴露后，再给线程加 `design_check`、`design_look`（PNG 用 TB 现有 Chrome 渲染器）；在那之前检查与导出只走用户安装的同版本 Node CLI（若有），或由人在 Design 里完成。

理由：E 只需让 Projects 多传一个目录，就把 TD 现成的六类 skills 交给线程，最快实现「AI 来做」；C 让人马上能看与改，补上「人来把控」；B、A 的成本主要在 TD 侧，按需推进。

## 5. 与 Design 开关（第 1 部分）的关系

Design 默认开启，可在 System → Experimental 关闭（[power-ups.md](./power-ups.md)）。关闭时：

- **skill 不注入**：宿主接口返回空，线程不带 Design 的 `--add-dir`、也不再有设计项目根的写权限；协调者提示里那句也不给。skills 目录属于启动签名，所以开关一变，线程的常驻进程在下一轮重启后生效；正在进行的一轮不被打断，但此时它对 Design API 的请求已是 403，文件写入在开关重新打开前不会出现在 Design 里（Design 关闭不删除作品）。
- 协调者看不到设计类型的线程选项与 Design 工具（工具表按开关生成；开关在运行中变化时，下一轮生效）。
- 已在运行的设计线程：工具与 Design API 返回「Design 已关闭」，线程以失败结束并释放 Lease；不删除作品。
- 对话里的作品卡退化为文本（作品名），点击进入 `/design` 的「已关闭，可开启」页。
- 导出的 PNG/PDF 等已是普通附件，照常预览。

## 6. Agent 操作是否等效（以内置 agent 为基准）

用户的理解（2026-12-30）：**Design 本质是 agent 改文件，普通线程加 skills（E）原理上就能做，覆盖大部分**；「简报」只是附带的上下文与限制，再加一把锁。核实后成立：

- 内置 agent（TB `internal/server/module/design/agent.go`，按 TD 简报启动）只有 Read/Edit/Write/Glob/Grep（另加生图），**没有** check、look、导出工具，系统提示还让它不跑构建与浏览器（TD `.design/slides-self-check.md`）。改动由文件监视器识别，不管谁写（TD `go/watch.go:108-110`）。
- 简报 = 请求原文 + 当前文件 `File` + 选中元素 `Pointed` + 最近改动 `Journal` + 附件（TD `go/agent_text.go:19-40`），core `agentBrief` 再加分类型系统提示、「Project settings now」、引用与 skills 目录（`addDirs`，TD `go/agent.go:266-292`）。

逐项对比（E = 只注入 skill；A0 = 线程挂 TD 自带的 `tingly-design mcp`（Node）；A-Go = TB 用 Go 模块的 `Brief`/`Lease`/指针等宿主接口）：

| 项目 | E | A0 | A-Go | 证据 |
| --- | --- | --- | --- | --- |
| 指令与 skills（简报） | 部分：只有 skills | 部分：skills 资源、`make`/`edit` 提示，`open` 返回设置；不是同一份 `agentBrief` | **等效**：`Handler.Brief` 即同一份 core 简报（小） | TD `go/agent_host.go:49`、`apps/server/src/mcp.ts` |
| 读写范围与权限 | 做不到：线程沿用自己的权限与工具（含 Bash） | 同 E | 可补齐（中）：按简报的 tools/addDirs/scope 启动线程，需要 Projects 接受按线程的范围；代价是失去 Bash/git/worktree | TD `.design/agent-scope.md` |
| 引用 | 做不到 | 做不到（MCP 无引用工具） | **等效**：简报含引用目录与 deny | TD `go/agent.go:283-292` |
| 选中区与当前页 | 做不到 | 做不到 | 可补一部分（小—中）：宿主填 `AgentAsk.File/Pointed`；实时选中只在开着的编辑器里（SDK `contextRef.read()`） | TD `.design/react-sdk.md:56` |
| 项目锁 | 做不到 | 做不到（Lease 在 Node HTTP 路由，不在 MCP；A0 也连不到 TB 的 Go 后端） | 可补齐（小）：TB 代线程调 `Handler.Lease`，内置 agent 得 409 `agentHeld` | TD `go/agent_host.go:91`、`.design/agent-host-integration.md:27` |
| 改动入 journal 与版本历史 | 等效（记为 `external`） | 同 E | 等效，持锁时记为 `claude` | TD `go/watch.go:108-110`、`go/agent.go:181` |
| 撤销一轮 agent 改动 | 做不到 | 做不到 | 做不到：编辑器只对内置运行记前后状态（内存）；以每轮前的版本快照代替，真补要改 TD（中） | TD `apps/editor/src/store/agent.ts:187-197` |
| 检查与自检 | 做不到（skill 让跑 CLI，但 TB 没有） | **超过基准**：`check`、`--snapshots`、`look`（需 Chrome） | 可补齐：纯规则 check 下沉 Go core（小），截图扩展 TB 的 Chrome 渲染器（中） | TD `go/README.md:94`；TB `internal/server/module/design/pages.go` |
| 导出 | 做不到 | **超过基准**：PNG/PDF/PPTX…（Chrome），视频另需 ffmpeg | 部分：Go 仅 ZIP 与 Claude Design 包；页面导出经 Chrome 渲染器（中），视频最难 | TD `go/routes.go:39`（`export:false`） |
| 进度与读写指针 | 部分：进度在 Projects；写入是匿名「编辑器外」指针，读不可见 | 部分：读声明找本机 Node 编辑器（`findEditor`），多半到不了 TB（推测） | 可补齐（小）：Go 已有 `POST /api/projects/{p}/pointer`，TB 把线程的 Read/Edit 事件转成带线程名的指针 | TD `go/pointer.go:13`、`apps/server/src/activity.ts:27-35` |

结论：MCP 工具本身不决定等效；等效的关键是简报、锁和指针（都在 Go 宿主接口里，TB 侧小改动），范围要 Projects 配合。check/look/导出是超过基准的附加能力。另一维度（人在编辑器里的体验：选中区、逐轮撤销、编辑器驱动的自检、与面板同一会话）只能由「人在 Design 里」获得，SDK 的 `agent.session` 宿主接管是那条路，暂不需要。

关于 A 的两种形态：A0 当天即与 TD CLI 等效，但依赖 Node（`npx -y tingly-box` 的用户本就有）、Chrome、视频还要 ffmpeg，且必须钉 `tingly-design@0.261228.1632`，裸 `npx -y` 会取最新版、与 TB 绑定的 Go v0.8.0 新老混用。A1（Go 原生）对 TD 而言目前不在计划内（TD `.design/design-sdk.md:53`：不要求 Go 支持 Chrome/ffmpeg 或 MCP）。

## 7. 方向：TD 提供积木，TB 组合；TD 不拆包

- 编辑器 SDK 给人用，Go 模块提供核心与后端，skills/简报（以及下面的 plugin）给 agent 用；用户可以随时在 Design 页面里交互，也可以把同样的能力交给 Projects。
- **不拆 npm 包**：积木已经是一个 `tingly-design` 包的子路径（`/react`、`/react/preview`、`/react/portal`、`/client`）加独立发版的 Go 模块，符合「只发布主包」的约定。缺的是 Go 侧接口：导出 skills（现在 `agentSkills` 未导出，只能从 `Brief().AddDirs` 间接拿）、纯规则 check 等下沉到 Go core、可选的 `design.Plugin(dir)` 装配函数（让任何 Go 宿主生成同一份 plugin，避免各自拼装）。
- 另一条线程的「Tingly Design 拆包讨论稿」（项目资料 `outputs/design/td-package-split-discussion.md`，未入库）结论一致：npm 不拆包，给子路径分稳定性等级，把面向 agent 的资源整理成一个 Claude Code 插件，补齐 Go 接口。

## 8. Claude Code plugin 与 design plugin

### 8.1 核实过的机制（Claude Code 2.1.358，`claude --help` 与 code.claude.com/docs/en/ 的 plugins、hooks、headless、mcp 各页）

- **按会话加载**：`--plugin-dir <目录或 .zip>`、`--plugin-url <zip URL>` 都是「for this session only」，可重复，不需要安装或 marketplace；插件 id 为 `<name>@inline`；`--bare` 下仍加载插件，但跳过插件的 hooks。
- **内容**：`.claude-plugin/plugin.json`（可选，只要 `name`）、`skills/`、`commands/`、`agents/`、`hooks/hooks.json`、`.mcp.json`、`bin/` 等；不能带 settings，根目录 `CLAUDE.md` 不加载。`.mcp.json` 支持 `${VAR}` 展开，宿主可经环境变量传按会话的能力 URL；`ANTHROPIC_AUTH_TOKEN` 一类凭据变量在 url/headers 里一律展开为空，要用自定义变量名。
- **hooks**：PreToolUse 以 exit 2 或 `permissionDecision:"deny"` 拦截工具调用；默认超时、崩溃会放行，`onFailure:"block"` 才会失败即拦。**拦不住 Bash 改文件**（文档：Edit|Write hook 不因 Bash 改写而触发，Bash 匹配是 best-effort，强制要用权限系统）。SessionStart 在 startup/resume 都触发；SessionEnd 在 SIGTERM 时运行（默认预算 1.5 s），SIGKILL 或崩溃不保证。
- **版本**：`--plugin-dir/--plugin-url` 没有校验或版本固定，内容就是宿主给的那份；`system/init` 会报告加载的插件与错误。
- **待冒烟验证**（文档未写明）：`-p` 下 `--plugin-dir` 插件的 MCP 服务器是否启动；`--strict-mcp-config`（协调者在用）是否丢弃插件 MCP；`--setting-sources ''` 对插件的影响；`-p` 下插件 skills 能否被模型自动发现。
- TB 现状：agentboot 的启动参数还没有 plugin 选项。

### 8.2 design plugin 方案

TB 按 Design 开关，从自己绑定的 Go 模块生成一个 plugin 目录，Projects 启动工作线程时以 `--plugin-dir` 挂上：

- **skills**：Go 模块内嵌的六类 skills，与内置 agent 同一份（即 E）；
- **`.mcp.json`**：指向 TB 的 HTTP MCP 端点（能力 URL 经环境变量传入）。第一期 `design_new/open`（在标准目录建或打开作品、设分组、由 TB 拿锁，返回简报里的设置与引用）、`design_list`、`design_done`（放锁）；第二期 `design_check`（等 TD 下沉 Go core）、`design_look`/导出（扩展 TB 的 Chrome 渲染器）；
- **hooks（补充防线）**：PreToolUse 对 Edit|Write|MultiEdit|NotebookEdit 做范围检查（`onFailure:block`），SessionStart/SessionEnd 拿锁放锁。

**锁、指针、范围放在宿主侧做，hook 只做补充**：Projects 本来就掌握线程的生命周期、settings 和工具事件——锁用 `Handler.Lease`（带 `ExpiresAt`），线程结束由 Projects 释放，不怕 SIGKILL；指针由线程工具事件转发；范围由 Projects 写入的 settings 保证（`additionalDirectories` 只放开打开的那件作品，配 `Edit(//abs/**)` 规则）。hooks 的价值在于同一个 plugin 离开 TB 使用时也有基本防线。

**版本对齐**：plugin 由 TB 从绑定的 Go 模块生成，MCP 也由同一 TB 进程提供，天然对齐；`plugin.json` 的 version 写 TD 的 Go 版本。TB 也可以把它以 URL 提供给用户自己的 Claude Code（`--plugin-url`）。

与 B、C、E：plugin 包含 E，并把 skills、MCP、hooks 打成一个有版本的单元；它替代「严格按简报启动」的 B——线程保留 Bash 与 worktree，范围靠权限规则 + hook 尽力保证（Bash 可绕过）；C 即下面的目标 2。

改动量：TB——agentboot 加 plugin 选项（小）、Projects 加「宿主提供 plugin 目录」接口（与 E 同一个，小）、MCP 端点（中）、锁与指针桥（小）；TD——导出 skills 或 Plugin 装配（小）、check 下沉（小—中）。

## 9. 三个目标的方案（取代第 4 节的推荐）

### 9.1 统一存放

- 标准目录用 TD 的 `~/.tingly-design/projects`：Design 页面、journal、版本历史、回收站、git 都在这里（`internal/server/server_design.go` 固定此目录）。
- Projects 只存引用（Projects 数据库里「项目 X 产出了作品 Y」，或 `library/outputs/<slug>/` 下一个小指针文件），并给作品打上以该 Projects 项目命名的分组，让 Design 页面按项目分组显示。Go 读 `.groups.json`（TD `go/lifecycle.go:92`），能否经路由写入分组待核实。
- 不放 library：TB 的 Go 后端能力声明 `links:false`，看不到外部文件夹；软链只跟一跳，TD 范围按真实路径解析；library 的删除语义不同。
- 改动：TB 中（线程新建作品走 Go Handler 的建项目接口、记录对应关系、设分组）；TD 基本不改。

### 9.2 打开与预览（像 md 一样）

- 复用 SDK `tingly-design/react/preview`（`ProjectPreview`、`projectPreviewFromFiles`；静态、不联网、不要 provider，TD `docs/en/embedding.md:293`）画对话里的作品卡片和 library/outputs 指针文件的预览页，上面放「在 Design 中打开」跳 `/design/<name>`；`send_file` 发出的 PNG/PDF 照常预览。
- Projects：`ProjectsHost` 加按类型渲染附件与 library 文件的插槽、对话引用 `design:<name>`（现在 HTML 只显示源码，`projects/.design/library-tree.md`）。TB：实现插槽、懒加载 SDK 预览、加解析指针并读作品文件的接口。TD：不改（多页缩略图浏览可能要补，推测）。前端中等改动。

### 9.3 在 Projects 里直接做 design

即 8.2 的 design plugin，加宿主侧的锁、指针与范围规则。

### 9.4 Design 关闭时

不挂 plugin（属于启动签名，下一轮生效）；正在跑的一轮里 MCP 返回「Design 已关闭」并释放锁；标准目录不动，Projects 的引用保留、卡片退化为作品名，点开进入 `/design` 的「已关闭，可开启」页；导出的附件照常预览。

### 9.5 推荐路径（未决定）

1. 目标 1 + 2 打底：标准目录、分组、Projects 引用、预览插槽（C）；主要在 TB，TD 基本为零。
2. 目标 3 第一期：design plugin（skills + new/open/list/done 的 MCP）+ 宿主侧锁、指针、范围规则；先冒烟验证 8.1 的待验证项。
3. 第二期：check（TD 下沉 Go core）、look 与页面导出（TB 的 Chrome 渲染器）；视频最后。
4. 可选：TB 以 URL 提供 plugin，给 TB 之外的 Claude Code 用。

## 10. 待拍板（均未决定）

1. 标准目录用 `~/.tingly-design/projects`、按 Projects 项目分组、Projects 只存引用（推荐），还是放进 Projects 的 library？
2. 预览做静态卡片加「在 Design 中打开」（推荐），还是在 Projects 页面里嵌入编辑器？
3. 设计线程的范围：保留 Bash 的普通线程，靠权限规则 + hook 尽力保证（推荐），还是严格按 TD 简报、去掉 Bash？
4. 是否同时把 plugin 以 URL 提供给 TB 之外的 Claude Code？
5. 是否同意 TD 不拆 npm 包，只在 Go 模块补接口（导出 skills 或 Plugin 装配、check 下沉）？

## 附：早先的待拍板（已被第 10 节取代，保留作记录）


1. 推荐顺序是否接受：**E + C → B → A**？
2. E 的写权限范围：只放开协调者指定的那一件作品（推荐，需要启动线程时带作品名），还是整个 `~/.tingly-design/projects`？
3. E 的检查与导出：在 TD 把 `check` 下沉到 core 之前，是否允许线程使用用户本机安装的同版本 `tingly-design` CLI（TB 检测版本，不符则不用），还是一律不检查、交给人在 Design 里看？
4. 设计工作最终放在哪种线程里：普通线程 + skill（E），还是后续升级为「设计线程」（B，cwd 为设计项目、无 worktree）？
5. 作品在 Projects 里的打开方式：跳转到 Design 页（推荐），还是 Projects 页侧栏内嵌编辑器？
6. Library 与 Design 目录是否保持分离（推荐），只经引用卡与 `send_file` 交付相连？

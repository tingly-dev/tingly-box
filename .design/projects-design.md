# 在 Projects 里直接用 Design：方案讨论

> 状态：**讨论稿，未实施**（2026-12-30；同日补充方案 E「skill 接入」）。Design 默认开启已随 #3494 合并。待用户拍板第 6 节的问题后再拆 issue。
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

## 4. 推荐（已按方案 E 更新）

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

## 6. 需要用户拍板

1. 推荐顺序是否接受：**E + C → B → A**？
2. E 的写权限范围：只放开协调者指定的那一件作品（推荐，需要启动线程时带作品名），还是整个 `~/.tingly-design/projects`？
3. E 的检查与导出：在 TD 把 `check` 下沉到 core 之前，是否允许线程使用用户本机安装的同版本 `tingly-design` CLI（TB 检测版本，不符则不用），还是一律不检查、交给人在 Design 里看？
4. 设计工作最终放在哪种线程里：普通线程 + skill（E），还是后续升级为「设计线程」（B，cwd 为设计项目、无 worktree）？
5. 作品在 Projects 里的打开方式：跳转到 Design 页（推荐），还是 Projects 页侧栏内嵌编辑器？
6. Library 与 Design 目录是否保持分离（推荐），只经引用卡与 `send_file` 交付相连？

# Image 绘画工作区

一条绘画是一项可以继续的创作，不是一张图片或一次请求。例如「海岸灯塔」有日落、晴空、月夜三组提示词，每组生成两张，共三条生成记录、六张结果，侧栏仍只有一行。用户编辑的是明确的提示词和参数，不依赖隐含的聊天上下文。

## Tingly-Design 项目目录

TB 固定使用独立发行版的默认受管项目目录 `~/.tingly-design/projects/`，不读取 `DC_PROJECTS`，不跟随 TB 配置目录。相同系统用户的 TB 实例与独立版共享这些项目；不访问独立版配置与外链项目列表，不自动迁移旧测试目录。自 Go v0.4.0 起，项目目录第一层的符号链接（只解析一跳，目标须是真实文件夹）与独立版一样作为项目打开；内建 Agent 仍不在符号链接项目里运行。两端可交替编辑，Go 模块仍不提供跨进程写锁，避免并发写入。

全部设计、新建与回收站使用 SDK `react/portal` 的列表、回收站、新建菜单（紧凑 chips）和归档助手，TB 负责页面、路由、权限、确认框、文案和下载。按后端能力提供每个项目 ⋯ 菜单中的「Download ZIP」（不含日志和设计系统，文件名取标题，排在移入回收站之前）和「Import ZIP or PowerPoint」（还需写入与新建权限；PPTX 在浏览器转换后上传项目 ZIP，Claude Design 包在页内拒绝、不上传）；后端声明 `archiveFull` 时（Go v0.4.0 起）另有「Download full ZIP」，带上变更日志与已安装的设计系统；声明 `claudeDesign` 时，画布、幻灯片、设计系统和 dashboard 还有「Download for Claude Design」，带不过去的内容以提示说明。导入跳过的内容以提示列出。编辑器开启 SDK 的浏览器导出、内建 Agent 和 Git，界面语言跟随 TB（`language`）。Git（变更记录的 Commit 与 Stages）由 Go 模块的 `Options.Git` 提供，TB 直接用模块自带的 `sdk.CommandGit()`（`internal/server/module/design/design.go`），不经 Projects；每个项目只用自己的仓库（工作树顶层就是项目文件夹，与独立版 TD 同一条规则，TD core 的 `projectRepo`），项目根目录、家目录等外层仓库一律不碰，项目首次确认提交时在自己的文件夹里建库；以前被提交进外层仓库的项目会显示为“还没有仓库”，外层历史保持原样；不运行 hook，不连远端；Git 与版本历史分开。渲染页（`RenderPage`）仍关闭 Git。版本历史、dashboard 查询（需 cgo 版 SQLite，TB 发行版本来就是 `CGO_ENABLED=1`）、设计系统与 Theme、模板、Convert to Motion、Claude Design 包、音频与 `content.json` 都由 Go 模块实现并在 health 的 `backendCapabilities` 里声明，TB 不另传能力表，编辑器与新建弹窗按它显示。

**关联页面（Go v0.4.0 `Options.Pages`）。** 「A page from another project…」要把另一个项目的一页画成 PNG。TB 的渲染器 `internal/server/module/design/pages.go` 照 TD 的参考实现：每画一页启动一个新的无头 Chrome（同一时间一个），经 `--remote-debugging-pipe` 驱动、不开端口，profile 放在短临时目录里，用完即删。它打开 Web UI 里的 `/design-render?p=&lang=`（`features/design/RenderPage.tsx`）：在登录与导航之外挂载 SDK 编辑器，`features.headless` 提供 `window.tinglyDesign`；渲染器给这个浏览器写入自己签发的 Design 会话 cookie（只作用于 `/api/v1/design/api/`，不经请求头、不进 localStorage），页面不需要也拿不到 TB 管理员令牌。Chrome 自己的沙箱始终开着，没有关闭开关；在 PATH 上找不到 Chrome/Chromium（或 macOS 的应用）、或二进制里没有嵌入 Web UI 时，`linkedPages` 为 false，编辑器不提供这一项。Windows 没有 fd 3/4 管道，关联页面关闭。

**Agent（#3241）。** 用的是编辑器自带的请求栏与对话栏，TB 不另做对话 UI、不建 Projects 线程。Go 模块（`Options.Agent`）负责 delegate、停止、插话、transcript、conversation 路由与 SSE `delegate` 事件，以及提示词、`.claude-session.json` 和 `.transcript.jsonl`，格式与独立版相同，两边可接着同一会话。TB 只提供执行器 `internal/server/module/design/agent.go`：在 Agent Boot 上跑一轮 Claude Code，经 TB 网关（与 Projects 线程同一套 env 与默认模型）；cwd 只接受项目根目录下直接的项目文件夹（拒绝根目录本身、符号链接、`.` 开头如 `.trash`、根外路径），启动方式与 TB 的 Projects 线程一致（Tingly-Design go/v0.9.0 起，见其 `.design/agent-scope.md`）：只传请求栏选的 `--permission-mode`（全部询问 `default` / 自动 `auto` / 从不询问 `bypassPermissions`，未给时为 `auto`；不认识的模式不启动）和 `--add-dir`（格式参考与引用目录），不加 `--setting-sources`、`--tools`、允许/禁止规则，也不关自动记忆：用户自己的 Claude Code 设置、CLAUDE.md、插件、hooks、MCP 照常加载，`CLAUDE_CODE_ENTRYPOINT` 与线程相同为 `tingly-box`。网关地址、密钥和模型由 TB 经环境变量与 `--model` 提供。模式要问的审批与提问交给编辑器的审批卡（TD 已去掉路径闸门，不再需要 `blocked_path` / `decision_reason_type`）。模型不支持 `auto` 时，模块会要求把这一轮切到 `acceptEdits`（`AgentTurnModes`）；一次性的 Agent Boot 句柄不能在运行中改模式，TB 暂未实现，这一轮就留在 `default`、每次编辑都问（经 TB 网关的 `cc` 模型实测 `auto` 可用）。一轮启动后不接收插话，由 Go 模块排到下一轮；停止只结束这一轮。路由沿用上面的 Design 会话 cookie 与 `_global.design` 开关；测试用 `WithDesignAgents` 注入 enginetest 模拟执行器。

## 入口与创建

- 桌面从 Design 一级入口进入，[手机](./mobile-ui.md)从「更多 → Design」进入。二级栏是两个组：**Image**（最近绘画；一条分隔线后是为绘画服务的**提示词助手**、**素材库**）与启用 SDK 时的**Design**（按更新时间取前八项；一条分隔线后是**全部设计**与**回收站**）。组头、行与分隔线与 Projects 侧栏同一套（`@tingly/ui` 的 `SidebarGroupHeader`、`sidebarRowSx`、`SIDEBAR_DIVIDER_SX`，宿主侧为 `frontend/src/layout/GroupedNav.tsx`）：组头左侧箭头折叠、按组记在本机，右侧 `+` 新建；行高 32px、16px 图标。组内分隔线只在两侧都有行时出现。Tingly-Design 使用独立的 `_global.design` 开关，默认开启（未设置时读作开，见 [power-ups.md](./power-ups.md)「Defaults」），可在扩展菜单、实验性功能设置中关闭；用户关过的保持关闭。Design 一级入口常驻（绘画仍在）。关闭后侧栏与手机切换器不再列出任何 Design 行，也不放启用按钮；项目深链接在页内说明已关闭并提供开启，不弹窗。关闭不删除项目，后端拒绝会话、文件、事件及原始资源请求。绘画和设计不迁移、不共享项目数据；`/image/api` 仍归网关，Design 二级栏最顶部另放一个「Image API」快捷入口（与网关里同一条目定义、同一页面，便于绘画时快速调参）；从 Design 点进去仍停留在 Design 栏并高亮该项，从网关进入则停留在 Agent 栏。最近绘画按持久化的 `order/profiles` 插入顺序倒序，新建在前，点击、改名、编辑和重载不换位；不按自动保存会改变的 `updatedAt` 排序。普通绘画显示名称和首张参考图或调色板图标，不是结果图库。
- `/image` 默认到 `/image/playground`，这是**起点页**，页上不输入：「生图」一排（第一张「自定义」，其后是风格卡）和启用 Tingly-Design 时的「设计」一排（SDK 的全部项目类型）。点生图卡就创建绘画（风格卡带着提示词，「自定义」为空白）并进入 `/image/profile/:id`，提示词与全部生成设置都在那里；点设计卡进入 `/design/new/blank?kind=`，直接打开该类型的新建对话框。`+` 也打开起点页，不预建记录。导入结果图或保存草稿同样创建绘画，名称可改。生成设置不折叠，全部直接显示。
- `/image/profile/:profileId` 打开已有绘画。旧 Profile 原地沿用，不必导入；`/image/profile/new` 转回新建页。无 `profileId` 的旧请求和导入图归入 Default，新建页保持空白。
- 图片和描述片段可跨绘画复用。只想得到文字时可直接用[提示词助手](./image-prompt-assistant.md)，不创建绘画。

## 工作台与提示词组

新建页和详情复用 `ImageGenPlaygroundCard`。桌面（lg 起）占满内容区，最小高度 600px；左栏 360–420px 放输入，右栏用剩余宽度展示结果网格。小屏上下排列，结果横向滚动。左边浏览、粘贴、手绘、选素材是**添加参考图**；右边导入和从剪贴板读取是**直接处理已有图片**，不发生成请求。

- 每组是一条完整提示词，不是拼接片段。共用参考图、模型、尺寸、质量、思考强度、张数与输出格式。标签可新增、复制、双击改名或删除，至少留一组。未命名时按位置编号，不随打字重排。
- 普通生成或 ⌘/Ctrl+Enter 只提交当前组。批量生成要明确勾选 1–4 个非空组，按钮显示总张数。上限约束一次提交，不限制保存的组数。每组单独发请求、独立显示成败；不是一个可整体回滚的批次。
- 已有绘画自动保存。`usePromptStore` 让输入只更新订阅者；停顿 600ms、换组、离开页面时同步当前文本。载入另一组的文字不能触发旧组的保存。切换绘画按 ID 重建编辑器。
- 参考图最多 5 张，由用户明确选择，不通过 `@` 隐式拼接、截断。拖动或方向键调整顺序；只有第一张的遮罩随请求发送。详见[局部重绘](./image-mask.md)、[草图与人偶](./sketch-canvas.md)。

尺寸、列数、缩略图档位等布局常量见 [Image 工作区 Token](./image-tokens.md)。

## 模型与接入

Image 绘画工作区为内置常驻入口，桌面和手机均无需开启。原「扩展」开关已退役，旧隐藏偏好 `imagegen` 不再生效。两端都在[智能网关 → API](./ui-redesign.md#智能网关导航)配置 Image API，绘画列表里不重复展示（Design 顶部的快捷入口除外，且不受隐藏偏好影响）；它以 `image-api` 单独记录置顶与隐藏偏好。`/image/api` 管理规则并提供试用入口；旧 `/agent/image`、`/agent/imagegen` 跳转到这里，`/agent/playground` 跳转到新建页。路由在 `frontend/src/routes/appRoutes.tsx`，侧栏在 `frontend/src/layout/useActivityItems.tsx`。

`ImageModelPicker` 展示服务商和模型。选择时先复用只路由到该组合的启用规则，否则按模型名创建规则并处理重名。多服务或启用有效智能路由的规则没有唯一组合，按规则名展示。请求中的 `model` 是规则名，不是绕过网关直调上游。

无参考图走 `images/generations`，有参考图走 `images/edits`，都经过 `/tingly/imagegen`。协议细节见[编辑网关](./image-edit.md)与[供应商适配](./image-edit-adapters.md)。[Image MCP](./image-mcp.md) 复用网关，不是浏览器绘画存储接口。

### 原生 GIF / SVG 输出

所有规则都展示默认、GIF 和 SVG，默认不传 `output_format`。前端不推断供应商、模型或账户权限，不限制数量、帧参数、遮罩与格式的组合，也不因切换模型改写已选格式。按用户填写的参数提交，由网关和供应商校验，失败时展示返回的状态和原因。

- GIF 独立于[本地切片导出](./image-slice.md)，展示并发送 `frame_count`（默认 9）、`frame_duration_ms`（默认 200）。SVG 展示可选编写模型 `svg.model` 和独立的推理强度 `svg.reasoning.effort`，默认不发送 `svg` 对象。格式切换不携带另一种格式的专属字段。两种输出隐藏思考强度，不传 `reasoning_effort`；切换回默认不带格式专属参数。
- 格式和动画参数随绘画、请求快照、重试与重新编辑保存。显式格式要求返回对应的内联文件，缺失或不匹配记为失败。解码后的原始 Blob 用于持久化、素材库和下载，不经画布转码；GIF 预览跳过静态缩略图，SVG 只作为图片预览，不把源码插入页面。

## 从结果继续工作

`useImageGenRuns` 按 `profileId` 过滤同一会话中的请求和导入图。第一次提交直接写入新绘画 ID；请求和取消控制器不随页面卸载消失。刷新后未完成的请求标为中断，可以重试。

| 操作 | 行为 |
|---|---|
| 查看来源 | 新记录保留组 ID、提交时的组名、实际提示词、参数、参考图和遮罩。改名或删组不改旧请求。旧记录可能没有组信息。 |
| 重试 | 用原请求再次发送，沿用失败卡片的 ID；不读取当前输入。 |
| 编辑这次请求 | 把提示词填入**当前组**，恢复共用参数、参考图及遮罩，不自动发送。模型已不可用时提示用户重新选择。 |
| 用作参考图 | 把选中的结果加入输入，不等于还原原请求。不会建立跨轮次的父子作品关系。 |
| 总览 | 工作面只展示最近 6 个时间线条目。总览按图片展开，最新在前，每页 24 张，可查提示词和文件名；失败和进行中也可见。 |
| 清空或删除 | 清空当前记录移除该范围的运行与导入图；删除绘画还会移除其输入和设置。两者都不删除已写入输出目录的文件。 |

大图预览可对照参考图和结果、复制提示词、反推、下载或[切分图片](./image-slice.md)。输出目录显示在结果区底部，不代表这些文件能恢复绘画。

## 素材库与本地存储

**绘画保存当前输入，记录保存当次请求，素材库保存主动留下的内容。** 在大图预览中留下图片，或从助手保存描述片段。库中图片可改名，片段可改名和编辑。选图和插入片段按副本使用；删除素材不级联删除已用到它的绘画，清空记录也不清空素材库。

| 浏览器 IndexedDB | 内容 | 入口（相对 `frontend/src/`） |
|---|---|---|
| `tingly-image-workspace` | `profiles`、`assets`、`snippets`、`ideaPrompts`、`imagePrompts` | `features/image/imageWorkspaceDb.ts` |
| `tingly-image-playground` | 生成记录、导入图及有序 ID 列表 | `features/image/utils/playgroundSession.ts` |

按条增量写入。新结果的 base64 通常转成 Blob；参考图保留文件，预览 URL 刷新后重建。旧记录兼容、素材去重和缩略图约束见[会话性能](./imagegen-session-perf.md)。IndexedDB 不可用时不能保证刷新后恢复；Mock 示例不是生产数据。

### Default 与旧版 Playground

- #3157 前后共用上述两个库。Image 页面读完绘画和历史后，仅在有无归属记录且尚无 `system-default` 时补一条绘画。按内部 ID 而非名称判断；用户自建的 Default、已有 Profile 和带其他 ID 的记录不变。系统行显示锁，不可改名、删除或从总览批量清空，仍能编辑和逐条管理记录。
- 归属在读取时解析，不改原始 `profileId`、结果 ID、导入图或素材库，不复制请求。`runIds` / `importIds` 指向逐条记录；各自缺少索引时兼容 `runs` / `imports` 数组，保留旧键。绘画与顺序同事务写入，不另写迁移标记，写入失败后重载可重试；已有 Default 的编辑不会被重置。读取不完整时保留可读取的记录，绘画工作台提示用户，禁止覆盖对应集合；Default 中已完成的请求仍可另存为绘画。
- 以记录中的非空提示词按新到旧去重建组，共用参数、参考文件及首张遮罩取最近一次请求；每条历史仍有各自的请求快照和结果，不能据此还原未保存的输入、草图图层、失效链接或已丢失的文件。只有导入图时保留一个空输入组，不把导入图当参考图。旧版没保存组 ID 时不猜测历史组关系。

**尚未实现**：服务端作品持久化、跨设备同步和可遍历的图片来源关系。不能仅凭相同提示词推断来源，也不能把输出目录当作完整备份。

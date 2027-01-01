# Design documents — topic index

这里按职责导航设计文档。文件内的“当前契约 / 实施状态 / 历史基线 / 提案”
应明确区分；索引的状态只概括范围，具体未完成项以各文档为准。

维护约定：

- 现行契约由主题正文维护；迁移前分析明确标成历史，不在历史段追改旧路径。
- 提案中的 schema、API 与未来能力不能当成已存在的实现。
- **所有 pencil 独立保存**，命名为 `主题.pencil.md`；UI 面板可用 `主题-panel.pencil.md`。
  正文解释契约和取舍，pencil 表达流程、状态或布局。双方互相链接，职责有交集时指定权威来源。
- 用 `internal/typ/flag_registry.go` 核对 flag 清单；新增 flag 同步正文与测试矩阵。
- 重命名或拆分时更新正文、README 与源码注释引用；Claude Code 的旧入口保留为索引。
- 文件路径缺失不总是偏误：历史路径、提案文件与 codegen 产物分别注明，勿伪装成现行代码地图。

## 独立 pencil 文档

| 文档 | 职责 | 配套说明 |
|---|---|---|
| [load-balancing.pencil.md](./load-balancing.pencil.md) | 选路总览、运行时状态和诊断面 | [tier-routing.md](./tier-routing.md) |
| [tier-routing.pencil.md](./tier-routing.pencil.md) | 跨请求 tier/breaker、恢复及与请求内 retry 的衔接 | [tier-routing.md](./tier-routing.md) |
| [request-failover.pencil.md](./request-failover.pencil.md) | 一次请求内 prologue、候选切换和每次重新变换 | [tier-routing.md](./tier-routing.md)、[请求管线](./protocol-stage-pipeline.md) |
| [session-affinity.pencil.md](./session-affinity.pencil.md) | strict TTL、分区 pin 与重新锁定时间线 | [tier-routing.md](./tier-routing.md) |
| [protocol-stage-pipeline.pencil.md](./protocol-stage-pipeline.pencil.md) | Source/Target 阶段装配与迁移图 | [protocol-stage-pipeline.md](./protocol-stage-pipeline.md) |
| [bench.pencil.md](./bench.pencil.md) | 测试台线框；被放弃的布局明确标注 | [bench.md](./bench.md) |
| [probe-panel.pencil.md](./probe-panel.pencil.md) | Probe 面板轴、打开状态与 cURL 流程 | [probe.md](./probe.md) |
| [imbot-output.pencil.md](./imbot-output.pencil.md) | 消息序列及回复归属；历史图与现行降级分开 | [imbot-output.md](./imbot-output.md) |
| [npm.pencil.md](./npm.pencil.md) | `tb gui` / `tb app` 与 `npx tingly-box-gui` 的启动、取回与缓存流程 | [npm.md](./npm.md) |
| [projects-desk-absorption.pencil.md](./projects-desk-absorption.pencil.md) | Desk 并入 Projects：前后对比、数据模型、宿主能力与插槽、切换流程、等待信号、文件去向 | [projects-desk-absorption.md](./projects-desk-absorption.md) |
| [projects-im.pencil.md](./projects-im.pencil.md) | IM 并入 Projects：绑定模型、入站/出站路由、双端审批、页面去向与绑定入口、阶段并行关系 | [projects-im.md](./projects-im.md) |

## 架构与持久化

| 文档 | 内容 | 状态 / 阅读边界 |
|---|---|---|
| [backend-organization.md](./backend-organization.md) | Backend Organization | 步骤 1–6 已落地；后续 backlog |
| [protocol-server.md](./protocol-server.md) | ProtocolServer — 模型服务面从 internal/server 独立 | 设计说明；局部实施状态见正文 |
| [protocol-client-boundary.md](./protocol-client-boundary.md) | internal/protocol 与 internal/client 的边界 | 设计说明；局部实施状态见正文 |
| [protocol-transform.md](./protocol-transform.md) | protocol/transform 架构设计 | 设计说明；局部实施状态见正文 |
| [usecase-layer.md](./usecase-layer.md) | internal/usecase | 设计说明；局部实施状态见正文 |
| [agent-config-ssot.md](./agent-config-ssot.md) | Agent 配置单一来源：解析管线、优先级、生效时机与各 consumer 的迁移 | Phase 1（resolver + CLI/Projects 迁移）已实现；后续阶段为提案 |
| [db.md](./db.md) | Database Layer (internal/db) | 设计说明；局部实施状态见正文 |
| [db-schema-gate.md](./db-schema-gate.md) | 启动期 schema 门控：模型指纹 + PRAGMA schema_version 相符时跳过 AutoMigrate/DDL，数据回填照跑 | 已实现 |
| [sqlite-open.md](./sqlite-open.md) | SQLite 打开方式统一：标准 DSN（WAL/FK/busy_timeout/_txlock=immediate）、各模块 opener 归属、外部库（Codex）例外 | 已实现 |
| [config-migration.md](./config-migration.md) | Config Migration Pipeline | 设计说明；局部实施状态见正文 |
| [rule-storage.md](./rule-storage.md) | Rule 存储迁移：config.json → SQLite | 设计说明；局部实施状态见正文 |
| [rule-uuid.md](./rule-uuid.md) | Rule UUID Conventions | 设计说明；局部实施状态见正文 |
| [remote-storage.md](./remote-storage.md) | Remote 存储重设计 | chat 表仍在用；session 存储随旧路径删除（remote-into-projects.md 第 4 期） |
## 协议、路由与请求能力

| 文档 | 内容 | 状态 / 阅读边界 |
|---|---|---|
| [protocol-stage.md](./protocol-stage.md) | Protocol Stage | 设计说明；局部实施状态见正文 |
| [protocol-stage-pipeline.md](./protocol-stage-pipeline.md) | Protocol Stage 请求管线 | 设计说明；局部实施状态见正文 |
| [protocol-responses.md](./protocol-responses.md) | Responses Protocol Contract | 设计说明；局部实施状态见正文 |
| [stream-converter-pipeline.md](./stream-converter-pipeline.md) | Stream Converter Pipeline | 设计说明；局部实施状态见正文 |
| [multimodal-content.md](./multimodal-content.md) | Multimodal content — protocol catalog & conversion contract | 设计说明；局部实施状态见正文 |
| [anthropic-sdk-stream-tool-name-restoration.md](./anthropic-sdk-stream-tool-name-restoration.md) | Restoring tool names in Anthropic streaming responses | 设计说明；局部实施状态见正文 |
| [openai-endpoint-routing.md](./openai-endpoint-routing.md) | OpenAI Endpoint Routing 设计 | 设计说明；局部实施状态见正文 |
| [tier-routing.md](./tier-routing.md) | Tier-Based Service Routing | 设计说明；局部实施状态见正文 |
| [smart-routing.md](./smart-routing.md) | Smart Routing 位置目录与 `first_user`/`latest_user` 语义 | 已实现；实现见 [package README](../internal/routing/smartrouting/README.md) |
| [rule-flags.md](./rule-flags.md) | Rule Flags 设计与实操 | 设计说明；局部实施状态见正文 |
| [thinking-levels.md](./thinking-levels.md) | Per-model thinking levels (rule flag, model meta, Codex catalog) | 已实现（#3288） |
| [provider-flags.md](./provider-flags.md) | Provider Extensions & Provider/Model/Rule Flags | rule headers 已实现；provider/model 提案 |
| [user-agent.md](./user-agent.md) | User-Agent 处理与优先级 | 设计说明；局部实施状态见正文 |
| [vision-proxy.md](./vision-proxy.md) | Vision Proxy | 设计说明；局部实施状态见正文 |
| [model-data.md](./model-data.md) | 模型数据分层 | 设计说明；局部实施状态见正文 |
| [model-list.md](./model-list.md) | Model List 获取 / 缓存 / 兜底 设计 | 设计说明；局部实施状态见正文 |
| [dual-provider.md](./dual-provider.md) | Dual Provider | 设计说明；局部实施状态见正文 |
| [local-inference.md](./local-inference.md) | 本地推理：把 tingly-infer 作为 TB 的原生 local provider 接入（无 CGO、进程内 Go 调用；协议映射、模型生命周期、缓存身份与用量、能力分期、符号链接搭建方案） | P1 对话已在本地分支实现（TEP-3393 / #3393），未合入 |
| [infer-extension.md](./infer-extension.md) | Infer 扩展：仿 Design 的独立开关 `_global.infer`、后端 `internal/infer` 与 `/api/v1/infer/...`、独立前端包 `@tingly/infer`；目录浏览、安装进度、Use for 路由、测试、卸载；后端 API、配置 v2、分期与测试计划 | 计划；未实施 |
## 接入、凭证与配额

| 文档 | 内容 | 状态 / 阅读边界 |
|---|---|---|
| [connect-ai-flow.md](./connect-ai-flow.md) | Connect AI Flow | 设计说明；局部实施状态见正文 |
| [oauth.md](./oauth.md) | OAuth | 设计说明；局部实施状态见正文 |
| [antigravity.md](./antigravity.md) | Antigravity Code Assist 请求与响应契约、验收及来源边界 | 已实现；独立规格，非严格 clean-room 隔离声明；尚未用真实账号验证 |
| [third-party-credentials.md](./third-party-credentials.md) | Third-Party Cloud Credentials (AWS Bedrock / GCP Vertex / Azure OpenAI) | 设计说明；局部实施状态见正文 |
| [kimi-config.md](./kimi-config.md) | Kimi Code OAuth & Client Round Trip: Design and Decisions | 设计说明；局部实施状态见正文 |
| [zcode-oauth.md](./zcode-oauth.md) | ZCode OAuth (GLM Coding Plan) | 设计说明；局部实施状态见正文 |
| [provider-rewards.md](./provider-rewards.md) | Provider rewards：GLM 重置卡读取与使用、WorkBuddy 每日签到（自动领取） | 设计说明；协议为社区来源，未经真实账号验证 |
| [workbuddy-oauth.md](./workbuddy-oauth.md) | WorkBuddy OAuth、额度 (Tencent WorkBuddy / CodeBuddy) | 已实现；与第三方实测实现对齐，尚未用真实账号验证，见正文 |
| [workbuddy-agent.md](./workbuddy-agent.md) | WorkBuddy as an agent（自定义模型接入、Auto Config 写已安装版本的 `~/.workbuddy/models.json`（国内版）/ `~/.workbuddy-ai/models.json`（国际版）） | 已实现；2026-10-21 在 Windows 实机确认文件位置与数组格式 |
| [deepseek.md](./deepseek.md) | DeepSeek | 设计说明；局部实施状态见正文 |
| [codex.md](./codex.md) | Codex as a Client | 设计说明；局部实施状态见正文 |
| [codex-auth.md](./codex-auth.md) | Codex Auth Modes: gateway, direct ChatGPT, and hybrid | 设计说明；局部实施状态见正文 |
| [codex-config.md](./codex-config.md) | Codex Quick Config: Design and Decisions | 设计说明；局部实施状态见正文 |
| [codex-system-proxy.md](./codex-system-proxy.md) | Codex: use the system proxy (`features.respect_system_proxy`) | 已决定并实施 |
| [claude-code.md](./claude-code.md) | Claude Code — design index | 入口索引；会话与 OAuth 兼容层独立 |
| [claude-code-config.md](./claude-code-config.md) | Claude Code Quick Config: Design and Decisions | 设计说明；局部实施状态见正文 |
| [claude-code-slots.md](./claude-code-slots.md) | Claude Code: per-slot rules (no modes) | 已实现（TEP #2197）；取代 unified/separate 模式 |
| [claude-code-default-switch.md](./claude-code-default-switch.md) | Claude Code: use a profile as the default | 已实现：显式覆盖，无备份无还原 |
| [claude-profile-mcp.md](./claude-profile-mcp.md) | Claude Code profile 接入 Tingly Box MCP：MCP token、客户端短工具名、已接入 MCP 不再注入模型请求、profile 选择 MCP Profile 后启动时生成 `--mcp-config` | 部分实现（§4）；Projects 启动与 Default 待做（§5） |
| [cursor.md](./cursor.md) | Cursor Scenario — the public-URL constraint | 设计说明；局部实施状态见正文 |
| [opencode-session.md](./opencode-session.md) | OpenCode Zen session header | 设计说明；局部实施状态见正文 |
| [opencode-quota.md](./opencode-quota.md) | OpenCode（Zen / Go）配额方案 | 设计说明；局部实施状态见正文 |
| [amp.md](./amp.md) | Amp as a Client：Neo 起推理在 Amp 服务器，本地无法拦截；只做 Cursor 式引导（Model Routing → Custom URL，需公网 HTTPS），原 `amp.url` 自动配置已移除 | 已实现（引导）；`amp.url` 方案 2026-12-18 移除 |
| [quota-semantics.md](./quota-semantics.md) | Quota 语义归一 | 设计说明；局部实施状态见正文 |
| [routing-limits.md](./routing-limits.md) | 路由限额算子：账号/规则/模型并发上限 + 滑动窗口用量/额度，及按人员（Sharing Key）、Team 整体、Team 成员默认的限额（Team 友好） | 已实现；研究见 `.research/routing-concurrency-usage-operators.md` |
| [quota-relay.md](./quota-relay.md) | Quota 中继：端侧看到中央的 quota | 设计说明；局部实施状态见正文 |
| [quota-backoff.md](./quota-backoff.md) | Quota 请求失败退避 | 已实现 |
| [quota-freshness.md](./quota-freshness.md) | Quota 新鲜度：保留的旧读数只给人看，不进路由/限额/中继/agent | 已实现 |
| [team.md](./team.md) | 智能网关内置 Team（始终可用，无需全局开关）、单个团队停用与删除、Team Key 授权边界 | 正式功能；入口见 §9 |
| [security.md](./security.md) | Security: Design Decisions | 设计说明；局部实施状态见正文 |
## Agent、Bot 与会话

| 文档 | 内容 | 状态 / 阅读边界 |
|---|---|---|
| [agentboot-primitives.md](https://github.com/tingly-dev/agentboot/blob/main/.design/agentboot-primitives.md) | AgentBoot 原语（唯一的原语文档）：会话、消息、控制、事件、提问、状态、工具七个原语；命令和 skill 属于用户输入；新功能＝新的一种控制或事件；会话是常驻的服务；服务化约定；分阶段；决定、不采用与待定 | 原语已定；P1–P3b、R1–R7、R4b 已实现，R8 与 P4–P6 待定 |
| [agentboot-runtime.md](https://github.com/tingly-dev/agentboot/blob/main/.design/agentboot-runtime.md) | AgentBoot 运行时：按原语记实现决定（常驻进程与进程池、崩溃续接、插入、在线控制、侧问与压缩、事件转换、提问簿、状态快照与对 CLI 状态的观测、宿主工具、代码组织）及不采用 | 已实现（Claude Code 适配） |
| [composer-input-history.md](./composer-input-history.md) | Composer 输入历史：`useInputHistory`（@tingly/ui）的按键与光标规则、菜单优先、IME、来源合并与本地存储 | 已实现 |
| [claude-code-oauth-compat.md](./claude-code-oauth-compat.md) | Claude Code OAuth compatibility — wire identity and version profiles | 已实现 profile；限制见 §B7；各版本逆向记录见 `.research/claude-code/`（最新 2.1.347） |
| [bot-arch.md](./bot-arch.md) | Bot Architecture — resource, channel, consumers (+ naming) | 设计说明；局部实施状态见正文 |
| [bot-im-alias-display.md](./bot-im-alias-display.md) | Bot / IM 统一展示格式 `平台 · alias · id`（群聊：`平台群 · alias · id`） 与命名模型（平台名即默认别名，不覆盖用户别名） | 已实现；拆出的后续项见正文 §7 |
| [bot-capability-access-control.md](./bot-capability-access-control.md) | Bot Capability Access Control — Bot、Direct Chat、Group 与 Actor | 资源/授权核心已实现；验收项按正文核对 |
| [bot-interaction-api.md](./bot-interaction-api.md) | Bot Interaction Interface — auth + open two-kind API (notify / interactive) | 通用 API 已实现；旧 hook HTTP 鉴权待迁移 |
| [bot-panic-isolation.md](./bot-panic-isolation.md) | Bot Panic Isolation — recover at the trust boundary | 设计说明；局部实施状态见正文 |
| [imbot-sync.md](./imbot-sync.md) | ImBot State Sync: Event-Driven with a Reconcile Backstop | 设计说明；局部实施状态见正文 |
| [imbot-output.md](./imbot-output.md) | ImBot 输出预估 — Predicted Per-Platform Chat Output, and the Noise Problem | 当前矩阵 + 已标注的修复前推演 |
| [im-feishu.md](./im-feishu.md) | Feishu/Lark: IM Service Built Directly, Not via the Fat SDK Client | 设计说明；局部实施状态见正文 |
| [remote-cc-profile.md](./remote-cc-profile.md) | Remote @cc Profile Selection | `@cc` 已退役；bot 的 profile 如何用于 Projects 线程见 remote-into-projects.md |
| [projects-attachments.md](./projects-attachments.md) | Projects 附件：文件、图片、长文本作为输入，统一落盘在项目 uploads（TEP-2107） | 进行中 |
| [projects-fetch.md](./projects-fetch.md) | projectsFetch 跨源请求（桌面 Wails）如何重放请求体而不整段读入内存；取舍与浏览器支持 | 已实现 |
| [projects-panel.md](./projects-panel.md) | Projects 面板：项目和工作目录共用一个侧边栏（TEP-2063） | 已实现 |
| [projects-desk-absorption.md](./projects-desk-absorption.md) | Desk 并入 Projects：工作目录会话、宿主能力与插槽、切换 | 已实施 |
| [projects-im.md](./projects-im.md) | IM 聊天并入 Projects：chat 绑定到线程、IM 里审批、点名线程（TEP-2143；旧路径保留的决定见下一行） | 部分实施 |
| [remote-into-projects.md](./remote-into-projects.md) | Remote 的聊天控制（`@cc`、`@tb`、`/cd` 等）逐项迁到 Projects 的文件夹或项目，Remote 只留接入层 | 已实施；`@tb`/`@cc` 已下线 |
| [projects-sessions.md](./projects-sessions.md) | Projects 的统一模型：一切会话都是 Thread（项目对话、线程、文件夹会话、IM 聊天同构），Claude 调研、命名收拾、迁移与交付 | 已实施 |
| [remote-hosts.md](./remote-hosts.md) | 远程主机：Workspace 通过 SSH 接入另一台机器上的 tingly-box，其项目在同一套 Projects 页面里像本机一样使用（D14：一个 Projects API，服务端按 `<host>~<id>` 分发）；配置、隧道、寻址、信任边界与 UI 摆放 | 后端 PR #3204，前端 PR #3228；V3 为提案 |
| [team-remote-hosts.md](./team-remote-hosts.md) | 远程主机上的 Team：Team 页面用到的端点全部收拢到 `/api/v2/teams`（按 team id 寻址，委托原有 handler，无兼容层），再用 Projects 的网关引擎按 `<host>~<team_id>` 转发；provider 写操作不转发 | T1–T5、网关（G1–G9）与 UI 已实现；Q1–Q4 已决定；T6（Team 完整 API 域，v1 不再写 Team 数据）已决定 |
| [custom-composer-commands.md](./custom-composer-commands.md) | 自定义 composer 斜杠命令，按 AAIF Agent Skills 标准：项目 `.agents/skills/<name>/SKILL.md` 为规范存储，`.claude/skills`、`.claude/commands` 只读兼容，`config.json` 的 `custom_commands` 为全局兜底；解析/发现/校验/监听在独立公共模块 `agentskills`（独立 go.mod、仅标准库），服务端展开、composer 管理对话框 | 已实施（v3：Agent Skills） |
| [thread-cleanup.md](./thread-cleanup.md) | Projects 线程清理与 worktree 回收：Archive（释放 worktree、保留分支、可 Restore）、Delete、安全检查、批量清理与自动策略；含本机积压实测 | 提案，等待决定；未实施 |
| [projects-ui.md](./projects-ui.md) | Projects 面板的 UI 对齐：对照 TB 页面和官方 Projects 的审查与分批计划 | 进行中 |
| [sandbox.md](./sandbox.md) | 沙箱（`sandbox/` 模块）：安全模型 G1–G7、五轴行为模型与级别（含网络四个可达面、Expose）、原语接口、运行时映射、Projects 默认值、推进步骤 | 权威；bwrap/microvm/allowlist/limited 已实施，internet/Expose/记账为决定待实施 |
| [projects.md](./projects.md) | Projects 接入（宿主侧）：`projects/` 模块、Host 适配器、`projects` 开关、导航与命名；契约见 `projects/.design/projects.md` | 设计说明；代码已搬入，接入未开始 |
| [smart-guide-on-claude-code.md](./smart-guide-on-claude-code.md) | Smart Guide on Claude Code (retiring tingly-agentscope) | 已废弃方案；`@tb` 已下线（remote-into-projects.md） |
| [smart-guide-react-anthropic-sdk.md](./smart-guide-react-anthropic-sdk.md) | Smart Guide: in-house ReAct loop on the official Anthropic SDK | 起源记录；`@tb` 已下线（remote-into-projects.md） |
## Image 与图形工具

| 文档 | 内容 | 状态 / 阅读边界 |
|---|---|---|
| [image-workspace.md](./image-workspace.md) | 先读：常驻 Image 工作区与网关 Image API 的分工、绘画列表、提示词组、批量生成、结果复用、素材库与本地存储 | 已实施；不含服务端作品同步 |
| [image-prompt-assistant.md](./image-prompt-assistant.md) | 提示词助手：扩写与反推、独立使用和绘画内回填（TEP-2226、TEP-2206） | 已实施 |
| [imagegen-session-perf.md](./imagegen-session-perf.md) | 图片字节、缩略图、跨刷新恢复与旧数据兼容 | 性能约束与历史测量 |
| [image-edit.md](./image-edit.md) | Image Edit(/images/edits) | 设计说明；局部实施状态见正文 |
| [image-edit-adapters.md](./image-edit-adapters.md) | Image Edit 适配器(xAI / 千帆 / DashScope) | 设计说明；局部实施状态见正文 |
| [image-mask.md](./image-mask.md) | Image Mask(绘画工作区的局部重绘) | 设计说明；局部实施状态见正文 |
| [image-slice.md](./image-slice.md) | Image Slice(绘画工作区的切分下载) | 设计说明；局部实施状态见正文 |
| [sketch-canvas.md](./sketch-canvas.md) | Sketch Canvas(绘画工作区的草图与人偶输入) | 设计说明；局部实施状态见正文 |
| [mannequin-standard.md](./mannequin-standard.md) | 人偶标准(Mannequin Standard) | 设计说明；局部实施状态见正文 |
| [pose-from-image.md](./pose-from-image.md) | 从一张图片得到姿势 | 关键点换算已实现；模型接入/交付待决定 |

另见「产品、前端与宿主」中的 [Image MCP](./image-mcp.md)（工具调用，不负责作品存储）。

## 观测与测试

| 文档 | 内容 | 状态 / 阅读边界 |
|---|---|---|
| [usage-tracking.md](./usage-tracking.md) | Usage & Token Tracking | 设计说明；局部实施状态见正文 |
| [usage-analytics.md](./usage-analytics.md) | Usage Analytics | 设计说明；局部实施状态见正文 |
| [ttft.md](./ttft.md) | TTFT（Time To First Token）记录 | 设计说明；局部实施状态见正文 |
| [logging.md](./logging.md) | 日志系统：架构与上游错误分类 | 设计说明；局部实施状态见正文 |
| [recording.md](./recording.md) | Recording 梳理:意图、现状与整合方向 | Phase 1/1.5/2 完成；wire/EventTap 待做 |
| [otel.md](./otel.md) | OTel 可观测性设计 — internal/otel | 设计说明；局部实施状态见正文 |
| [probe.md](./probe.md) | Probe Subsystem | 设计说明；局部实施状态见正文 |
| [bench.md](./bench.md) | Bench — 智能网关 → Power-ups 常驻测试台 | 实验性，无需开启 |
| [test-infrastructure.md](./test-infrastructure.md) | Test Infrastructure | 设计说明；局部实施状态见正文 |
| [harness-matrix.md](./harness-matrix.md) | Harness Matrix | 设计说明；局部实施状态见正文 |
| [harness-duo.md](./harness-duo.md) | Harness Duo — two-process memory & protocol verification | 设计说明；局部实施状态见正文 |
| [harness-trio.md](./harness-trio.md) | Harness Trio — client / mid / upstream 功能、性能与稳定性 | 已实现；覆盖范围与限制见正文 |
| [harness-remote.md](./harness-remote.md) | Harness Remote — in-process IM chat e2e for remote/control/remoteagent | 设计说明；局部实施状态见正文 |
| [harness-agent-testing.md](./harness-agent-testing.md) | Runbook — tingly-box 阶段验收基线 | 设计说明；局部实施状态见正文 |
| [harness-npm.md](./harness-npm.md) | Harness npm — 用本地 registry 和虚拟版本号，从当前源码演练整条 npm 发布与安装链路 | 脚本 `build/npx/harness-npm.sh`；CI 里只有手动触发的 `harness-npm.yml`（Linux、macOS、Windows 三平台） |
| [cli-harness-refactor.md](./cli-harness-refactor.md) | cli/harness review after the canonical VModel definition change, with a phased refactor plan | 提案；P0 随文档提交，其余阶段待确认 |
| [rule-flag-testing.md](./rule-flag-testing.md) | Rule-Flag Behavior Testing | 设计说明；局部实施状态见正文 |
| [vmodel.md](./vmodel.md) | vmodel — design index | 入口索引 |
| [vmodel-definitions.md](./vmodel-definitions.md) | VModel 统一定义、严格加载与共享运行时 | #2618/#2624 已合并；场景集成在 PR #2621 |
| [vmodel-scenario.md](./vmodel-scenario.md) | VModel 固定模型入口、页面联动与独立 CLI | #2621 已实现；已变基到包含 #2618/#2624 的 main |
| [vmodel-benchmark.md](./vmodel-benchmark.md) | vmodel as a shared real-world benchmark | Phase 1–3 已完成 |
| [vmodel-sequence.md](./vmodel-sequence.md) | Virtual sequence models | 设计说明；局部实施状态见正文 |
| [vmodel-transport.md](./vmodel-transport.md) | vmodel transport — dispatch virtual providers over HTTP, not in-memory | 内存 listener 已实现；unix socket 未做 |
| [python-sdk.md](./python-sdk.md) | Python SDK (tingly) — v1 framework | 设计说明；局部实施状态见正文 |
## 产品、前端与宿主

| 文档 | 内容 | 状态 / 阅读边界 |
|---|---|---|
| [ux-principles.md](./ux-principles.md) | UX-First 原则 | 设计说明；局部实施状态见正文 |
| [server-tool.md](./server-tool.md) | **Server Tool 概念**：服务器内置、由网关在请求路径上执行并注入的工具；与 rule flag、MCP 无关；Web Tool 的分类和边界（Advisor 已改为 MCP source） | 现行契约 |
| [mcp.md](./mcp.md) | **MCP / Server Tool / Web Tool 总览（SSOT）**：来源、MCP profile、Server Tool、Web Tool 的关系；各自在哪里启用；网关请求路径与 profile 端点路径；列表/分组 UI；被推翻的决定（历史） | 已实现（#2874 #2885 #2894）；合并了原 mcp-profiles / mcp-settings-ia / mcp-tool-groups |
| [tools.md](./tools.md) | Tools 区目标信息架构：Connections + Access profile；Advisor 已改为内置 MCP source（见 advisor-mcp.md）；Server Tools 页面/来源退役；Default profile 退役为隐式 All tools（含折叠 caveat 与迁移） | 后端已实现；前端暂存（独立分支） |
| [advisor-mcp.md](./advisor-mcp.md) | **Advisor MCP**：Advisor 改为进程内内置 MCP source（`advisor` 工具，agent 传入问题与上下文，经网关 chat 路由咨询第二个模型）；删除网关注入版、`advisor` rule flag 与 Server Tools 页；修复 #3262 | 已实现 |
| [github-mcp.md](./github-mcp.md) | GitHub MCP 预设：固定工具子集 + 每个 MCP profile 的仓库范围（TEP #2308） | 已实现 |
| [image-mcp.md](./image-mcp.md) | 内置 Images MCP 来源：`image_generate` / `image_edit`，复用 imagegen rule 路由，返回文件路径 + 预览图，可指定输出路径（TEP #3142） | 已实现；真实 Claude Code 探测待做 |
| [mcp-paste-import.md](./mcp-paste-import.md) | 连接表单里粘贴命令/配置自动填字段（纯前端） | 已实现 |
| [webtool.md](./webtool.md) | Web Tool 只在 rule flag 上（TEP #2889，无全局开关）：每个工具一行就地选来源、填 key；key 全局一份、只写，MCP 配置响应脱敏 | 已实现（#2885） |
| [agent-quickstart.md](./agent-quickstart.md) | Agent 页 Quick Start 与安装入口 | 已实施（TEP-2336） |
| [onboarding-ux.md](./onboarding-ux.md) | Onboarding UX — guidance for first-time users | 设计说明；局部实施状态见正文 |
| [ui-redesign.md](./ui-redesign.md) | [智能网关导航](./ui-redesign.md#智能网关导航)：分组、置顶、编辑、归属与落点；[用户指南](../docs/user-manual.md#gateway-navigation) | 导航已实施；后文保留重设计调研、撤回及后续项 |
| [guardrails-security.md](./guardrails-security.md) | Security Guardrail 单页重设计：4 个入口合并为 1、上组下事件的分栏、策略弹窗、组内覆盖率、历史分页（100/页，翻页在表头上方） | 已实现（纯前端） |
| [power-ups.md](./power-ups.md) | Power-ups：齿轮菜单与 System → Experimental 共用一份开关注册表与状态；新增 flag 的步骤与完整性测试 | 已实现 |
| [agent-page-redesign.md](./agent-page-redesign.md) | Agent 页重设计 — 模板、配置状态与实施边界 | A–D 落地；E 部分撤回；Profile 暂缓 |
| [ux-review.md](./ux-review.md) | UX 梳理 — 前端"杂乱"的审计、讨论与决定 | 讨论中；Star 入口、Dashboard 头部、Agent 页 v4 已确定并有 PR |
| [homepage-switcher.md](./homepage-switcher.md) | GitHub Pages 首页：产品与语言切换器（Tingly Box ⇄ Tingly Projects、EN ⇄ 中文，注册表可扩展、按浏览器记住、每页一个 URL）、Projects 页（智能协调·多线并行·无限可能）与其自上而下的节点协同图 | 已实现 |
| [workspace-layout.md](./workspace-layout.md) | Workspace 布局 — 保留全部摆放、统一内容与交互的一致性契约（方案 C）；备选 A / B；首页部分已批准；与 [projects-placement.md](./projects-placement.md) 相关 | 提案，等待决定；未实施 |
| [conversation-surface.md](./conversation-surface.md) | Workspace 对话区底色与气泡：对话区用纸面（白），用户气泡中性填充 `action.hover`、无边框，回复无气泡，卡片保留细边；备选（加边气泡、维持灰底）未采用 | 已定并实现 |
| [projects-main-layout.md](./projects-main-layout.md) | 项目页布局：面板第一个 Tab“等你处理”（协调者决定和线程请求放在一起）；页头的低频操作收进 `⋯`，绑定的聊天改成只有图标的胶囊；其余整理提案被否决 | 已定并实现 |
| [projects-threads-tab.md](./projects-threads-tab.md) | “线程” Tab 有两种视图：`线程 | Issue 与 PR`，Issue 与 PR 不再单独占一个 Tab；已结束的折叠成组；协调者自己的 PR 也列出来 | 已定并实现 |
| [mobile-ui.md](./mobile-ui.md) | Mobile UI（TEP-2558）：底栏、网关切页、更多与配置页；`mobile-prototype/` 为原型 | 手机壳与配置页已实施，需手动开启；其余见 Rollout |
| [ui-flow-analysis.md](./ui-flow-analysis.md) | UI 动线分析 — 发现、人工打标反馈与实现结论 | 历史走查；非当前入口表 |
| [refactor-frontend-2026-09.md](./refactor-frontend-2026-09.md) | Frontend Refactor 2026-09 — Plan & Survey Reports (merged) | 已完成的历史审计与交付记录 |
| [icon-hierarchy.md](./icon-hierarchy.md) | Icon Hierarchy | 设计说明；局部实施状态见正文 |
| [custom-select.md](./custom-select.md) | 选择项的「自定义…」约定（SelectWithCustom） | 现行契约；已落地场景见正文 |
| [i18n.md](./i18n.md) | 前端 i18n 文案按功能大类分文件 | 现行契约 |
| [theme.md](./theme.md) | Theme system notes | 设计说明；局部实施状态见正文 |
| [visual-system.md](./visual-system.md) | 视觉规范与整体升级 — 审计、目标规范、分步计划 | 第一轮已合并；第二轮进行中 |
| [spacing-tokens.md](./spacing-tokens.md) | 间距 token — 4px 阶梯、语义别名、`space` 守卫 | 已实现 |
| [gui-host-bridge.md](./gui-host-bridge.md) | Host bridge: one frontend for the browser tab and the desktop window | 设计说明；局部实施状态见正文 |
| [gui-packaging.md](./gui-packaging.md) | Desktop GUI packaging | 设计说明；局部实施状态见正文 |
| [macos-signing.md](./macos-signing.md) | macOS Developer ID 签名与公证：模式、Apple 要求、要配的 secrets 与获取步骤 | 现行；脚本 `build/darwin/sign.sh` |
| [host-binding.md](./host-binding.md) | Host Binding: Design and Decision | 设计说明；局部实施状态见正文 |
| [runtime-port-file.md](./runtime-port-file.md) | Runtime Port File | 设计说明；局部实施状态见正文 |
| [cli-entry-semantics.md](./cli-entry-semantics.md) | CLI entry semantics: npx vs installed CLI, daemon default | 设计说明；局部实施状态见正文 |
| [npm.md](./npm.md) | npm distribution | 设计说明；局部实施状态见正文 |
| [ci.md](./ci.md) | CI：哪些 workflow 何时跑、为什么、改的规则；附新增 npm 包的发布流程 | 现行；唯一的 CI 文档 |
| [licenses.md](./licenses.md) | Go 依赖许可证门禁、allowlist 与第三方 notices 的生成和分发 | 现行；门禁在 `verify-ci.yml` |
| [shortcut.md](./shortcut.md) | Desktop Shortcut: Design and Decisions | 设计说明；局部实施状态见正文 |
| [tui.md](./tui.md) | Federated TUI: Design and Decisions | 设计说明；局部实施状态见正文 |

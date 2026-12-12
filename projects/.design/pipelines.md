# 流水线（Pipeline）：预定义的多步 AI 协作，怎样在 Projects 里稳定地跑

> 状态：**DRAFT，讨论稿**（2026-12-06），没有实现，也没有定案。第 10 节是要用户回答的问题；每轮讨论后更新本文，定下的写进第 11 节。
> 用户的问题（转述）：Projects 现在擅长把工作分派给线程。但有些工作是一条数据流水线，协作流程是事先定好的，例如“建任务 → 审 → 执行 → 分析结果 → 修改”，每一步都可能产生改动，也可能退回前一步。这样的流程怎么在 Projects 里生效、怎么稳定可靠地跑？
>
> 相关：[projects.md](projects.md)（总体）、[worker-loop.md](worker-loop.md)（共用回合循环与输入账本）、[thread-lifecycle.md](thread-lifecycle.md)（线程状态机）、[coordinator-session.md](coordinator-session.md)、[thread-events.md](thread-events.md)、[project-schedules.md](project-schedules.md)、[thread-coordinator-channel.md](thread-coordinator-channel.md)、[proposal-cards.md](proposal-cards.md)、[decision-card-source.md](decision-card-source.md)、[library-tree.md](library-tree.md)、`../../.design/ux-principles.md`。

## 0 结论先行（第 3 轮修订，待讨论）

第 3 轮用户澄清（m:b2a36052）：说的 workflow 就是 Claude Code 自带的 Workflow；要决定的是**复用它**还是**自己定义一种**。比较见 §R3，建议：

- **先复用 Claude Code 的 Workflow**：线程运行一个保存在仓库 `.claude/workflows/` 里的脚本，关节是带 schema 的 `agent()`。Projects 只补薄的一层（允许 `Workflow`、显示每个 agent 的进度、按人工闸门把流程切成几段、重启后的“续跑”按钮）。
- 实测（Claude Code 2.1.259，`-p`，经自定义网关）：Workflow 能用，schema 关节能用，`kill -9` 后 `--resume` 再 `resumeFromRunId` 能跳过已完成的 agent。文档明确：**运行中不能等人输入**，续跑**只在同一个会话里**，而且要模型自己发起。
- 预期会断在：流程中间的人工批准、有副作用的长步骤被重跑、状态不在 Projects 的库里。用户的真实流程如果撞上这些，再加**混合方案**：Projects 管阶段和闸门（§R2 的驱动器，只做线性），阶段内部仍用 Workflow。
- 第一步不写 Projects 代码：用户的一个真实流程写成 workflow 脚本，在 Projects 线程里跑一次，记录断在哪（§R3.5）。

<details><summary>第 2 轮的结论（保留作记录）</summary>

第 2 轮用户的看法（m:13fbcb54）：这就是一种 workflow；能不能**让一个线程去执行一个特定的 workflow，每个关节用一个模型来判定**？

修订后的建议：**采用用户的形状作为第一版**，只补一条：**workflow 的状态和“下一步发什么”由 Projects 里的一小段确定的代码（驱动器）掌握，不放在模型的上下文里**。模型做每一步的活、在每个关节给出判定，但判定只能从定义列出的出口里选，由驱动器执行。具体见下面的 §R2。

- 用户看到的就是**一个线程**（一张卡、一个 Overview 行），它的面板上多一条“第几步 / 第几轮”。不新增“运行”这个名词。
- 原来的“引擎驱动多个线程、每步一个线程”（方案 C）降为第二版：只在需要**独立审阅**或**并行扇出**时，由这个 workflow 线程开**子线程**。
- 下面 §1–§9 是第 1 轮的分析，仍然有效（积木、缺口、可靠性要点）；其中 §0 原结论和 §8 的计划被 §R2 取代。

<details><summary>第 1 轮的结论（保留作记录）</summary>

- 建议走 **混合方案（§4 方案 C）**：流程的**骨架是确定的**（步骤、顺序、循环上限、并行、闸门都写在一份声明式定义里，由 Projects 里的一个小引擎推进，状态存库）；**每一步的活由普通线程干**（沿用 Worker 循环、worktree、审批、汇报）；**LLM 的判断只出现在声明好的分支点**（审阅步骤给出枚举的结论 `accept / revise / reject`），它只能在定义列出的出口里选，不能自己发明下一步。
- 协调者不再是流水线的“驱动者”，而是**作者和解说员**：帮用户把一段口述写成定义、启动运行、在运行完成 / 失败 / 需要用户时发一句话。每一步的汇报交给引擎，不再逐条唤醒协调者。
- 第一版（§8）只做：线性步骤 + 一个“改到通过为止”的循环（有轮数上限）+ 人工 / AI 两种闸门 + 结构化的步骤结果 + 运行视图 + 重启后续跑。并行扇出 / 扇入、预算、自动重试、命令检查放第二版——**除非用户的第一个真实例子就是批量的（Q2、Q5）**。
- 在写任何代码之前，先用用户的一个真实流程按“剧本”方式（方案 A）手动跑一次，记下哪里断（§8 P0）。

</details>

</details>

## R3 复用 Claude Code 的 Workflow，还是自己定义一种（第 3 轮）

用户澄清（m:b2a36052）：说的 workflow 就是 **Claude Code 自带的 Workflow**（`Workflow` 工具跑一段 JS 脚本，用 `agent()` / `parallel()` / `pipeline()` / `phase()` 编排子 agent，可保存到 `.claude/workflows/`、`/workflows` 看进度、`resumeFromRunId` 续跑）。核心问题：复用它，还是在 Projects 里自己定义流水线格式和引擎。本节的方案 A / B / C 是这一轮的三个选项，和 §4 里第 1 轮的方案字母无关。

### R3.1 Claude Code Workflow 的事实

来源：官方文档 <https://code.claude.com/docs/en/workflows>（2026-12-06 读）；本机实测 = Claude Code **2.1.259**，隔离 HOME，`claude -p --output-format stream-json`，`ANTHROPIC_BASE_URL` 指向本地脚本化的假 Anthropic 服务（和我们线程走 Tingly Box 网关的方式相同），`bypassPermissions`。

| 问题 | 事实 | 依据 |
|---|---|---|
| 脚本 API | `agent(prompt, {schema, model, effort, isolation:'worktree', agentType, label, phase})`；`parallel()` 是屏障，`pipeline()` 逐项流水；`phase()`、`log()`、`args`、`budget`、`workflow()`（嵌套一层）。脚本里不能读写文件、不能跑命令、不能 `import`；`Date.now()` / `Math.random()` 会抛错（为了能重放） | 文档 |
| 关节怎么判定 | `agent()` 带 `schema` 时，子 agent 被迫调用 `StructuredOutput` 工具，`agent()` 返回校验过的对象；不合 schema 会重试（默认 5 次）后失败 | 文档；**实测**：子 agent 的请求里出现 `StructuredOutput`，返回 `{"verdict":"revise"}` |
| 在 `-p` / 自定义网关下能不能用 | 能。`Workflow` 在工具列表里，模型直接调用即可；`ultracode` 关键词在 `-p` 里**不**触发，但模型调用工具不受影响。文档说只受权限规则约束（`-p` 不弹确认），需要 `Workflow` 的 allow 规则、auto 模式、bypass、hook，或宿主的 `--permission-prompt-tool`（即 Projects 的审批卡） | **实测**（2.1.259 + 假网关）；文档 |
| 运行方式 | 后台运行，工具立即返回 `Workflow launched in background. Task ID … Script file …`。stream-json 发出 `task_started`（`task_type: local_workflow`）、`task_progress`（带 `workflow_progress`：每个 agent 的 label、状态、模型、token、`resultPreview`）、`task_updated`、`task_notification`；完成后 CLI 自己开一轮把结果交给主模型 | **实测** |
| 续跑 | 结果按运行记在会话目录（`~/.claude/projects/<cwd>/<session>/subagents/workflows/wf_…/journal.jsonl`）。**只能在同一个会话里**续：进程退出后，`--resume` 这个会话，CLI 会注入一条通知“上次的 workflow 没有完成记录，用 `Workflow({scriptPath, resumeFromRunId})` 续跑”，**要模型自己去调用**；新会话里没有可续的运行 | 文档；**实测**：第 2 个 agent 进行中 `kill -9`，`--resume` 后用 `resumeFromRunId` 重启，第 1 个 agent 直接返回缓存（假服务没收到它的请求），只有第 2 个重跑 |
| 续跑的坑 | 失败的 agent 之后的所有 agent 都会重跑，哪怕已完成；2.1.305 以前，`parallel()` / `pipeline()` 的脚本续跑时会重跑已完成的 agent（社区报告过一次 40 个 Opus agent、2.31 亿 token 的重跑，[#95076](https://github.com/anthropics/claude-code/issues/95076)、[#74599](https://github.com/anthropics/claude-code/issues/74599)）。进行中的 agent 总是从头再来；卡住的 agent 自动重启最多 5 次，**已改的文件不回滚** | 文档；GitHub issue。我们本机是 2.1.259，属于有坑的版本 |
| 人工闸门 | **不支持运行中等人输入**。文档原话的意思：运行只会因 agent 的权限确认和用量上限暂停；需要阶段之间签字，就把每个阶段做成单独的 workflow | 文档 |
| 规模与成本护栏 | 并发 16（可调 1–256）、每次运行最多 1000 个 `agent()`、单次 `parallel/pipeline` 最多 4096 项；超过 25 个 agent 或预计 150 万 token 时显示“Large workflow”警告（只是提示）；`budget` 只在用户给了“+500k”这类目标时是硬上限 | 文档 |
| 可见性 | `/workflows` 是交互界面，`-p` 里没有；我们能拿到的是上面的 stream-json 事件和会话目录里的 journal / 每个 agent 的记录 | 实测 + 文档 |
| 开关与可用性 | 研究预览；付费计划、Anthropic API、Bedrock / Vertex / Foundry 可用；`disableWorkflows` / `CLAUDE_CODE_DISABLE_WORKFLOWS=1` 可关。经 Tingly Box 网关、换别的模型时以后是否仍可用 **UNVERIFIED**（本次实测用的模型名是 `claude-sonnet-4-6`） | 文档；实测一次 |
| Projects 今天看到什么 | agentboot 已把 `task_*` 事件转成线程的后台任务（`agentboot/engine/convert.go`），所以 workflow 会显示成**一个**后台任务；`workflow_progress`（每个 agent 的进度）没有解析，丢掉了 | 代码 grep |
| workflow 里的子 agent 的审批 | 子 agent 用会话的权限规则；它们的审批请求会不会走 Projects 的 `--permission-prompt-tool` 变成线程里的审批卡 **UNVERIFIED** | — |

### R3.2 方案 A：复用——线程跑一个 Claude Code workflow 脚本

形状：流程写成 `.claude/workflows/<name>.js`（在仓库里，随 git 版本化），每个关节是一个带 schema 的 `agent()`，循环是 `while (round < 3)`，扇出是 `pipeline()`。一个 Projects 线程收到“运行 `<name>`，参数 …”，它的模型调用 `Workflow`。

```js
export const meta = {name: 'task-pipeline', description: 'create → review → execute → analyse → revise'}
const VERDICT = {type: 'object', required: ['verdict', 'reason'],
  properties: {verdict: {enum: ['accept', 'revise', 'reject']}, reason: {type: 'string'}, issues: {type: 'array', items: {type: 'string'}}}}
let review = null
for (let round = 1; round <= 3; round++) {
  phase('Create')
  await agent(`按需求建任务包：${args.brief}。审阅意见：${review ? review.issues.join('; ') : '无'}`, {label: `create r${round}`})
  phase('Review')
  review = await agent('独立审阅任务包，按清单检查……', {schema: VERDICT, label: `review r${round}`})   // 关节
  if (review.verdict !== 'revise') break
}
if (review.verdict !== 'accept') return {status: 'needs_user', review}   // 人工闸门 = workflow 在这里结束
return {status: 'ready_to_execute', review}
// 执行、分析是第二个 workflow（execute-analyse.js）：用户批准后线程再启动它
```

Projects 要补的（都是薄的一层）：

| 补什么 | 怎么做 |
|---|---|
| 存放与版本 | 直接用仓库的 `.claude/workflows/`（团队共享，git 就是版本）；没有仓库的项目放在项目目录里，加进线程的 `additionalDirectories` |
| 启动 | 协调者 / 用户开一个线程，任务写“用 Workflow 运行 `<name>`，args …”；线程设置里加 `Workflow` 的 allow 规则（或交给 Projects 的审批卡确认一次） |
| 进度 | agentboot 解析 `workflow_progress`，线程卡和后台任务面板显示阶段和每个 agent 的状态 / 结论 / token |
| 人工闸门 | 把流程**按闸门切成几个 workflow**；一个 workflow 返回 `needs_user` 时，线程以 `NEEDS_INPUT:` 结束（或发决策卡），用户回答后线程启动下一个 |
| 崩溃 / 重启 | Projects 重启后线程按现有规则进入 waiting；横幅多一个“续跑 workflow”按钮，点了才发一条固定消息让模型用 `resumeFromRunId` 续跑（不自动续：进行中的 agent 会重做，可能重复副作用） |

够用的地方：**一段没有人参与、步骤短、可以重做的流程**（审阅、分析、多角度评估、对很多项做同一件事）。Workflow 在这里比我们自己写的任何东西都强：并行、结构化输出、缓存续跑、prompt cache 共享，全是现成的，而且这正是用户说的“一个线程跑一个 workflow，关节由模型判定”。

不够的地方：
1. **人工闸门只能切在 workflow 之间**，切开之后，“批准后启动下一段”又回到线程模型自己去做——这一跳不是确定的。
2. **状态在 Claude Code 的会话目录里**，不在 Projects 的库里：`/clear` 换会话、换 profile 重建会话、清理 `CLAUDE_CONFIG_DIR`，都会丢掉可续的运行；Projects 也查不到“跑到哪一步”，只能解析事件。
3. **续跑要模型配合**，而且有已知的重跑坑（需要 ≥ 2.1.305；失败的 agent 后面全部重跑）。对“执行实验、推分支、开 PR”这种有副作用、跑很久的步骤，重跑很贵或者有害。
4. **子 agent 不是线程**：没有自己的分支、Review、合并、审批身份、IM 卡片；全部占一个线程的并发名额，绕过项目的 `max_running_threads`（workflow 自己有 16 的上限）。`isolation: 'worktree'` 的分支和 Projects 的 worktree / Review 没有关联。
5. **研究预览**：行为在版本之间会变（上面的续跑修复就是例子），在网关和非 Anthropic 模型上能不能用没有保证。

### R3.3 方案 B：自己定义（第 1、2 轮的 YAML + 驱动器）

形状见下面的 §R2：定义存项目里，驱动器在每轮 settle 后推进，状态在 `threads.workflow` 列，每一步是线程的一轮，关节是 `submit_result` 的枚举值。

得到的：状态在我们自己的库里，任何重启、换会话、升级 CLI 都不丢；人工闸门可以在流程**中间**（决策卡 → waiting on you → 回答后驱动器继续），IM 里一样能答；每一步（第二版起每个子线程）都有分支、Review、合并、审批卡、Overview 行；不依赖研究预览功能，以后换非 Claude 的 agent 也能跑。

代价：要自己写定义格式、校验、驱动器、`submit_result`、面板；并行扇出、结构化输出重试、缓存续跑这些 Workflow 已经有的，都要重写一遍（第二版）。粗估 P1 是一个中等子系统（一列、一个驱动器、一个工具、面板一行，加测试），扇出再一个。

### R3.4 方案 C：混合——阶段之间我们管，阶段之内用 Workflow

两者的长处正好不重叠：

| | 擅长 | 不擅长 |
|---|---|---|
| Claude Code Workflow | 一个阶段**之内**：很多短 agent 并行、对抗式审阅、结构化结论、无人参与 | 人工闸门、长时间有副作用的步骤、跨会话的持久状态、和 Projects 的分支 / Review / IM 对接 |
| Projects | 阶段**之间**：持久状态、人工闸门、线程 = 分支 = Review、可见性、IM | 一个阶段内部的大规模并行编排 |

所以边界划在**人工闸门**和**会改代码 / 跑很久的步骤**上：Projects 只管“第几阶段、等谁批准、哪个线程在干”，每个阶段是一个线程的一轮，这一轮里线程可以跑一个 workflow 脚本（例如 review 阶段跑 3 个独立审阅者投票，analyse 阶段对 N 个结果并行分析）。这时 Projects 这一层可以很薄：§R2 的驱动器只需要线性阶段 + 闸门 + 轮数上限，不需要自己做扇出。

这是有意义的组合，但不是第一步该建的东西：先要知道单靠 A 会在哪里断。

### R3.5 建议

1. **先复用（A），不先造引擎。** 用户要的形状正是 Workflow 的形状；它在 `-p`、经网关的线程里实测能跑，结构化关节和断点续跑都现成。我们只补最薄的一层：允许 `Workflow`、解析 `workflow_progress` 显示进度、按闸门切 workflow、重启后给一个“续跑”按钮。
2. **预期会断在三处**：流程中间的人工批准、有副作用的长步骤被重跑、状态不在我们库里（换会话就丢）。如果实验证明这三处在用户的真实流程里确实发生，再加 **C**：Projects 管阶段和闸门（§R2 的驱动器，只做线性 + 闸门），阶段内部继续用 Workflow。
3. **不做纯 B**（自己从头定义一套连并行都包的引擎），除非实验显示 Workflow 在我们的网关 / 模型上不可用或不稳定。

**最小的第一个实验（不改 Projects 代码）：**
1. 用户给一个真实流程；把它写成 1–2 个 `.claude/workflows/*.js`（在人工批准处切开）。
2. 本机先把 Claude Code 升到 ≥ 2.1.305（续跑修复），在一个 Projects 线程里（真实网关、真实模型）让线程运行它。
3. 记录：线程的权限模式下 `Workflow` 是否要审批、子 agent 的审批到哪去了；Projects 界面能看到什么；关节的判定稳不稳；在中途重启 Projects，能否按“续跑”恢复、哪些 agent 重跑了、花了多少 token；跑完的产物和分支在哪里。
4. 结果写回本文，再决定是只做 A 的薄层，还是加 C。

## R2 方案 B / C 里 Projects 这一层的具体形状（第 2 轮）

> 第 3 轮起，这一节是方案 B 的完整形状，也是方案 C 里“阶段之间”那一层的形状（C 只需要其中的线性阶段、闸门和轮数上限）。

### R2.1 三种实现，状态放在哪里

用户的形状可以有三种做法，区别只在**谁记得“现在在第几步”**：

| | U1 纯提示词：线程按写好的流程自己走 | U2 线程里跑脚本（Claude Code 的 Workflow 脚本 / 自写脚本，每步是一个子 agent） | **U3 workflow 线程 + Projects 驱动器（建议）** |
|---|---|---|---|
| workflow 状态在哪 | 模型的上下文 | 线程进程里那个脚本的内存（及该会话的结果缓存） | **库里**（线程行上一列）+ 产物文件 |
| 关节谁调模型 | 同一个模型自己判断自己 | 脚本调一个子 agent 判断 | 驱动器在关节上发一个**判定回合**，判定只能交枚举值 |
| 一步做完怎么知道 | 模型自己说 | 子 agent 返回 | 线程调 `submit_result`，且这一轮结束 |
| 崩溃 / 重启 | 会话可 `--resume`，但“在第几步”要模型从记录里重读，压缩后可能读错 | CLI 进程退出时运行停止；同一会话 `--resume` 后可用 `resumeFromRunId` 续跑（第 3 轮已实测，见 §R3.1） | 状态在库；在途那一步按 Worker 循环规则变成“中断”，用户点重试 / 跳过，其余步骤不重跑 |
| 长循环的上下文 | 一直变长、被压缩，越到后面越容易忘规则 | 每个子 agent 是新上下文，没问题 | 驱动器可以在每轮开始时换新会话，状态从库和文件带过去 |
| 并行 | 子 agent，全挤在一个 worktree | 脚本里 `parallel()`，同上 | 第二版：开子线程，各自 worktree，受并发上限 |
| 人工闸门 | 线程以 `NEEDS_INPUT` 停下，靠模型记得要停 | 脚本里很难停下来问人 | 驱动器发一张卡，线程进入 waiting on you，回答后驱动器继续 |
| 进度可见 | 只能读对话 | 只能读子 agent 记录 | 线程卡和面板上的“步骤 / 轮次”，来自库 |
| 审计 | 对话记录 | 对话记录 | 每次推进一条事件：哪一步、什么结论、谁批的 |
| 成本 | 零代码 | 零代码（如果 Workflow 在线程里可用） | 一个驱动器 + 一个工具 + 一列 + 面板一行 |

**哪里够用**：U1 对短的、线性的、人在旁边看着的流程完全够，今天就能用，就是 §8 的 P0。U2 适合“一次性并行读很多东西再汇总”的只读分析。**哪里会断**：几轮修改之后（上下文与压缩）、中途崩溃（状态在模型脑子里）、要人批准的地方、要独立审阅的地方（同一个模型审自己的作品）、事后追查“为什么走了这条路”。U3 只补这些缺口，形状仍是用户说的“一个线程跑一个 workflow”。

### R2.2 定义（示意）

```yaml
# 存在项目里（.tingly/workflows/task-pipeline.yaml 或项目设置，见 Q7）
name: task-pipeline
inputs: {brief: string}
steps:
  create:
    prompt: "按需求建任务包：{{inputs.brief}}。{{if last.review}}审阅意见：{{last.review.issues}}{{end}}"
    result: {files: [string]}
    next: review
  review:
    session: fresh            # 独立审阅：不看 create 的过程，只看产物
    prompt: "审阅 {{steps.create.files}}，按清单检查……"
    result: {verdict: [accept, revise, reject], issues: [string]}
    next:                     # 关节：模型从这三个里选一个，驱动器照着走
      accept: execute
      revise: {to: create, max_rounds: 3, then: ask_user}
      reject: stop
  execute:
    gate: user                # 先问用户
    prompt: "执行任务包，结果写到 {{dir}}"
    next: analyse
  analyse:
    prompt: "分析 {{dir}} 下的结果"
    result: {verdict: [done, revise], suggestions: [string]}
    next: {done: finish, revise: {to: create, max_rounds: 2, then: ask_user}}
```

### R2.3 存储

不建新表（按“短列表用 JSON 列”的惯例）：`threads` 加一列 `workflow`（JSON），整条流程的状态都在里面，由一个事务方法 `AdvanceWorkflow(threadID, expectedRev, next)` 写（`rev` 不对就失败，防止同一个事件推进两次）：

```json
{ "def": "task-pipeline", "def_hash": "9f3a…",          // 启动时钉住的定义（整份快照存在库里）
  "rev": 7, "status": "running",                       // running | waiting | failed | done | stopped
  "step": "review", "rounds": {"create": 2},
  "pending": {"kind": "step", "input_event": "evt_…"}, // 正在等哪一条输入的结果
  "results": {"create": {"files": ["…"]}, "review": {"verdict": "revise", "issues": ["…"]}},
  "history": [{"rev": 6, "step": "review", "verdict": "revise", "at": "…"}] }
```

每次推进另记一条线程事件 `workflow`（审计、渲染、IM 都读它）。产物放 `library/outputs/<thread-slug>/<step>/r<round>/`。

### R2.4 驱动器（伪代码）

```go
// 在线程一轮 settle 之后、卡片被回答之后、用户点 Retry/Skip 之后、启动恢复时调用。
func (d *Driver) Advance(threadID string) {
    w := store.Workflow(threadID)
    if w == nil || w.Status != "running" || !turnEndedFor(w.Pending) { return }

    res := w.SubmittedResult()                  // 来自 submit_result，已按 schema 校验
    if res == nil {                             // 这一轮结束却没交
        if !w.Nudged { send(threadID, "这一步要用 submit_result 交结果"); save(w.nudged()); return }
        save(w.fail("step ended without a result")); return   // 线程 → failed，用户 Retry
    }
    next := w.Def.Route(w.Step, res.Verdict)    // 只查表，不调模型
    switch {
    case next.Loop && w.Rounds[next.To] >= next.Max: save(w.askUser(next.Then)); return
    case next.Gate == "user":                    save(w.askUser(next)); return      // 发卡 → waiting
    case next.To == "finish" || next.To == "stop": save(w.end(next)); notifyCoordinator(w); return
    }
    ev := renderPrompt(w.Def.Steps[next.To], w.Results, w.Inputs)
    tx(func() {                                  // 推进和下发在一个事务里
        AdvanceWorkflow(threadID, w.Rev, w.moveTo(next, ev.ID))
        AddWorkerInput(threadID, ev)             // 进现有的输入账本，由 Worker 循环送达
    })
    if next.Session == "fresh" { rotateSession(threadID) }   // 新上下文，状态在库里
}
```

关键：**模型从不决定下一条提示词是什么，驱动器也从不自己判断工作的好坏。**

### R2.5 一个“由模型判定的关节”长什么样

判定就是这一步的结果里的那个枚举字段。线程看到的工具（只在 workflow 线程里出现）：

```json
{"name": "submit_result",
 "input_schema": {"type": "object", "additionalProperties": false,
   "required": ["verdict", "reason"],
   "properties": {"verdict": {"enum": ["accept", "revise", "reject"]},
                  "reason":  {"type": "string", "maxLength": 2000},
                  "issues":  {"type": "array", "items": {"type": "string"}}}}}
```

- 输入：这一步的提示词（含要检查的清单、上一步的产物路径），`session: fresh` 时不带前面的过程。
- 允许的输出：只有 schema 里的值；别的值工具直接拒绝并说明，模型改了再交。
- 怎么保证照着走：路由表在驱动器里；模型没有“跳到某步”“开新线程”的工具。想做定义外的事只能 `NEEDS_INPUT` 或 `notify_coordinator`，由用户决定。
- 需要更强的独立性时（第二版）：判定由一个**子线程**做，只给它产物和标准，不给创作过程。

### R2.6 接到哪里

```
用户 / 协调者 start_workflow(def, inputs) ─▶ Threads.Start（普通线程，带 workflow 列）
                                                  │ 第一步的提示词作为 task
Worker 循环（不改）：enqueue → begin → turnEnded → settle ──▶ Driver.Advance
       ▲                                                          │
       └──────── AddWorkerInput(下一步提示词) ◀──────────────────┘
决策卡回答 / Retry / Skip / 启动恢复 ─────────────────────────▶ Driver.Advance
Driver ─▶ 协调者：只在 finish / stop / 需要用户 时一条 relay（不是每步）
```

- Worker 循环、线程状态机都不改：驱动器只做“读 settle 结果 → 往账本放下一条输入”。
- 线程状态照旧：一步在跑 = working；等卡片或 `NEEDS_INPUT` = waiting；一步失败 = failed；流程走完 = 歇着（有提交就是 ready）。
- 崩溃：在途那一步的输入是 uncertain，线程 waiting（“第 3 步 review 被中断：重试 / 跳过”）；已完成步骤的结果在库里，不重跑。
- 协调者多两个工具：`start_workflow`、`get_workflow`（只读）。线程汇报按现在的规则：流程没走完时，settle 的汇报不唤醒协调者。

### R2.7 界面

```
Overview                                  线程面板（输入框上方的信息面板多一行）
┌───────────────────────────────────┐     ┌──────────────────────────────────────────┐
│ ● Build task pack for X            │     │ ⛓ task-pipeline   ③ review · 第 2/3 轮    │
│   task-pipeline · review · 2/3     │     │  ✓ create  ✓ review(revise)  ✓ create    │
│ ◐ Waiting on you                   │     │  ● review  ○ execute(需你批准)  ○ analyse │
│   Run experiments · 等你批准执行    │     │  [停止本步] [重试本步] [跳过本步]          │
└───────────────────────────────────┘     └──────────────────────────────────────────┘
对话记录里每次推进一行淡色系统行：“review → revise（理由…），回到 create，第 2 轮”
等你批准：线程里一张卡（执行 / 不执行），IM 里同样一条文字卡
```

### R2.8 计划（第 2 轮；第 3 轮起由 §R3.5 的实验先行）

| 阶段 | 内容 |
|---|---|
| P0（零代码） | U1：把一个真实流程写成线程的任务说明，跑一次，记录断在哪 |
| P1 | U3：`workflow` 列、驱动器、`submit_result`、关节路由与轮数上限、用户闸门（线程内的卡）、`session: fresh`、面板一行、重启恢复、`start_workflow` |
| P2 | 子线程：独立审阅者、并行扇出 / 扇入（`threads` 需要一个指向 workflow 线程的父引用；今天的 `ParentID` 指主线程）、预算、工作时间超时 |
| P3 | 协调者从口述生成定义、定时 / 事件触发 |

## 1 今天的 Projects：可以复用的积木

| 积木 | 今天是什么 | 对流水线的用处 |
|---|---|---|
| 线程 | 一段 Claude Code 会话 + 自己的 worktree 分支；`start_thread`（title、task、base、branch）；状态机 working / waiting / failed / ready / idle / resolved | **一个步骤的执行者**。审批、`NEEDS_INPUT`、自动回答、Stop、Retry、Reopen 全部现成 |
| Worker 循环 + 输入账本 | 线程、协调者、文件夹会话共用一个回合循环；`worker_inputs` 持久账本（pending / running / done / uncertain）；崩溃后结果未知的输入**绝不静默重放** | 步骤的“下发一条消息”天然是持久、可恢复的；引擎不需要自己再写队列 |
| 汇报 | 一轮结束 → `settle` → `report` 事件 → 协调者的一条 relay 输入 | 步骤完成的信号来源（但只是自由文本，见 §2） |
| `notify_coordinator` | 线程在轮中给协调者递信息（relay，不是批准） | 步骤中途“发现另一件事” |
| 决策卡 `request_decision` | 2–4 个选项、推荐项、可自动回答（`coordinator_auto_answer`）、回答带来源（哪张卡、哪个线程），点选是真正的用户批准 | **人工闸门** 的现成 UI，网页和 IM 都有 |
| 提议卡 `propose_threads` | 用户一点即启动 | “要不要开始这次运行”的确认 |
| 定时 `schedules` | cron + prompt，到点发给协调者；`running_at` 租约、错过只补一次 | 定时触发一次运行；租约 / 条件 `UPDATE` 的写法可照搬给引擎 |
| Library | `library/outputs/<thread-slug>/`、上传文件、目录树、预览、zip、`send_file` / `read_shared_file` | 步骤之间传文件的地方 |
| Memory / Instructions | 项目级长期事实与规则，注入每个线程 | 流水线的“剧本”可以先放这里（方案 A） |
| 事件流转（thread-events） | PR 合并 / 关闭 / 冲突送到能做决定的人 | 将来 CI 结果可以做“自动检查”闸门 |
| 并发上限 | 每项目 `max_running_threads` 限流器，排队先到先得 | 扇出时天然限流 |
| 卡住检测 | 一轮 20 分钟无事件 → `stalled` relay | 步骤超时的雏形 |
| 可信批准 `cite` | 只有系统原样转引的用户原话能批准不可逆动作 | 闸门批准的信任模型 |
| Harness | 脚本化的协调者 `Brain` + 线程 `Actor`，真实存储与事件流 | 引擎可以完全用脚本替身做确定性测试 |

## 2 今天的模型在流水线上的缺口

1. **没有固定顺序。** 下一步由协调者（LLM）每一轮现想。剧本写在指令里也只是建议：上下文窗口（最近 40 条）滚出去、压缩、并发的其他汇报，都会让它漏步、跳步、提前结束或多跑一轮。
2. **“步骤完成”没有契约。** 今天的信号是“一轮结束 + 一段自由文本汇报 + 可能的 `NEEDS_INPUT` 行”。一轮结束不等于这一步做完（后台任务、半途停下）；审阅的结论（通过还是退回）只能从散文里猜。
3. **没有步骤的输入 / 输出与产物。** 线程产出写到 `outputs/<thread-slug>/`，下一步靠协调者在消息里转述路径；没有“上一步产出了哪几个文件、哪个分支、哪个结论”的记录。
4. **没有“运行”这个实体。** 一次流程开的五六个线程在 Overview 里和其他线程混在一起，没有分组、没有“第几步 / 第几轮”。
5. **循环没有边界。** “改到通过为止”需要轮数计数和上限，今天只能靠 LLM 记得。
6. **扇入很脆。** 开 N 个线程容易；“N 个都结束了再一起分析”要协调者一条条记住谁回来了。
7. **重试 / 恢复只在线程层。** 线程的 Retry 重发最后一条消息；没有“这一步第几次尝试”“重试几次后放弃”“跳过这一步”。线程状态机明确**不做超时**（等用户时等多久都行），工作时间的超时和预算也没有。
8. **进度不可见。** 用户想知道“这次运行到哪了、卡在哪、花了多少”，只能读对话。
9. **协调者噪声。** 每个步骤汇报都唤醒协调者，一次多步运行会让对话里全是中间进度，和 Projects 的“回来只看等你处理”背道而驰。

## 3 “流水线”在这里指什么

一份**定义**（Pipeline）描述流程；每次执行是一次**运行**（Run）；运行里每个步骤的每次执行是一个**步骤实例**（Step run）。名词和现有词汇不冲突：Thread 仍是干活的会话，Run 不叫 job / task / workflow（`task` 已是线程字段）。

| 概念 | 含义 | 例子 |
|---|---|---|
| 步骤 step | 一件交给一个线程的事，带提示词模板、角色、输入、期望的输出 | “根据需求建一个任务包” |
| 角色 role | 步骤的身份：提示词前缀、模型、权限模式、会话策略 | creator、reviewer、executor、analyst、reviser |
| 会话策略 | 新开线程（**独立视角**，审阅必须这样）还是续用某一步的线程（**保留上下文**，修改适合续用 creator） | `session: new` / `session: continue(create)` |
| 输入 / 输出 | 输入 = 运行参数 + 前面步骤的结构化结果和产物；输出 = 一个按 schema 校验的 JSON 结果 + 文件 + 分支 | `{verdict: "revise", issues: [...]}` |
| 产物 artifact | 文件（库里固定目录）、分支 / 提交、结构化结果 | `library/runs/<run>/<step>/r2/report.md` |
| 闸门 gate | 继续之前的检查。三种：**人工批准**（决策卡）、**自动检查**（命令 / CI 的退出码）、**AI 结论**（审阅步骤的枚举结论） | “执行前要我点头” |
| 分支 / 循环 | 按结论走不同出口；循环带**轮数上限**和超限出口 | `revise → 回到 create，最多 3 轮，超限 → 等用户` |
| 扇出 / 扇入 | 对一个列表的每一项并行跑同一段子流程，全部（或达到阈值）结束后汇总 | 执行 N 个任务，再一起分析 |
| 触发 | 用户（网页 / IM / 协调者代起）、定时、事件（以后） | 每晚跑一次 |

用户举的例子写成定义大概是这样（**示意**，语法未定，见 Q7）：

```yaml
name: task-pipeline
version: 3
inputs:
  brief: {type: string}
roles:
  creator:  {model: default}
  reviewer: {model: strong, permission: default}   # 只读审阅
steps:
  - id: create
    role: creator
    prompt: "按需求建任务包：{{inputs.brief}}。上一轮的审阅意见：{{steps.review.result.issues | default('无')}}"
    session: continue          # 修改轮续用同一个 creator 线程
    output: {schema: {files: [string]}}
  - id: review
    role: reviewer
    session: new               # 每轮都换新眼睛
    prompt: "审阅 {{steps.create.branch}} 上的任务包……"
    output: {schema: {verdict: {enum: [accept, revise, reject]}, issues: [string]}}
    route:
      accept: execute
      revise: {goto: create, max_rounds: 3, on_exceed: gate:human}
      reject: end:rejected
  - id: execute
    gate: human                # 执行前要用户点头（决策卡）
    role: executor
    prompt: "在 {{steps.create.branch}} 上执行，结果写到 {{artifacts.dir}}"
  - id: analyse
    role: analyst
    prompt: "分析 {{steps.execute.artifacts}}，给出结论和修改建议"
    output: {schema: {ok: boolean, suggestions: [string]}}
    route: {"ok == true": end:done, else: {goto: create, max_rounds: 2, on_exceed: gate:human}}
```

## 4 方案

### 方案 A：协调者驱动的剧本

流程写成一段剧本，放在项目指令、记忆或一个技能里；协调者照着做（开线程、读汇报、判断下一步）。

- 成本：几乎为零，今天就能试。可以配两个小工具让它更稳：线程的“结构化结果”工具（§5.2）、给线程打运行标签。
- 问题：不确定。§2 的 1、5、6、9 全都还在；崩溃 / 压缩后“现在在第几步”只能靠模型重读对话；无法给出可靠的进度视图；不可复现。
- 适合：流程还在摸索、一周跑一两次、每次都要人看着的情况；也是验证设计的最便宜办法。

### 方案 B：声明式定义 + 确定性引擎

定义（YAML / JSON）由 Projects 里的引擎推进：每个步骤 = 开或续用一个线程 + 一条模板化的消息；步骤完成看结构化结果；状态在库里；分支按结果字段的表达式走。

- 好处：顺序、轮数、扇入都是确定的；崩溃后从库里的状态续跑；进度视图是现成的数据；运行可复现（钉住定义版本）。
- 问题：每个分支条件都要能用表达式写出来，审阅“通过没有”这种判断最后还是要一个 AI 给出枚举结论——这其实就是方案 C。纯 B 对“分析结果后决定怎么改”这类开放判断不友好，定义容易越写越像编程语言。

### 方案 C（建议）：确定的骨架 + 只在声明的分支点用 LLM 判断

B 的引擎和数据模型，加上一条原则：**LLM 只在定义列出的出口里选**。

- 判断点就是一个普通步骤（通常是 reviewer / analyst 线程），它的输出 schema 里有一个枚举字段，路由按这个字段走。模型想“跳到别处”是做不到的：结果不在枚举里就校验失败，要求重交。
- 协调者的位置：
  - **作者**：用户口述流程，协调者写出定义草稿，以卡片给用户确认保存（和提议卡同一种交互）；
  - **启动者**：`start_run(pipeline, inputs)` 工具，用户在对话或 IM 里说一句就起；
  - **解说员**：引擎只在运行**结束、失败、需要用户**时给协调者一条输入（relay），协调者用一两句话告诉用户；步骤级的汇报不进协调者对话；
  - **异常顾问（以后）**：步骤失败超过重试时，协调者可以读运行状态、提议“跳过 / 重试 / 改提示词再试”，但执行这些动作仍是用户点卡片。
- 好处：保留 B 的可靠性，又不必把判断写成表达式；协调者上下文不再被中间步骤占满。
- 代价：要新增运行实体、引擎和一个运行视图；这是本文所有方案里最大的一块工程。

### 方案 D：借用现成的工作流形态

| 参照 | 可借的 | 不直接用的原因 |
|---|---|---|
| Claude Code 的 Workflow 脚本（`agent()` / `parallel()` / `pipeline()`，按 (prompt, opts) 缓存结果的续跑） | “确定的脚本 + 每个 agent 调用的结果被记住，重跑时直接返回”就是一种 durable execution；扇出扇入写起来最自然 | 流程是代码：要执行用户脚本（沙箱、权限），UI 无法从代码画出静态步骤图，改定义的版本管理难；用户要会写 JS |
| GitHub Actions 式 DAG | `needs:` 依赖、`if:` 条件、`matrix` 扇出、`concurrency`、步骤级重试 / 超时，用户熟悉的 YAML 心智 | 没有“退回前一步”的循环（Actions 是 DAG），我们需要有上限的环 |
| Temporal 式持久执行 | 事件溯源 + 确定性重放、活动级重试 / 超时 / 心跳、版本化（patching） | 外部服务太重，违背“本机单二进制”；我们的“活动”是长时间、有副作用、会问人的 LLM 会话，不能随便重放 |

建议：**语法学 Actions（YAML、`needs`、`matrix`、`if`），允许有上限的回边；持久化学 Temporal 的“状态迁移日志 + 只重放确定部分”**；不嵌入脚本语言。Workflow 脚本的“结果记忆”思路用在步骤结果上：已完成的步骤实例永不重跑，续跑只推进未完成的。

## 5 可靠性

### 5.1 状态与恢复

- **表**（引擎要跨运行查询“哪些步骤该推进”，且每次迁移都写运行时字段，和 `schedules` 同理，值得单独的表，不放 JSON 列）：
  - `pipelines`：项目内的定义，按内容存**不可变版本**（`pipeline_versions`），编辑生成新版本；
  - `runs`：project、pipeline 版本（钉住）、inputs、status、round 计数、预算用量、触发来源、时间；
  - `step_runs`：run、step id、item key（扇出时）、round、attempt、thread_id、status、输入快照、result JSON、产物、用量、时间、错误。
- **引擎是一个协调器（reconciler），不是一个长循环**：被事件唤醒（线程一轮 settle、决策卡回答、计时器、用户操作），读库里的运行状态，算出下一步该做什么，执行一次**有条件的迁移**（`UPDATE … WHERE status = 旧值`，和定时任务的租约一样），只有赢的那次真的下发。同一个事件到两次、两个进程同时醒来，都只推进一次。
- **下发一步 = 一个事务**：写 `step_runs`（running）+ 写线程的输入账本（`worker_inputs` pending）。之后由 Worker 循环送达；崩溃时账本按现有规则处理：
  - 没开跑的输入重启后照常跑（P6b 已保证）；
  - 跑到一半的输入是 **uncertain**，**不自动重放**，步骤显示“中断”，用户在运行视图里选重试 / 跳过 / 继续（与 Worker 循环 Q4 同一语义）。
- 重启时引擎对所有未结束的运行做一次全量对账：线程已 settle 但引擎没记下的结果补记；线程不存在 / 已关闭的步骤标失败。

### 5.2 步骤完成的契约

- 线程多一个只在“流水线步骤线程”里出现的工具 `submit_result`（ThreadOnly，按该步的 schema `Strict` 校验，失败返回原因让模型改）。结果写进 `step_runs.result`，同时存一份文件到产物目录。
- 步骤完成 = **已提交结果** 且 **这一轮已结束**（后台任务也结束）。一轮结束却没提交：引擎自动追问一次（“这一步要求用 `submit_result` 交结果”），仍没有 → 步骤 `failed`（原因写明）。
- 线程以 `NEEDS_INPUT` 结束或卡在审批：线程是 waiting，步骤是 **waiting on you**，运行也是；用户在线程里回答后线程继续，步骤照常完成。这条路完全复用线程状态机。
- 没有 schema 的步骤（纯执行）：一轮正常结束即完成，产物是分支和库目录。

### 5.3 重试、超时、预算

- **自动重试只用于“确定没发出去”的失败**：`NotSent`、启动失败、profile 不可用、建 worktree 失败。这些重放是安全的。
- 轮次出错（结果未知）：按步骤的 `retry: {max: N}` 处理，**默认 0**。会改外部状态的步骤（推送、开 PR、跑实验）重试前应在原线程续跑（它能看到自己做过什么），而不是新开线程从头来；纯读的步骤可以新开线程重试。
- **超时只计工作时间**：线程状态机规定等用户不超时，所以步骤超时 = working 的累计时长超过 `timeout`；超时后 Stop 当前轮，步骤 `failed`（可重试）。在此之前，现有的 20 分钟 `stalled` 提示照常。
- **预算**：每次运行一个 token 上限（以及可选的墙钟上限）。用量来自线程已有的用量记录，按 `thread_id` 汇总到运行上。到 80% 提醒一次，到 100% 不再下发新步骤，运行进入 waiting on you（继续 / 停止）。正在跑的那一轮不强停（半截的步骤比多花一点更糟）。

### 5.4 步骤级操作

运行视图上每个步骤实例：**Stop**（停当前轮，步骤 → 中断）、**Retry**（新 attempt）、**Skip**（标为跳过并手填或留空结果，路由按“跳过”出口或默认出口走）、**Open thread**。运行级：Pause（不再下发新步骤，正在跑的跑完）、Resume、Cancel（`StopAndClear` 所有步骤线程，不删分支和产物）。Cancel 和关闭线程一样：可撤销的部分保留（UX 原则 10）。

### 5.5 定义变更与在途运行

- 运行在启动时**钉住**定义版本（存版本 id，版本不可变）。编辑定义只影响之后的运行。
- 在途运行“迁移到新版本”是以后的事（Temporal 的 patching 很复杂）；第一版只给“用新版本从某一步重新开始”：新运行，把旧运行已完成步骤的结果和产物带过去。

### 5.6 可观测性

- 运行视图：步骤列表（或小图），每步状态、第几轮 / 第几次尝试、线程链接、结论、产物、耗时、token；当前在等谁。
- 事件：每次迁移写一条运行事件（谁、从什么到什么、为什么），就是审计记录，也是 harness 的断言对象。
- 测试：harness 已能脚本化线程（`Actor`）和协调者（`Brain`），引擎是纯状态机，可以对每条迁移和每种崩溃点做确定性测试（含 `kill -9` 的真实 CLI 跑法，见 worker-loop P6）。

## 6 产物与代码改动怎么在步骤间传

- **文件**：`library/runs/<run-slug>/<step>[/<item>]/r<round>/`（引擎建目录，写进步骤提示词；线程本来就能写 library）。下一步的模板引用 `{{steps.X.artifacts}}`。运行结束后整个运行目录可以 zip 下载（已有）。
- **结构化结果**：存库 + 存文件，模板里按字段引用。大结果只传路径。
- **代码**：步骤的分支是产物。下一步要在上一步的改动上继续时，新线程以上一步的分支为 base（`start_thread` 已支持 base / branch），或直接续用同一个线程（`session: continue`）。审阅步骤只读那个分支，不提交。合并仍是用户在 Review 里做，流水线不替用户合并（与“线程永远不自己合并”一致）；需要的话，“合并”是一个人工闸门之后由用户点的动作。
- **多项扇出时的分支**：每项一个线程 / 分支，扇入的 analyst 读所有分支和产物，不合并它们。

## 7 和现有界面的关系

| 位置 | 怎么呈现 |
|---|---|
| 项目对话 | 运行启动时出现一张**运行卡**（和线程卡并列）：名称、当前步骤、第几轮、状态；点开进运行视图。中间步骤不发言；结束 / 失败 / 需要用户时协调者发一句。 |
| Overview | 新增“运行”分组（或线程按运行折叠成一组）：Waiting on you 里列出等用户的闸门和步骤；运行里的线程带“运行名 · 步骤”标签，不再和临时线程混在一起。 |
| 线程详情 | 顶部信息面板多一行：“属于运行 X，第 3 步 review，第 2 轮”，可跳回运行视图。 |
| 决策卡 | 人工闸门就是决策卡，“关于”行写运行和步骤；回答走同一个 `choose`，是真正的用户批准。自动回答照旧可开（默认关）。 |
| IM | 运行卡和闸门卡以文字推送（与提议卡、决策卡同一条 relay）；用户回话即回答。 |
| 设置 | 新标签页 **Pipelines**：定义列表、版本、编辑器（YAML + 校验）、“从对话生成”的入口；定时任务可以选“启动一次运行”而不只是发一句话。 |

UX 自检（ux-principles）：用户脑中的问题是“这次跑到哪了、在等我什么”（原则 1）；运行视图给具体值而不是别名（5）；默认值（无重试、轮数上限 3、新开审阅线程）优于开关（6）；运行可取消、可从某步重开（10）；运行结束时交出产物目录和分支（11）。

## 8 最小可用版本与后续

| 阶段 | 内容 | 验证 |
|---|---|---|
| **P0 剧本试跑**（不写代码） | 用户给一个真实流程；写成剧本放进项目指令，用现有协调者跑 1–2 次；记录哪里出错（漏步、多跑、判断不稳、找不到产物） | 记录写回本文，用来校正 P1 的范围 |
| **P1 骨架** | 定义（YAML，线性步骤 + 路由 + 有上限的回边）、版本钉住；`runs` / `step_runs`；引擎 reconciler；`submit_result`；人工闸门（决策卡）与 AI 结论闸门；手动 Stop / Retry / Skip / Cancel；运行卡 + 运行视图；重启续跑；协调者工具 `start_run` / `get_run` 与里程碑通知 | 引擎单测（每条迁移、每个崩溃点）、harness 旅程、真实 CLI + 脚本化模型 `kill -9` 续跑、截图 |
| P2 规模 | 扇出 / 扇入（`matrix` / 对列表）、并发沿用限流器、预算、工作时间超时、步骤级自动重试、命令 / CI 检查闸门、IM 运行卡 | 50 项规模的压测（可用脚本化模型） |
| P3 编写与触发 | 协调者从对话生成定义、定时 / 事件触发运行、从某步用新版本重开、运行模板库 | — |

**刻意推迟**：在途运行迁移到新定义版本；任意脚本语言；跨项目的运行；嵌套子流水线；步骤之间直接对话（`message_peer`）。

**如果第一个真实例子就是批量的**（例如一次跑几十个任务），扇出 / 扇入要提进 P1，线性部分可以更简单。这取决于 Q2、Q5。

## 9 风险

- **工程量**：方案 C 是新的子系统（表、引擎、视图、工具）。缓解：P0 先验证需求；P1 只做线性 + 一个回边。
- **与 Worker 循环的边界**：引擎只通过“开线程 / 给线程发消息 / 读 settle 结果”三件事和循环交互，不进入循环内部；否则会重蹈 worker-loop.md 里“两套循环”的覆辙。
- **AI 结论的稳定性**：审阅结论在同样输入下可能不同。缓解：枚举结论 + 理由必填；必要时同一步跑两个审阅者取一致（P2 以后）；人工闸门兜底。
- **成本失控**：循环和扇出会成倍放大 token。缓解：轮数上限默认 3、预算、并发上限。
- **用户心智**：多一个“运行”名词。缓解：只在用到流水线的项目出现；运行卡和线程卡同一种视觉。

## 10 需要用户回答的问题

第 3 轮后最关键的几个（决定 A 够不够、要不要 C）：

1. **真实例子**：请给 1–3 个真正要跑的流程：每一步做什么、产出什么（代码改动、库里的文件、一个结论）、什么情况退回哪一步。是不是类似“出 benchmark 任务 → 审查 → 跑 trial → 分析轨迹 → 修改任务”（根据你常用的技能猜的）？
2. **流程中间要不要你批准**：哪几处必须你本人点头？如果只在开头和结尾，方案 A 基本够；如果中间有（例如“执行前”），Workflow 只能在那里切成两段。
3. **有没有长时间、有副作用的步骤**：例如跑几小时的实验、推分支、开 PR。这类步骤被续跑时重做会很贵或有害，是决定要不要 C 的主要因素。
4. **规模**：一次处理几项（1 / 10 / 上百）？
5. **脚本谁来写**：你愿意读写 JS 的 workflow 脚本（可以让 Claude 写、你审），还是更想要 YAML 这类声明式的定义？
6. **第一个实验**：同意先按 §R3.5 用一个真实流程写成 workflow，在 Projects 线程里跑一次（会先把本机 Claude Code 升到 ≥ 2.1.305），再决定做 A 的薄层还是加 C 吗？

第 1 轮的其余问题（循环上限、会话连续性、可复现、失败处理、预算、代码落点、触发方式、在哪里看）仍然有效，可在实验之后再定：

7. 循环上限与超限处理；8. 修改是否续用创建者的会话、审阅是否每轮新开；9. 是否需要可复现；10. 一步失败时等你 / 自动重试 / 跳过；11. 每次运行的 token / 时间上限；12. 代码改动合到一个分支还是每步一个；13. 手动、定时还是事件触发；14. 进度在对话、Overview 还是单独页面看，IM 要哪些通知。

## 11 决定记录

- 第 2 轮（m:13fbcb54）：用户提出“一个线程跑一个 workflow，关节由模型判定”的形状 → 新增 §R2（我们自己的驱动器的具体形状）。
- 第 3 轮（m:b2a36052）：用户说明 workflow 指 Claude Code 自带的 Workflow，问复用还是自定义 → 新增 §R3（事实、实测、A / B / C、建议与实验），§0 改为“先复用，再视实验加混合”。**尚未定案。**

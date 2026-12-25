# 列表顺序与编号：身份、展示、处理三条顺序解耦

> 状态：**部分落地**（2026-12-04）。编号水位（§1.3 / §5.1）已实现（见 §8）；展示顺序与自定义顺序仍为设计草案，待 §7 拍板。
>
> 本文回应：Projects 的项目列表 / 线程列表 / 文件夹会话列表的展示顺序不确定、编号（`#N`）可能因排序 / 筛选 / 拖拽而变的问题。核心结论：**展示顺序 ≠ 处理/交互顺序 ≠ 编号**，三者必须解耦；编号在创建后永不变，展示顺序可以个性化，处理顺序由队列显式决定。
>
> 相关文档：
> - [projects.md](projects.md)：Thread 模型与 `seq` 字段（`projects/internal/db/models.go:197`）。
> - [thread-lifecycle.md](thread-lifecycle.md)：线程状态、resolve / archive / reopen；编号在这些转移中不变。
> - [message-channel.md](message-channel.md)：IM 里的 `#N` 点名、`/session N`。
> - [workspace.md](workspace.md)：Overview 的列表 / 看板布局。
> - [live-updates.md](live-updates.md)：`updated_at` 作为事件游标，和本文的“展示排序”是两件事。
> - [../../.design/ux-principles.md](../../.design/ux-principles.md)：原则 3（一词一义）、4（正交维度分轴）、6（聪明默认）、10（可逆）。

---

## 0. 结论（TL;DR）

1. **编号（身份）**：`Thread.Seq` 是项目内自增、创建时分配、**永不改变、永不复用**的编号，`#N` 永远指同一实体（主线程固定 `#0`）。现状除一个缺陷外已经基本成立：删除最高号线程会让下一个线程拿到同一个号（§1.3）。**冻结现有编号，只向前修**：新增项目级序号水位（watermark），插入时原子自增，绝不从 `MAX(seq)` 推导。
2. **展示顺序**：默认必须是**确定性**的——线程按 `seq`（创建序）升序，项目按 `starred` 然后创建序。**不要再用 `updated_at` 做默认排序**（这正是列表跳动的根源，§1.2）。把“最近活动”保留为一个显式的、用户主动打开的排序选项。
3. **自定义顺序**：允许用户拖拽 / 置顶，但**只作用于展示**，持久化在视图层（本机 `localStorage` 起步，服务端按 owner/视图持久化为目标），**绝不写回后端的处理顺序或编号**。置顶是它的轻量子集，现有 `starred`/pin 保留。
4. **处理/交互顺序**：已经与展示解耦，需要把它**写进文档并加测试**：每个线程的 turn 按到达顺序 FIFO（`threads.go:186`、`enqueue` 在 `threads.go:929`）；项目并发槽位按到达顺序 FIFO（`limiter.go:28-37`）；协调者输入按 `created_at,rowid` FIFO（`coordinator_inputs.go:126-151`）；IM 与协调者解析 `#N` 一律按 `Seq` 查（`address.go:39-50`、`coordinator.go:661-677`）。协调者的线程上下文表、`list_threads` 工具是**只读上下文，不是处理顺序**（§1.4）。

---

## 1. 现状与问题

### 1.1 编号从哪里来

- 字段：每个线程一行 `Thread.Seq`，`projects/internal/db/models.go:197-198` 写明“从 1 编号、永不复用；0 是主线程”。
- 分配：`Store.CreateThread` 在事务里算 `COALESCE(MAX(seq),0)+1` 赋给新线程（`projects/internal/db/projects.go:284-296`）；主线程（`AgentLLM`）不分配，保持 0。
- 迁移：老库在 `projects/internal/db/migrate.go:313-339` 按 `created_at,rowid` 给每个项目补号，已有号不覆盖。
- 展示 / 引用：Web 用 `ThreadNumber` / `NumberedTitle` 显示 `#{seq}`（`frontend/packages/projects/src/components/project/threads/threadStatus.tsx:97-104`）；IM 的 `#N`、`/session N` 用 `threadBySeq` 按 `Seq` 查（`projects/internal/project/address.go:39-50`）；协调者用 `threadName`（`#N + id 前缀`）命名、`findThread` 解析（`projects/internal/project/coordinator.go:648-677`）；决策卡、GitHub 事件也带 `seq`（`projects/internal/project/decision.go:225`、`links_events.go:322`）。
- 在 resolve / archive / reopen / rename 时**不写 `Seq`**：`Resolve`（`threads.go:1737`）、`ArchiveSession`（`threads.go:1792`）、`RestoreSession`（`threads.go:1813`）、`Reopen`（`threads.go:1836`）都只改状态 / 时间戳。编号在生命周期内稳定，这一点是对的。

所以 `#N` 的语义是**项目内创建序号**，不是行 id、也不是列表位置。这个语义要保留。

### 1.2 会改变“展示顺序”的路径（列表跳动）

| # | 路径 | 现在的规则 | 位置 | 列表会跳动 |
|---|---|---|---|---|
| D1 | 线程列表（Overview / `GET /projects/{id}` / `GET /projects/{id}/threads`） | `ORDER BY updated_at DESC`（最近更新在前） | `projects/internal/db/projects.go:335-339`；接口文档 `projects/internal/server/module/thread/handler.go:25-27,240-241`；`GET /projects/{id}` 复用 `handler.go:573-604` | **是**：任何回合、状态、后台任务变化都改 `updated_at` |
| D2 | `updated_at` 被谁改 | 每次 `SaveThread`（GORM `autoUpdateTime`）都刷新 | `projects/internal/project/threads.go:540-552`（`update()` 里 `SaveThread`） | 是。**注意**：`SetThreadTitle` 故意只用 `UpdateColumn` 不碰 `updated_at`（`db/projects.go:327-330`）——改名不跳位，是个正确的先例 |
| D3 | 项目列表（侧栏、`GET /projects`） | `ORDER BY starred DESC, updated_at DESC`；前端再按 `starred` 稳定排序，等于保留后端的 `updated_at DESC` | `projects/internal/db/projects.go:28`；`frontend/packages/projects/src/hooks/useProjectList.ts:45` | **是**：任何线程活动都会 `TouchProject` 把项目顶上去 |
| D4 | `TouchProject` 的调用点 | 会话 / 线程 / 后台任务 / 协调者输入都会 bump 项目 `updated_at` | `projects/internal/project/sessions.go:161`、`threads.go:1526`、`background.go:169`、`coordinator.go:183`、`coordinator_insert.go:27` | 是（项目级跳动） |
| D5 | 文件夹会话列表（侧栏） | 先“需要你”，再 “working”，resolved 最后，然后 `updated_at` 倒序 | `frontend/packages/projects/src/components/NavTree.tsx:29-31` | 是（组内与组间都可能动） |
| D6 | “需要你”聚合列表 | waiting 优先，然后 `updated_at` 倒序 | `frontend/packages/projects/src/hooks/useNeedsYou.ts:24-25` | 是 |
| D7 | IM `/session` 列表 | 先 waiting/failed，再 working，最后 `Seq` 升序 | `projects/internal/project/address.go:158-215`（排序在 186-193） | 组内稳定（按 `Seq`），组间按状态变 |
| D8 | Overview 列表 / 看板的渲染 | 直接按传入数组顺序分组渲染，不再排序；组内顺序 = 后端 `updated_at DESC` | `frontend/packages/projects/src/components/project/threads/ThreadsView.tsx:129-138`、`StatusColumns.tsx:55`、`OverviewPane.tsx:67` | 继承 D1 |
| D9 | 实时事件 vs 重新加载 | 实时 `thread` 事件用 `upsert` **原地替换**或尾部追加，不重排；`load()` 用后端顺序整体替换 | `frontend/packages/projects/src/pages/ProjectPage.tsx:47-60,137,187` | **隐性问题**：一次会话内列表“粘住”不动，但刷新 / 重进项目时按新 `updated_at` 重排——用户会看到“刚才顺序变了” |
| D10 | 前端置顶（pin） | 每浏览器 `localStorage`、**仅看板视图**、新 pin 在前，形成一个 `pinned` 伪分组 | `frontend/packages/projects/src/hooks/usePinnedThreads.ts` | 只影响本机看板；列表视图没有，跨端不一致 |
| D11 | 搜索 / 筛选 | 后端先过滤再按原顺序返回；前端不过滤 | `projects/internal/db/projects.go:14-29`；`frontend/packages/projects/src/pages/ProjectsPage.tsx:40-54` | 过滤本身不重排；但底层是 D1/D3，过滤结果仍会跳 |

小结：**展示跳动的共同根因是“默认按 `updated_at` 排序”**（D1/D3/D5/D6），加上 `updated_at` 被高频写（D2/D4）。置顶（D10）和筛选（D11）不是根因，但当前实现碎片化。

### 1.3 会改变 / 弄坏“编号”的路径（引用失效）

| # | 路径 | 问题 | 位置 |
|---|---|---|---|
| N1 | **删除最高号线程后，下一个线程复用该号** | `CreateThread` 用 `MAX(seq)+1`，删掉当前最大号的行后 `MAX` 回落，新线程重新拿到同一个 `#N`；旧的 `#5` 引用会指到新实体。删除是允许的（归档后可删） | 分配 `db/projects.go:288-295`；删除要求先归档 `projects/internal/project/thread_cleanup.go:161-189`（172-174），再硬删 `DeleteThreadCascade` `db/projects.go:116-131` |
| N2 | 编号曾经是否被重排 | 迁移按 `created_at,rowid` 补号、已有号不动（`migrate.go:313-339`）；生命周期内不重排 | 现状是“冻结”的，**不要为了好看重排历史编号** |
| N3 | 行 id | 行 id 是 UUID，本来就永久；`#N` 只是标签 | `models.go` 的 `ID`（`db/projects.go` 的 `newID()`） |

N1 是真正的缺陷：**编号“永不复用”的承诺目前只对“不是最大号”的删除成立**。修复不需要重排，只需把“下一个号”从“行里的最大值”改成“项目级单调水位”。

### 1.4 处理 / 交互顺序的现状

处理顺序**已经**和展示解耦，但没写进文档、也没测试守着：

- **单线程 turn 队列**：`activeThread.queue []queued`（`threads.go:179-186`）FIFO；`enqueue` 追加到尾部（`threads.go:929`）。
- **项目并发槽位**：`limiter` 的 `waiters` 先来先得（`limiter.go:28-37` 注释“oldest first”；`acquire` 追加 waiter `limiter.go:42-76`）。它按**消息到达**排队，不读列表顺序。
- **协调者输入**：`ClaimCoordinatorInput` 取最老的 pending，更早的 uncertain/running 会挡住后来的（`projects/internal/db/coordinator_inputs.go:126-151`），按 `created_at,rowid`。
- **IM / 协调者解析引用**：`#N` 一律 `for … if Seq == n`（`address.go:39-50`、`coordinator.go:661-677`），不依赖列表位置。
- **只读上下文，不是处理顺序**：协调者系统提示里的 `<threads>` 表按 `ListThreads`（即 `updated_at DESC`）取前 30（`coordinator.go:580-608`，截断在 590-592）；`list_threads` 工具同序（`history.go:176-218`）。这会影响“协调者先看到谁”，但它用 `#N` 指认，因此**不是**执行顺序。建议把它改成确定顺序（§3 推荐），并明确它只是上下文。

**结论**：没有任何执行路径按“展示顺序”取线程。这点要写进不变量（§2.4）并用测试锁住，避免以后有人图省事用 `ListThreads` 的第一个来调度。

---

## 2. 概念模型：三条顺序

把“顺序”拆成三条正交的轴（UX 原则 4）。任何一处 API / UI 都必须说清它属于哪条轴。

### 2.1 身份 / 编号（Identity）—— `Seq`

- **定义**：项目内创建序号，主线程 `#0`，其余从 1 单调递增；**创建时分配，此后永不改变、永不复用**。
- **作用域**：一个项目（含文件夹项目）内唯一。不同项目可以有相同的 `#3`——引用时总是“某项目里的 #3”。
- **生命周期**：resolve、archive、reopen、rename、改状态、改模型……都不改 `Seq`。删除后该号**作废**，不回填。
- **它是唯一对外可引用的稳定短标识**：Web 的 `#N`、IM 的 `#N` / `/session N`、协调者的 `#N`、决策卡 / GitHub 事件里的 `seq` 都指向它。行 id（UUID）是内部永久标识，不在 UI 主路径暴露（`threadName` 会附带 id 前缀用于消歧）。
- **不变式 I1**：对任意实体，`Seq` 在其存在期间恒定；`#N` 在 `N` 被分配后永不再指向另一个实体。

### 2.2 展示顺序（Display）—— 视图属性

- **定义**：列表里各行的排列。它是**视图的属性，不是实体的属性**。
- **默认（确定性）**：线程按 `Seq` 升序（创建序）；项目按 `starred` 优先、再创建序升序；文件夹按名字。状态分组仍然存在，但**组内**也按 `Seq` 升序。这样：不写数据库、不刷新页面，列表不会因为别的线程干活而重排。
- **可选**：用户可显式切到“最近活动”（按 `updated_at` 倒序）——这是用户主动选择，跳动是可预期、可解释的。
- **自定义**：用户可拖拽 / 置顶，形成一份**个人视图顺序**。它：
  - 只影响该用户 / 该视图（本机或按 owner 持久化），
  - **不回写**后端的处理顺序，**不影响** `Seq`，
  - 未出现在自定义顺序里的新条目有明确插入规则（§4）。
- **不变式 I2**：改变展示顺序（拖拽、切排序、筛选、置顶）不修改任何实体的 `Seq`，也不改变处理 / 交互顺序。

### 2.3 处理 / 交互顺序（Processing）—— 后端事实

- **定义**：系统实际“先做谁、先处理哪条消息”的顺序。它由**队列 / 到达时间 / 显式引用**决定，与任何视图的显示顺序无关。
- **明确以什么为准**（把 §1.4 固化成契约）：
  - 同一线程的多条消息：按到达顺序 FIFO 处理（`activeThread.queue`）。
  - 同一项目内争抢并发槽的线程：按**消息到达**顺序 FIFO（`limiter`）。
  - 协调者输入：按 `created_at,rowid` FIFO。
  - “对哪条线程执行操作”：由显式 `#N` 或线程 id 解析，**从不**取“列表第一条”。
- **不变式 I3**：处理顺序只依赖到达 / 入队 / 显式引用；任何 UI 的重排、置顶、搜索都不改变它。

### 2.4 跨轴规则

- 编号在三条轴里**只有一个来源**（`Seq`）；展示顺序和处理顺序都不许“顺便”改编号。
- “最近活动”是一种**展示**排序，不得被当成“优先级”或“处理顺序”。
- 组内排序、筛选结果、拖拽结果都只是“对同一个有序集合的视图”，不能重新编号。
- 一词一义（UX 原则 3）：`seq`/`#N` 只表示身份；`order`/`sort` 只表示展示；`queue`/`slot` 只表示处理。代码与文档都按这个用词。

---

## 3. 方案对比

三个方案的区别主要在**自定义顺序存在哪、跨端是否一致、API 改多少**；编号方案（水位）三个方案共用。

### 方案 A：独立的“视图顺序”字段（编号用不可变创建序）

- **A1（全局列）**：在线程 / 项目行上加 `view_order`，全安装共享一份顺序。实现最简单，但任何客户端拖拽都影响所有端；并发拖拽要处理冲突。
- **A2（按 owner / 视图）**：单独存“视图顺序”——本机就是本机，服务端就是按 owner（今天只有一个 owner，未来多用户按 user id）分键；键 = `(project_id, view)`，值是排好序的 id 数组（或每条一个 `position`）。Web / 手机同一 owner 共享，IM 不受影响。
- **持久化**：A1 在 `threads`/`projects` 列；A2 在偏好表 / 列（JSON 数组，符合项目既有“短列表用 JSON 列”的取向）。
- **多端 / 多用户**：A1 全局一致但彼此干扰；A2 同一 owner 多端一致，不同用户互不影响。
- **API**：新增 `PATCH /projects/{id}/threads/order`（body：`{ids: string[]}`）和 / 或在 `GET /projects/{id}` 返回 `view_order`；也可先只加 `?sort=seq|recent` 来切换默认确定性排序。
- **迁移**：无需回填；空 = 用默认顺序。
- **成本**：中（A2）/ 低（A1）。
- **风险**：A1 在多端并发拖拽时有覆盖；A2 多一张表 / 一列。

### 方案 B：不做任意拖拽，只做“置顶 / 分组”等有限操作

- **能力**：`starred`（项目已有）、pin（线程置顶）、按状态分组（已有）。不提供自由重排。
- **持久化**：pin 可以放按 owner 的偏好，或继续本机；`starred` 本身是项目全局属性，已经影响后端默认顺序。
- **多端 / 多用户**：pin 容易做到服务端按 owner，跨端一致；分组是确定规则，无需存储。
- **API**：仅把现有 pin 从“本机看板专用”提升为“按 owner 的服务端置顶”，或维持本机。
- **迁移**：无。
- **成本**：低。
- **优点**：确定性最强、实现最小、几乎不会“越界”影响后端。
- **缺点**：不满足“任意拖拽”的诉求；用户不能把某条排到中间。

### 方案 C：前端本地排序（仅本机），后端保持创建序

- **能力**：拖拽只在 `localStorage` 里存一份顺序；后端 `ListThreads` / `ListProjects` 改成返回**稳定创建序**，前端按本机顺序渲染。
- **持久化**：`localStorage`（现有 `utils/storage.ts`、`usePinnedThreads` 的路子），每浏览器一份。
- **多端 / 多用户**：各浏览器独立；换机器 / 清缓存就丢；多用户天然隔离（各自本机）。
- **API**：只需把默认排序改成确定序（或加 `?sort=seq`）；无新写入接口。
- **迁移**：无（现有 pin 可迁移成顺序的特例）。
- **成本**：低。
- **缺点**：不跨端；用户会预期“我在手机上排的序”能同步，需要明确提示。

### 对比表

| 维度 | A1 全局列 | A2 按 owner 视图 | B 置顶 / 分组 | C 本机排序 |
|---|---|---|---|---|
| 任意拖拽 | ✅ | ✅ | ❌ | ✅ |
| 编号不变 | ✅ | ✅ | ✅ | ✅ |
| 跨端一致 | ✅（但互相干扰） | ✅（同一 owner） | ✅（置顶） | ❌ |
| 多用户隔离 | ❌ | ✅ | ✅ | ✅（天然） |
| API 改动 | 中 | 中 | 小 | 最小 |
| 迁移成本 | 无 | 无 | 无 | 无 |
| 实现成本 | 中 | 中 | 低 | 低 |
| 与“仅影响我的视图”吻合 | 差 | 好 | 好 | 好 |

### 推荐

**目标：方案 A2（按 owner / 视图持久化的展示顺序，编号继续用不可变创建序）。落地分两步：**

1. **第一步 = 方案 C**：后端默认排序改成**确定创建序**（线程 `seq ASC`，项目 `starred DESC, created_at ASC`），前端把拖拽顺序存 `localStorage`；UI 明确提示“此顺序仅保存在本机”。这一步就能解决“列表跳动 + 编号不变 + 可自定义”，且改动最小、不返工。
2. **第二步 = 升级到 A2**：把同一份“视图顺序”从前端 `localStorage` 同步到服务端（按 owner / 视图），Web 与手机一致；前端抽象不变，只是持久化后端换掉。

**方案 B 不单独推荐**（限制过多，不满足任意排序），但它的**置顶**要保留，作为 A2/C 的一个轻量子集。**A1 不推荐**（多端会互相覆盖，违背“仅影响我的视图”）。

**编号修复（三案共用，必须做）**：给项目加一个单调序号水位（如 `thread_seq_watermark`），`CreateThread` 在事务里 `watermark+1` 取号，**不再用 `MAX(seq)+1`**；迁移时把每个项目的水位初始化为 `MAX(seq)`；删除只删行、不回调水位。这样删除最高号后也不会复用。

> 备注：如果团队想更省事，也可以把“删除”改成**墓碑软删**（保留行、只清事件 / 分支），`MAX` 自然不回落；但水位列更干净、也不影响“删除”的语义，推荐水位。

---

## 4. UI / 交互

### 4.1 默认与切换

- 默认顺序：**创建序**（线程 `#1` 在上，`#2` 在下……；组内同）。这把“按钮 / 编号 / 位置”对齐，用户扫一眼就知道 `#3` 大概在哪。
- 工具栏给一个**显式的排序切换**：`创建顺序 | 最近活动`（可选 `自定义`）。
  - 选“最近活动”时，明确它是会动的视图；用户自己选的，跳动可解释。
  - 一旦拖拽，视图自动进入“自定义”，并落盘。
- 状态分组保留（waiting/working/… 是用户最关心的问题，UX 原则 1）；**组内**才应用上面的顺序。

### 4.2 拖拽反馈与“仅影响我的视图”提示

```
┌───────────────────────────────────────────────┐
│ Overview · 6 threads        [创建顺序 ▾] [⚙]  │
│ ┌───────────────────────────────────────────┐ │
│ │ ⠿  #3 Fix Safari export        working    │ │  ← 拖柄只在行首，点行仍打开线程
│ │ ⠿  #1 Add dark mode            idle       │ │
│ │    #2 Bump deps                ready      │ │
│ └───────────────────────────────────────────┘ │
│  已自定义本视图顺序 · 仅影响你的视图，编号与 IM 不变    [重置] │
└───────────────────────────────────────────────┘
```

- **拖柄**（`⠿`）与“打开线程”分离：拖柄可聚焦、支持键盘上/下移动（`aria` 可访问），行点击仍是打开。
- 拖完在列表下方（或 toast）显示一条**轻提示**：“已自定义本视图顺序 · 仅影响你的视图，编号与 IM 不变”，带 **重置为默认**。
- `#N` 徽标在拖拽中**始终可见且不变**，让用户确认“移动的是显示位置，不是编号”。
- 若方案 C：“此顺序仅保存在本机浏览器”；升级 A2 后去掉这句，改为“已同步”。

### 4.3 筛选 / 搜索时的顺序

- 筛选是**对同一有序集合的视图**：先按当前顺序排好，再过滤。过滤不改变相对顺序，也不重新编号。
- 被过滤掉的行不“补位”，`#N` 保持原值（例如筛出 `#3 #7`，仍显示 `#3 #7`，不会变成 `#1 #2`）。
- 搜索高亮不影响排序。

### 4.4 新增项的插入位置

- 创建序 / 最近活动：新线程放到底部 / 顶部（与排序一致）。
- 自定义顺序：**默认追加到末尾**（不打断用户已排好的部分）；可选“新项置顶”。
- 无论在哪种顺序下新建，**都不改任何已有 `#N`**；新实体拿水位里的下一个号。
- 刷新 / 实时事件：实时事件**原地更新**，不因活动重排；只有用户切换排序或拖拽才改顺序（修 D9）。

### 4.5 重置与默认

- “重置为默认”清掉该视图的自定义顺序，回到创建序；不触碰任何实体。
- 置顶（pin）是自定义顺序的特例：pin 的置顶段在列表最前，段内按 pin 时间；其余按所选排序。列表视图和看板都应一致（当前 pin 只在看板，需补齐或明确取舍）。

---

## 5. 迁移与兼容

### 5.1 编号：冻结现状，只向前修

- **不重排历史编号**。IM 历史、协调者对话、决策卡、GitHub 事件里已经写着 `#N`；重排会让它们指错。现有 `Seq` 原样保留（迁移已经按创建序补过号，`migrate.go:313-339`）。
- **修复复用**：迁移把每个项目的 `thread_seq_watermark` 设为当前 `MAX(seq)`；`CreateThread` 从水位取号。此后删除任何线程都不回调水位，`#N` 永久作废、不复用。
  - 迁移对已有删除造成的“空洞 / 曾经的复用”无能为力（历史已经发生）；只能保证**从修复点之后**不再复用。
  - 需要在 release note 说明：“删除线程后它的编号永久作废”。
- **主线程 `#0`** 保持不变；文件夹项目的主线程不被编号（`CreateThread` 只给非 `AgentLLM` 编号）。

### 5.2 展示顺序：默认行为变更

- 把 `ListThreads` 的默认排序从 `updated_at DESC` 改为 `seq ASC`（或新增 `?sort=` 参数，默认 `seq`）。这是一次**行为变更**：
  - API 文档要同步（`thread/handler.go:25-27,240-241`）。
  - 前端不再依赖“后端给的就是最近活动”；“最近活动”改成前端显式请求 / 本地排序。
  - 协调者提示表、`list_threads` 的顺序随之变稳定（见下）。
- 项目列表默认改为 `starred DESC, created_at ASC`；`TouchProject` 不再影响默认侧栏顺序（它仍可用于“最近活动”视图和统计，但不再是默认排序）。

### 5.3 旧链接 / 引用 / IM 历史

- `#N` 是**发送时解析**的短标识：IM 文本 `#3`、`/session 3`、协调者 `#3` 都在收到时按 `Seq` 查（`address.go`、`coordinator.go`）。只要编号冻结且不复用，历史引用永远指向同一实体。
- 不存在“按位置编号”的持久链接；没有需要重写的 URL。
- 若未来要更强的可引用性，可在 UI 的复制引用里保留 `#N + id 前缀`（`threadName` 已经是这个形式），id 是最终消歧手段。

### 5.4 跨端（Web / IM / 手机）

- **编号**：三端都读同一个 `Seq`，天然一致。
- **展示顺序**：可以不同——这是设计允许的（“视图的属性”）。IM 的 `/session` 列表是它自己的展示，不影响 Web；反之亦然。
- **自定义顺序**：方案 C 各浏览器独立；A2 同一 owner 多端一致。要在 UI 明说属于哪种。

### 5.5 向后兼容 / API

- 新增排序参数或字段属于**加法**；默认值改变需要在 changelog 标注。
- 拖拽顺序的写入接口（A2）单独加，不动现有读写路径；读不到时回退默认顺序。

---

## 6. 测试与验收标准

### 6.1 编号不变性（identity）

- 创建 N 个线程 → `Seq` 为 1..N；主线程为 0。
- **删除最高号线程后再创建**：新线程拿到 `MAX_before + 1`，**不等于**被删的号（回归 N1）。
- resolve / archive / restore / reopen / rename / 改模型 / GitHub 事件 / 决策卡之后，`Seq` 不变。
- 迁移：给定一个带空洞和已有号的老库，水位初始化为 `MAX(seq)`；已有号一个不动。

### 6.2 列表稳定性（display）

- 默认排序下，连续两次 `GET`（无写入）顺序完全相同。
- 在一个线程上发生一次状态变化 / 后台任务变化，**默认排序的其它行位置不变**（只该行的字段变）。
- 项目列表在某个线程活动后，默认顺序不变。
- 切到“最近活动”后，顺序确实随活动变化（证明是显式选择）。
- 实时事件到达时，列表不重排；刷新后与默认顺序一致（修 D9）。

### 6.3 拖拽只改视图（custom display）

- 拖拽后：后端 `Seq`、处理队列、IM `#N` 解析结果全不变。
- 刷新页面：自定义顺序保留（C 本机 / A2 跨端）。
- 重置：回到默认顺序。
- 筛选 / 搜索：相对顺序与 `#N` 不变；被过滤项不补位。
- 新建线程：按规则插入（默认末尾），已有 `#N` 不变。
- 同一 owner 两个浏览器（A2）：顺序一致；（C）各自独立且有提示。

### 6.4 处理 / 交互顺序（processing）

- 三条消息先后发到同一项目、并发槽为 1：按**到达顺序**开始，而不是按展示顺序；把列表顺序改乱后重跑，结果一致。
- 同一线程排队多条消息：FIFO。
- 协调者输入：更早的 uncertain 挡住后来的。
- IM `#N`：在任意展示顺序下都解析到同一 id；删除 `#k` 后 `#k` 报“no such thread”，不落到别的线程。

### 6.5 验收清单（对应本文）

- [ ] 三轴在代码里各有唯一来源，且不变量 I1/I2/I3 有测试。
- [ ] 编号修复（水位）落地，N1 回归通过。
- [ ] 默认排序确定性，D1/D3/D5/D6 不再导致跳动；文档同步。
- [ ] 自定义顺序只改视图，跨刷新保留，重置可用。
- [ ] 协调者上下文表与 `list_threads` 顺序确定、且写明“非处理顺序”。
- [ ] 迁移脚本幂等，老库编号冻结。

---

## 7. 待用户拍板的问题

1. **默认顺序**：接受把默认改成**创建序（稳定）**、把“最近活动”作为显式选项吗？还是仍要默认“最近活动”（默认就会跳，但更贴近聊天软件的直觉）？
   - **线程的状态组内已定（2026-12-23，用户，#3343）：最近活动在前**，见 §10。
2. **自定义顺序存在哪**：能接受**任意拖拽仅本机 / 本用户**吗（方案 C，最小改动），还是必须**跨 Web / 手机同步**（直接做 A2，服务端按 owner 持久化）？
3. **多用户**：今天实际是单 owner 的本地部署；如果将来同一安装有多个用户，视图顺序应该**按用户各自独立**，还是共享一份？（决定 A2 的键。）
4. **状态分组与自由排序的关系**：自定义顺序是**只在每个状态组内部**排，还是允许**跨组**把一条拖到别的组前面（后者会与“按状态分组”冲突）？
5. **删除后的编号**：确认**永久作废、永不复用**（推荐），还是允许回填？这直接决定 IM 历史引用的可读性。
6. **项目列表的默认**：`starred` 仍应把项目钉在最前吗？其余按创建序还是按名字？

---

## 附：落地顺序建议（不含实现细节）

1. 先做**编号水位**（纯后端、低风险、修真实缺陷）。
2. 再把默认排序改成**确定创建序**，同步 API 文档与前端“最近活动”开关（解决跳动）。
3. 最后做**自定义顺序**：先 C 本机，再视 §7.2 的答复升级 A2；pin 作为特例统一到列表与看板。

---

## 8. 实施状态（编号水位已落地）

**编号修复已实现。** 本文 §1.3（N1）与 §5.1 对编号的描述以本节和代码为最终依据；若与 #51 设计分支
（`tp/design-stable-list-order-and-num-820693`，提交 `ae0519dce`）的原稿有出入，**以本节与实现为准**。
§7 的第 5 问（删除后编号是否回填）按推荐答案落地：**永久作废、永不复用**。

- **水位存储位置**：`projects` 表新增列 `thread_seq_watermark`（`projects/internal/db/models.go`）。
  GORM 标记为只读（`->`），因此通用 `SaveProject` / 设置保存不会把旧值写回——否则一个并发新建线程后、
  仍持旧 `Project` 副本的设置保存会把水位降回去，再次发号。只有 `CreateThread` 的自增 UPDATE 和迁移回填写它。
- **取号（同事务、原子）**：`Store.CreateThread` 在**同一个事务**里先
  `UPDATE projects SET thread_seq_watermark = COALESCE(thread_seq_watermark,0)+1 WHERE id = ?` 再读回，
  然后插入线程行。事务以 `_txlock=immediate` 开始（`store.go`），并发创建因此串行取号、不重号；
  插入失败随事务回滚，号退回，不留空洞。
- **迁移（单调、幂等）**：`migrate` 每次打开执行一次回填
  `thread_seq_watermark = MAX(现有值, 该项目 MAX(seq))`，且只在低于 `MAX(seq)` 时更新。
  对无此列的老库即“初始化为 `MAX(seq)`”；对已有水位的库不会降低（删除过的最高号不会被 `MAX` 回落带回）。
  不重排、不改任何已有 `seq`。
- **删除 / 归档 / 恢复**：归档后可硬删（`DeleteThreadCascade`）只删行，不动水位；resolve / archive / restore /
  reopen 本就不写 `Seq`。`#N` 永久作废、不复用。
- **跳号**：正常路径**不跳号**（自增与插入同事务）。只有“创建后又被删除”的号成为永久空洞——这是设计意图，
  不是错误。主线程 `#0` 不占用水位。
- **测试**：`projects/internal/db/thread_seq_test.go` 覆盖：删除最高号后再建（回归 N1，旧实现会失败）、
  删除中间号后再建、空项目、跨项目独立、并发创建（`-race`）、老库回填（删列后重开、编号不变、初始化为
  `MAX(seq)`）、重启后删除最高号仍不复用。

- **唯一索引兜底**：`idx_threads_project_seq ON threads(project_id, seq) WHERE seq > 0` 自统一迁移起就在每个库里；
  `TestThreadNumberIsUniqueInAProject` 钉住它（同项目重复编号插入失败，跨项目可重复）。

### 8.1 协调者按编号解析线程（`findThread` / `pickThread`）

`thread_id` 只看第一个字段，规则：

1. `#N` 或**纯数字** `N` 都是编号：`"6"` 就是 `#6`，绝不是 id 以 6 开头的某个线程（旧实现把裸数字当 id 前缀，会解析到
   无关线程，且多个匹配时取 `updated_at` 最新的那个）。
2. 纯数字但没有这个编号、且长度 ≥ 4（例如 `threadName` 写出的 8 位 id 恰好全是数字）时，才退回按 id 前缀找；`#N` 不退回。
3. id：完整 id 直接命中；前缀至少 4 个字符，且必须唯一。多个线程共享前缀时返回错误并列出候选（`#3 a1b2c3d4 "标题"`），
   从不随便挑一个。

IM 侧（`threadByRef`：`/session N`、`/stop #N`；`parseMention` + `threadBySeq`：`#N 文本`）本来就是先按编号、再按标题，
不做 id 前缀匹配，无需改动。日程、决策卡、引用消息的 id 前缀解析各自已做歧义检查。
测试：`TestCoordinatorReadsABareNumberAsTheThreadNumber`、`TestPickThreadPrefersTheNumberAndRefusesAnAmbiguousPrefix`
（`projects/internal/project/thread_number_test.go`）。

## 9. 项目的星标与暂停（2026-12-09 落地，用户决定）

- **一个星标**：侧栏项目行的星标（原来的本机 pin，`useProjectPins`，`localStorage`）已删除，现在和项目页右上角的星标是同一个字段 `starred`（`PATCH /projects/{id}`），跨设备一致。行上先乐观移动，保存失败就退回并提示。加了星标的行，前面的图标换成星标；行尾的星标按钮始终是悬停/聚焦才出现（用户 2026-12-09 定）。旧的 `projects.pins.v1` 不迁移，直接忽略。
- **IM `/project` 列表**（`remote/chat.projectListText`）：星标项目的名字后带 ` ⭐`，当前会话所在项目仍是 ` ✓`，两者都有时是 `Name ⭐ ✓`。列表顺序不变——IM 的编号是 `/project N` 的依据，所以只标星、不重排（`ListProjects` 仍是创建序）。`Starred` 经 `agent.ProjectChoice` 从 `App.Projects()` 传过来。
- **线程置顶也在后台**（2026-12-16）：Overview 里线程的星（pin）从本机 `localStorage`（`overview.pinned.<scope>`）改为 `threads.pinned_at`，跨设备一致；`POST /projects/threads/{id}/pin`、`/unpin`（旧 `/threads/…` 路径按 #3235 只保留一个版本）幂等，走 `SetThreadPinned`，是元数据编辑（不 bump `updated_at`），`pinned_at` 对 GORM 只读，其他保存覆盖不到它。置顶段仍按“最新置顶在前”。前端 `useThreadPins` 先动手再保存，失败回退并提示；旧的 `overview.pinned.<scope>` 在页面首次拿到线程时一次性补发（只加不减，多个浏览器只会各加各的），随后删除该键。IM `/session` 列表在置顶会话的名字后加 ` ⭐`，顺序不变（编号仍是 `/session N` 的依据）。
- **顺序**（前端，`utils/projectOrder.ts`）：星标在前、暂停在最后（星标且暂停的排在暂停组的最前面），组内保持服务端顺序（稳定排序）。侧栏（`useProjectList`）和项目列表页（`ProjectsPage`）用的是同一个函数。工作区首页的"最近"卡片仍然按 `updated_at` 排，它回答的是"我刚才在哪"。

---

## 10. 状态组内按最近活动排（2026-12-23 落地，用户决定，#3343）

用户反馈：组内不按更新时间排，总是漏掉最近在做的线程。这回答了 §7 问题 1 中线程的部分，取代 §0 第 2 条对 Overview 线程的“按 `seq`”草案：

- **顺序**：Overview 的列表和看板（桌面与手机同一个 `ThreadsView`）、项目页顶部条的状态列（`StatusColumns`）和从状态列打开的线程列表，在每个组内都按 `updated_at` 倒序排（`threadStatus.tsx` 的 `byRecentUpdate`）。比较的是时刻而不是字符串，带时区偏移的时间也排对。置顶的线程仍在最上面单独一节，按置顶先后，不参与这个排序。
- **为什么用 `updated_at`**：它就是行上显示的“x 分钟前”，每次 `SaveThread`（状态、汇报、回合结束、后台任务）都会刷新；改名等元数据改动不碰它（D2），所以不会因此跳位。侧栏会话树、Recent、Needs you 用的也是它。
- **跳动**：前端在渲染时排，不再依赖 D9 的“加载时后端顺序 + 原地替换”，所以一次会话里新活动的线程也会上移，不必刷新。流式输出（`message_delta`）不改线程，时间相同的线程保持传入顺序（稳定排序），因此卡片只在线程的更新时间真的变了才移动。
- 项目列表与编号的规则（§8、§9）不变。


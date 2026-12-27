# 项目通知设置与宽配置字段

> 状态：**已实现**（2026-12-15）。每项目可选择通知哪些事、通过哪些渠道；
> 这些开关存在 `projects.config_json` —— 项目的一个宽 JSON 配置字段，通知是它的第一段，
> 后续的简单设置可以迁入。相关：[config-storage.md](./config-storage.md)（设置放哪里）、
> [project-defaults.md](./project-defaults.md)（项目默认值）、
> [thread-permissions.md](./thread-permissions.md)（审批卡与 `request_permission`）。

## 1 问题

浏览器通知今天只有一个全部开关（`notifications/engine.ts`，`localStorage`，按浏览器），
通知的事件种类固定为：等待输入、失败、新报告、协调者回复、决策卡。IM（`relay.go`）
把线程报告、协调者回复、错误、审批/提问、决策卡都发到绑定的聊天，同样没有细分。

用户要的是：“项目配置卡里增加选择（基础）关于通知，协调、线程、等你处理、权限等是否通知，
可以分别选，浏览器通知和 imbot 等同”；同时明确“不希望你继续加列，相反，projects 应该用一个
宽字段，放 json 来作为配置，这个配置就是第一个，未来我们可能迁移其他的过去”。

## 2 存储：一个宽配置字段

`projects.config_json`（`db.Project.ConfigJSON`，`db.ProjectConfig`）是一个 JSON 对象：

```jsonc
{ "v": 1, "notifications": { "failures": { "browser": false }, "permissions": { "im": false } } }
```

- **稀疏**：与默认值相同的值不写入。没有 config 的项目读到全部默认（通知全开），
  即今天的行为；以后调整默认值仍能到达从未设置过的项目。
- **未知键保留**：保存时只重写本版本认识的键，新版本写入的段或种类（或别的设置）原样保留，
  降级运行不会丢数据。`v` 记录格式版本。
- **读取合并默认**：`db.ParseProjectConfig` 是唯一读入口；空串、NULL、坏 JSON 都读成默认，
  某一项类型不对只影响该项。`db.Project.Notify(kind, channel)` 供服务端（IM 中继）询问。
- **写入一个函数**：`db.ApplyConfig(raw, patch)` 接受已校验的 `db.ConfigPatch`，合并后写回稀疏 JSON。
  `ConfigPatch.UnmarshalJSON` 是校验：未知的设置名、种类、渠道、或非布尔值都是 400，而不是静默忽略。
- **API**：`PATCH /api/v1/projects/{id}` 的 `config` 字段（`UpdateProjectRequest.Config`），
  与其他设置同一入口（`Service.UpdateProject`）、同一把项目设置锁、同一个保存事务。`ProjectView` 给响应补上
  `config`（生效值，不是稀疏原文），因此前端不需要知道默认值。`config` 是普通设置（`FieldSetting`）：进项目默认值
  （`PATCH /projects/defaults` 接受 `config`，新项目建立时复制一次），Fork 也会复制。默认值的响应同样补上生效的 `config`。
- **迁移**：`AutoMigrate` 加列 + 一次 `config_json = ''` 回填。没有数据迁移，旧项目读默认。

**为什么不加列**：每个开关一列会让 `projects` 行继续膨胀，且每加一项都要字段分类、
Fork/默认值决策、迁移。用户明确要求宽字段。宽字段仍满足 `config-storage.md` 的判据：
只属于一个项目、随项目读取、没有跨项目查询、没有独立运行时字段。需要索引或独立运行时
状态的（如 `schedules`）仍留在独立表。

**为什么不是文件**：这些是应用要校验、要按项目读取的设置，不是用户或 Claude Code 以文件为接口消费的内容。

**字段名**：列 `config_json`，Go `ConfigJSON`（`json:"-"`，原文不外泄），
API 视图 `Config *ProjectConfig`（`json:"config,omitempty"`）。指针是必要的：
项目事件的大量发布路径（删除、恢复、指令更新）发布的是原始行，不带 `config` 时
前端合并事件会保留旧值；值字段会以全 false 覆盖，等于悄悄关掉通知。

## 3 通知的 schema

**种类**（`db.NotificationKind`，按 UI 顺序）：

| 种类 | 含义 | 浏览器事件 | IM 事件 |
|---|---|---|---|
| `coordinator` | 协调者的回复结束了一轮 | 主线程 finished 且有新 reply | `Message` 的 `assistant` |
| `threads` | 线程一轮结束并留下报告 | 非主线程 finished 且有新报告 | `ThreadReply` 的普通报告、折叠的 `thread_update`（finished/github） |
| `needs_you` | 有提问、决策卡、线程等你输入 | `waiting`（非审批）、决策卡 | `NeedsUser` 的 `ask`、决策卡 |
| `permissions` | 权限请求/审批卡在等你 | `waiting` 且线程的 `wait_kind = approval` | `NeedsUser` 的 `approval`（含 `request_permission`） |
| `failures` | 一轮以错误结束 | `failed` | `Message` 的 `error`、`ThreadReply` / `thread_update` 的 failed |

**渠道**：`browser` 与 `im`，每个种类各一个开关。**默认全部开启**，两个渠道都是：
这就是设置出现之前每个项目的行为，已有项目行为不变。

**为什么按“种类 × 渠道”，而不是一个全局开关或只按渠道**：用户列的正是种类
（协调、线程、等你处理、权限），并且要求“浏览器通知和 imbot 等同”。两种渠道的使用场景不同：
人在电脑前时浏览器提醒够用，离开时只有 IM；同一个人可能只想在 IM 上收到“等你处理/权限”，
不想被每条线程报告打扰。每个格子独立，稀疏存储让以后新增种类时旧项目自动取该种类的默认。

**为什么“权限”单独一类**：审批卡（含 `request_permission`）在有些项目里远比提问频繁，
且往往只需要其中一种。浏览器端需要区分审批与提问：线程 JSON 增加派生字段
`wait_kind`（`approval` / `ask`，来自实时 pending requests，不落库，由 `Threads.Annotate` 填充），
避免前端为每次等待再发一次请求。混合等待时取最早的那个请求。

**为什么没有“线程启动/结束”**：今天没有这种通知；为了开关而新增一类从未触发的通知没有意义。
以后真要加，新增一种类即可，旧项目按默认值处理，无需迁移。

## 4 行为

- **浏览器**：`engine.projectNotifies(projectId, kind, channel)` 在投递时读取
  `projectListStore` 里的项目行。设置保存后 `onProjectsChanged()` 刷新列表，
  所以关掉某个格子对下一个事件立即生效，无需刷新页面。项目不在列表里（已删除）或无 config
  （旧服务端）按“全开”处理。原有的浏览器总开关（`localStorage` 的 `notifications`）
  与系统授权仍然是最外层闸门：项目设置只能在总开关之内更安静。
- **IM**：`relay.enqueueJob` 在任务入队前询问 `Project.Notify(kind, ChannelIM)`；
  关掉的种类根本不进队列，因此不会延迟补发，也不存在重放。
  项目读不到（已删除）时不发：它的聊天已经解绑。控制类消息
  （`settle` 的改写、文件、`/verbose` 的每一步、提案卡、建议）不是通知，不受开关影响。
- **不回溯**：引擎启动时对已有状态只做基线，从不补发；IM 队列不持久化，也不重放。
  关掉一个种类期间错过的事件，重新打开后不会补发。

## 5 UI

项目设置对话框新增独立的“通知”页（“基本”之后，用户要求单独一页）：每个种类一行，左侧名称与说明，
右侧两个开关列（浏览器 / IM 聊天）。只有项目已绑定 IM 聊天时才显示 IM 列，否则页脚说明
如何绑定。不用强调色；说明文字用主题的次要色。en / zh / ru 三语。这一页有自己的“保存”，
只提交 `config.notifications`。通知与自动化合并为一个“自动化”页（见下），页内的开关随同一个保存栏提交，
并和自动化一起属于项目默认值（“本页恢复为默认 / 存为默认”）。

## 6 后续可迁入 config 的设置（候选）

宽字段的设计目标就是这些：`format` 之类纯展示偏好、composer 的每项目行为、线程卡片显示的列、
GitHub 通知措辞、每项目的静音时段等。判断标准仍是 `config-storage.md` 的三问；
需要索引、跨项目查询或独立运行时更新的设置不进这里。迁入时在 `ProjectConfig` 加一段、
在 `ParseProjectConfig` 读取、在 `ConfigPatch` 校验，旧的列在同一个变更里读一次并迁移。

**已决定**：Fork 复制通知设置，项目默认值携带通知设置（`ConfigJSON` 为 `FieldSetting`）；
新项目建立时按默认值复制一次，之后互不影响。
`config` 里的另一项 `project_files`（允许从网页读取项目目录）是按项目授予的权限，不随 Fork、不进默认值：
Fork 和按默认值新建的项目由 `db.ConfigWithoutGrants` 把它关掉，`PATCH /projects/defaults` 提交它会 400。

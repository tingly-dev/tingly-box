# 协调者的线程状态工具（含卡片授权的 reopen）

> 状态：**已实施**（2026-12-12），同一分支上的实现。追踪：TEP-3151（[#3151](https://github.com/tingly-dev/tingly-box/issues/3151)）。
> 相关：[thread-lifecycle.md](thread-lifecycle.md)（状态机）、[proposal-cards.md](proposal-cards.md)（卡片与动作）、
> [automation-settings.md](automation-settings.md)（自动化设置）、[mcp-tools.md](mcp-tools.md)（工具表）、
> `.design/thread-cleanup.md`（归档/恢复/删除）。

## 1 问题

协调者能 `resolve_thread`，却没有任何重开入口：给已 resolved 的线程发消息得到
“the thread is resolved; reopen it first”，协调者无法照做，只能新开线程、丢掉原线程的分支、PR 和转录
（实例：#2774 之后去掉标题圆点）。同时 `resolve_thread` 的“只在用户要求时”只写在描述里，代码不检查。

重开也应当是用户看得见的选择：同一件事是否继续，取决于 PR 是否已合并、是否只差评审修改；
"接着原线程"和"重开一个新线程"是两种不同的产品决定。

## 2 设计

### 2.1 reopen_thread 存在，但被拦截

工具不直接重开。它发一张 **proposal 卡片**（与线程通过 `notify_coordinator` 请求新线程是同一套卡片和动作），
卡片上固定三个选择：

| 卡片上的动作 | 做什么 |
|---|---|
| **Reopen #N "标题"**（primary，card 作用域） | 重开该线程，并把卡片里的 message 发给它（含系统引用的用户原话） |
| **Use new**（item 作用域） | 启动卡片上提出的新线程（`new_thread` 必填，所以“从头开”永远可选）；选它等于放弃重开 |
| **Dismiss**（card 作用域） | 两个都不做：线程保持 resolved，新线程不启动 |

工具参数：`thread_id`、`new_thread`（**必填**，`{title, task}`，卡片上的“从头开”选项）、`message`（重开后发给线程的跟进）、`cite`（可选，用户原话）、
`reason`（可选，一行说明为什么适合继续）。

卡片载荷是 `ProposalCard` 新增的 `reopen` 字段：

```go
type ReopenOffer struct {
    ThreadID string; Seq int; Title string
    Message  string  // 重开后发给线程的内容（已带上系统引用）
    Reason   string
    Done      bool   // 已重开（用户点击或自动重开）
    Dismissed bool   // 用户忽略了这个提议
}
```

动作 `reopen` 走 `PerformCardAction` → `ReopenFromCard`：校验载荷、在卡片锁内重开、发送 message、
标记 `done`、把卡片上的新线程提议标为 declined、发布事件并触发 `OnCardSettled`。
`start`（Use new）则把 reopen 提议标为 declined。无论选哪个，卡片都只剩结果不再有按钮；重复点击是 no-op。

### 2.2 自动化：auto_reopen

项目设置新增开关 `auto_reopen`（Automation 标签页，默认关）：

- **关（默认）**：每次 `reopen_thread` 都发卡片，由用户选。
- **开**：直接重开并发送 message，不发卡片；线程里记一条 "Reopened by the coordinator."，
  工具结果说明是自动重开。

对应地，协调者提示词在每个回合的设置块里读到 auto-reopen 的状态。

### 2.3 resolve_thread 的授权落到代码

```
resolve_thread(thread_id, cite?)
  cite 给出（quoteUser 校验）        → 允许，任意状态；在跑的线程等于先停后关（结果里说明）
  cite 没有，且以下全部成立           → 允许（"handoff done"）
      线程在歇着（ready / idle），无后台任务
      记录里有 head == 本线程分支的 merged PR，且没有开着的 PR
      合并后没有新提交（origin 上读不出来也算不通过）
      没有未提交改动
  其他                               → 拒绝，错误里列出缺哪一项，并提示传 cite 或问用户
```

这是用户口头授权的保守子集：系统只验证能验证的事实；"用户没有后续需求"只能由 `cite` 表达。

### 2.4 归档线程：被指名时回答"已归档"

- `list_threads` 和协调者输入里的线程表都不含已归档线程（`visibleThreads`）。
- 按编号或 id 指名一个已归档线程时，所有协调者工具统一回答
  `thread #3 "标题" is archived: only the user can restore it, in Projects on the web`（`actionableThread`）。
  协调者可以告诉用户线程去哪了，但没有任何工具能操作它。

### 2.5 message_thread 遇到 resolved

仍然拒绝，提示改为：`the thread is resolved; call reopen_thread to continue it (it asks the user),
or start a new thread for new work`。

## 3 为什么不做一个 set_thread_status

一张卡片的动作集已经是"多个专用动作"的形态；再加一个模式选择器会让"哪些组合需要批准、哪些不允许、
错误怎么提示"全部压到一个枚举上。卡片按动作逐条出现，和网页上的 Resolve / Reopen / Restore 一一对应，
也更容易在一个地方（`PerformCardAction`）做校验。`mcp-tools.md` 的 Step 1 已有同样的结论。

## 4 工具一览（协调者）

| 工具 | 约束 |
|---|---|
| `stop_thread(thread_id, cite)` | `cite` 必填 |
| `resolve_thread(thread_id, cite?)` | 见 §2.3 |
| `reopen_thread(thread_id, new_thread, message?, cite?, reason?)` | 卡片授权（reopen / use new / dismiss）；`auto_reopen` 开时直接重开并发送 |
| `message_thread` | resolved 时提示 `reopen_thread` |
| `get_thread` / `list_threads` / `rename_thread` | 归档线程不可见；指名时回答"已归档" |
| 没有 archive / restore / delete | 归档和删除是用户在网页上管理磁盘的动作 |

## 5 需要知道的行为细节

- 重开保留分支、PR（Links）、转录、worktree；关闭时清空的工具授权与交还的 IM 绑定**不恢复**，
  线程需要时会重新请求。
- 卡片上的 message 会出现在卡片载荷里，用户点击前能看到将发给线程的内容。
- `new_thread` 必填，走与 `propose_threads` 相同的校验（仓库、分支名、重复），启动后与普通提议卡一致。
- 预算：协调者工具列表现在 16830 字节，`TestCoordinatorToolListStaysSmall` 的上限从 15500
  调到 17500（main 因 schedule 工具已升到 15500）。

## 6 测试

- `reopen_thread_test.go`：卡片授权、忽略、`new_thread` 备选、auto-reopen、已开线程、伪造 cite、
  已归档线程、`message_thread` 提示、`resolve_thread` 的 handoff 检查（缺哪项、带 cite 放行）。
- `reopen_card_api_test.go`：HTTP 卡片动作与 MCP/服务层同一行为。
- golden：工具表与调用输出；harness 的工具清单数量。
- 前端：卡片渲染与动作、Automation 开关、三语言文案。

# 决策卡的来源：每个回答都说明它答的是哪张卡

## 问题

协调者为 #2728 和 #2682 的冲突各发了一张决策卡，用户依次选了“我自己处理”“放弃 PR”。协调者收到的是两条普通用户消息，内容只有选项文字（`Choose` 有意不引用协调者写的问题，避免把它的措辞当成用户的话）。两张卡的选项完全相同，协调者无法判断哪条对应哪张卡、哪个线程，只能再发一张卡确认。按顺序配对也不可靠：用户可以先答后一张，IM 和网页也可以交错作答。

复现测试：`decision_source_test.go` 的 `TestTwoAnswersSayWhichCardAndThreadEachIsFor`（修复前，两条回答的信封都只有 `source/msg/at/trust`）。

## 设计

1. **卡片声明它关于什么**。`request_decision` 新增两个可选参数：`thread_id`（线程编号 `#3` 或 id 前缀，与其它线程工具一致，经 `findThread`）和 `number`（PR 或 issue 编号），以及 `repo`（`owner/name`，只在线程在多个仓库里有同一编号时需要：一个线程可能在另一个仓库用 gh 开了 PR，见 github-tools.md “Opened with gh”）。两者都不填时卡片照常可用。系统把编号所在仓库写进 `repo`，线程的链接分属多个仓库（或不在线程自己的仓库）时再写 `ref`（`owner/name#13`），卡片、IM 和关闭原因都用它称呼这个 PR；PR 合并/关闭只关闭同一仓库的卡，取代也只取代同一仓库（旧卡没有 `repo` 时按编号匹配）。系统负责解析和补全（`Coordinator.resolveSource`）：
   - `thread_id` 必须是本项目的工作线程（不能是协调者自己的主线程），否则报错 `no thread "…" in this project`。
   - 同时给了线程和编号：编号必须是该线程 links 里的 PR / issue，否则报错（卡片把它当作系统确认的事实展示，不能把线程和别人的 PR 配在一起）。
   - 只给了线程：如果它**恰好有一个** open 的 PR，补上该编号。
   - 只给了编号：如果**恰好一个**线程的 links 里有这个编号，补上该线程；有多个或没有就不补，不猜。
   - PR 还是 issue（`link_kind`）从线程的 links 读取（同一编号既有 PR 又有 issue 时——跨仓库才可能——算 PR）；不知道时显示为 `#N`。线程标题写进来源时压成一行，系统写的说明行经过 `escapeEnvelope`。
   - 线程在项目里的编号 `thread_seq` 和标题 `thread_title` 在发卡时取一份快照。payload 里的这些字段都由系统写入，模型传进来的会被覆盖。
2. **卡片上显示来源**。给用户看的地方都用项目内的线程编号称呼线程（`#12 Fix login`，与 IM 里 `threadTag`、`#12`、`/session 12` 一致），不用 id。网页卡片的**框外上方**显示一行灰色小字“关于 #12 <线程标题> · PR #2728”，可点击打开线程（编号和标题取线程的当前值，快照作为后备）；框内从“协调者 · 决定 · 时间”开始，接着是问题。这一行放在框外，和气泡上方的作者行（“协调者”）同一位置、同一字号：它说的是卡片指向哪里，不是卡片的内容（2026-12-15 用户认可；参考了 Claude Code 网页版的引用行，但只借“引用放在内容外面”这一点，卡片本身保持我们的样式）。IM 文字卡在问题下面加一行 `About #12 Fix login · PR #2728`；一个 chat 里有多张未答卡片、回复又不够明确时，列表的每一行也带上来源：`a3f9 · <问题> (#12 Fix login · PR #2728)`（四位代码规则沿用 #2692，未改）。
3. **回答带上系统写的来源头**。`Choose`（网页点击、IM 按钮、IM 文字/代码回复都走这里）仍然把**只有选项文字**的用户消息交给协调者，同时在这条消息的 payload 里记录 `answer: {card, question, thread_id, thread_seq, thread_title, number, link_kind, option}`。协调者实际收到的输入（`TestTwoAnswersSayWhichCardAndThreadEachIsFor` 逐字断言；`TestAConflictAnswerReachesItsOwnThread` 从协调者会话真实收到的 prompt 里取出并断言）是：

   ```
   <event source="im" msg="f2baae5e" at="…" kind="answer" card="c361e317" question="Resolve the conflicts of PR #2682?" thread="#2 Add export" id="5a580a6c" pr="2682" trust="principal">
   (System: answer to your decision card c361e317, about #2 Add export · PR #2682, "Resolve the conflicts of PR #2682?". The user picked option 3:)
   Drop the PR
   </event>
   ```

   来源出现两次：信封属性（给协调者调工具用的 `card`、`id`）和正文第一行由系统写的可读说明（模型最先读到的就是它）。用户的话仍是单独一行的选项文字；存储的消息内容（`Content`）也仍只是选项文字，所以 cite 引用、网页气泡里用户的话都不含系统措辞。trust 仍是 `principal`，`msg` 仍可被 `cite`。系统那一行经过 `escapeEnvelope`，属性值经过 `attrValue` 清洗，都不能伪造标签。
   - **网页**：回答气泡**上方**（气泡外，作者行的位置）有一行灰色小字“关于 #3 Retry budget in the SDK · PR #37”（与卡片上的来源行同一写法），由 payload 渲染（`TranscriptEntry.context`），不是用户输入的文字；没有来源的卡显示“回复：<问题>”。气泡里只有用户的话，系统写的说明不进气泡，也不落在气泡的灰底上。
   - **IM**：卡片被答后的改写/确认消息带来源：`Answered in a chat: #2 Add export · PR #2682 — Drop the PR`。
4. **转给线程时也带上问题**。协调者用 `message_thread` 带 `cite` 引用这条回答时，系统在引用的用户原话下面追加一行 `(the user's pick on the decision card "…", about #12 Fix login · PR #2728)`。单独一句“我自己处理”对线程没有意义，附上问题线程才知道答的是什么。这一行同样由系统写入（协调者写不出 `quoted by the system` 标记）。
5. **协调者提示词**：问题涉及某个线程或它的 PR 时传 `thread_id`（以及 `number`）；收到 `kind="answer"` 的用户事件，按信封里的 `card` 和 `id` 处理、转给对应线程并 cite 这条消息；连续几条回答各自对应各自的卡，不按顺序配对。`pr_conflicts` 的指令改为“用事件里的线程作为 thread_id、PR 作为 number”（`pr_conflicts` 只在项目打开“冲突通知协调者”时才来，见 thread-events.md §11）。协调者自己历史里的卡片记录也带上卡片 id 和来源：`(I asked the user, card ef56ab78 about #12 Fix login · PR #2728: …)`，与回答里的 `card` 对得上。

协调者的信封仍带 8 位 id（`id` 属性），与线程汇报、GitHub 事件的信封一致；`thread` 属性写成 `#12 Fix login`。自 #2749 起协调者的线程表写作 `#3 a1b2c3d4`，线程工具也接受 `#3`，所以协调者用编号或 id 都能直接转给线程。

## 没有做的

- 用户在网页聊天框里**用文字**回答卡片（不点按钮）仍是一条普通消息，不带来源头，系统也不自动关闭卡片（理由和替代做法见下文“卡片的生命周期” §5）。

## 测试

- `decision_source_test.go`：两张卡两条回答各自带对的 card/thread/PR（网页 + IM 来源）；只给 PR 编号找到线程；没有来源的卡也带 card 和 question；别的项目的线程、主线程被拒绝，未知编号不猜；cite 一条回答时线程收到问题；IM 纯文字 chat 里两张同问题的卡按来源列出、用代码作答后回答带对的来源。
- `links_conflicts_test.go` 的 `TestAConflictAnswerReachesItsOwnThread`：真实 MCP 路径的完整一轮：冲突 → 协调者带 `thread_id` 发卡 → 用户选择 → 协调者从信封读到 `kind="answer"` 和 `id` → `message_thread` + `cite` → 线程收到用户原话和问题。
- `tool_calls.golden` / `tool_list.golden` 已更新；`ConversationPane.test.tsx` 覆盖网页回答的来源行（在气泡外、气泡前），`DecisionCard.test.tsx` / `NeedsYouView.test.tsx` 覆盖卡片的来源行（在卡框外、卡框前，可点开线程）。

# 卡片的生命周期：最新的在前，过时的会关闭

## 问题

协调者对话顶栏显示“8 个决定等你回答”，其中大多数已经没有意义：用户在聊天框里用文字答了、直接告诉了线程而线程已经做了、卡片问的 PR 后来被 rebase / 合并 / 关闭了、或者协调者又就同一线程问了一张新卡。卡片只有“等待 → 被回答”一条路，协调者也没有撤回卡片的工具，所以卡片只增不减；顶栏列表还按最旧在前排，最可能要处理的那张在最下面。

## 现状（改动前）

- **存储**：卡片是协调者主线程里 `kind=decision` 的 `ThreadEvent`，payload 是 `Decision`（问题、选项、推荐、来源 `thread_id/number/…`，回答后写 `chosen` / `custom` / `auto`）。状态全在 payload 的 JSON 里，没有单独的列（`PendingDecision` 用 Go 判断，不走 SQL）。
- **发卡**：`request_decision` → `Coordinator.requestDecision` → `validate` + `resolveSource` → `ask`：写事件、`final`（IM relay 发卡）、`scheduleAutoAnswer`。
- **回答**：网页 `POST /threads/{id}/events/{eid}/choose`、IM 按钮/文字回复都走 `answerDecision`：在 `choosing` 锁下检查未答，写一条带 `answer` payload 的用户消息给协调者（`kind="answer"` 信封），更新卡片 payload，发布事件，`OnDecided` 让 IM 改写卡片。自动回答（`coordinator_auto_answer`）走同一条路径。
- **列表**：`GET /threads/{id}/decisions?pending=true` 读全部卡（`ListDecisionEvents`，按时间升序），过滤未答的。顶栏 `CoordinatorStatus` 把服务端列表和对话里已加载的卡按 id 合并（`mergeDecisions`），计数“N 个决定等你回答”，展开后渲染与对话里同一个 `DecisionCard`。卡片上的来源行链接到线程（`DecisionSource`），PR 编号只显示不链接。

## 设计

### 1. 状态

卡片多一种终态：**关闭**（未回答）。`Decision` 新增系统写的字段，模型传进来的在 `validate` 里清掉：

| 字段 | 含义 |
| --- | --- |
| `closed` | 关闭原因：`resolved` / `superseded` / `expired`（系统）、`withdrawn`（协调者）、`handled` / `dismissed`（用户） |
| `closed_note` | 原因的文字：PR 事件的说明（`PR #12 merged`）、协调者的理由 |
| `closed_at` | 关闭时间 |
| `superseded_by` | 取代它的新卡 id |
| `resolved_by` | 解决它的 PR 事件：`pr_merged` / `pr_closed` / `pr_conflicts_gone` |
| `pr_conflicts` | 发卡时它的 PR 在冲突中（取自线程 links 的 `merge_state`），冲突消失时关闭 |

“等待中” = 未回答且未关闭（`Decision.waiting()`；前端 `isOpenDecision`）。关闭和回答互斥、只发生一次：`closeDecision` 与 `answerDecision` 共用 `choosing` 锁，已答返回 `ErrDecided`，已关返回 `ErrDecisionClosed`（HTTP 409）。关闭会停掉这张卡的自动回答和过期计时器，发布事件更新，并经 `OnDecided` 让 IM 里的卡片改写成一句原因（`No longer waiting: PR #12 was merged.` 等，`msgcat` 的 `relay.decision.closed.*`），之后聊天里的“1”不再当作它的回答。**卡片从不删除**：关闭的卡留在对话里，选项变灰、没有按钮，题目下多一行“已关闭 · 已解决：PR #12 已合并”。

### 2. 排序：最新的在前

`GET /threads/{id}/decisions` 改为最新在前；前端 `mergeDecisions` 合并后按时间降序，并且只保留仍在等待的卡（对话里的副本优先：它最先收到卡片关闭的事件，服务端列表可能还没刷新）。顶栏列表即按此顺序。对话里卡片仍按时间线位置出现（那是对话历史，不重排）。

### 3. 自动关闭

- **PR 已了结**：`Coordinator.onPRChanges` 处理每个 PR 变化（包括不叫醒协调者的 quiet 变化）时先调用 `closeCardsForPR`：PR 合并或关闭 → 关闭所有关于这个编号、且线程是该线程或没有线程的等待卡（`resolved`，`resolved_by` = 事件）；冲突消失（`pr_conflicts_gone`）→ 只关闭 `pr_conflicts` 为真的卡。别的线程上同编号的 PR（另一个仓库）不动。只覆盖系统能观察到的 PR（`Links` 追踪的、线程自己开的 PR）；用户手动合并的也算，因为 links 刷新会读到合并状态。
- **被新卡取代**：`ask` 发出新卡后调用 `supersede`：同一线程（新卡给了编号时还要同一编号）的等待卡被关闭为 `superseded`，`superseded_by` 指向新卡；新卡没有线程只有编号时按编号匹配；两样都没有的卡不取代任何卡（没有依据说它问的是同一件事）。工具结果告诉协调者“It replaces your earlier card …”。注意：只给线程、不给编号、而线程又有多个 open PR 时（`resolveSource` 补不出编号），新卡会取代该线程的所有等待卡——同一线程同时有两件事要问时，协调者应带上 `number`。
- **过期**（可选）：项目设置 `decision_expiry_hours`（0 = 关，默认；最多 720）。等待超过这么久的卡关闭为 `expired`。计时器与自动回答共用 `autoTimers`（键 `expire:<id>`），所以暂停、归档、关机一起停；`RetimeAutoAnswers`（启动、设置变更、恢复时）按卡片年龄重新排。触发时重新读设置和卡片：设置变大则重排，已答/已关则不动。默认关，是因为过期不等于用户的决定；用户在项目设置“基本”页打开。

### 4. 手动清理

- **网页**：等待中的卡片右上角有“⋯”菜单（对话里和顶栏里都有）：“标记为已处理（已在聊天里回答或已办完）”→ `handled`；“忽略（不再需要）”→ `dismissed`。顶栏列表多于一张时，标题右侧有“忽略较早的（N）”：确认后保留最新一张，其余关闭为 `dismissed`。都走 `POST /threads/{id}/decisions/dismiss {ids, reason}`（已答/已关的跳过，返回实际关闭的卡）。
- **协调者**：新工具 `close_decision {card, reason}`，撤回它自己发的卡（`withdrawn`，理由显示在卡上）。按 [[mcp-tool-granularity]]：一个动词一个工具，不带 action/method 参数；`card` 接受历史里的 8 位 id 或前缀。已答的卡报错（回答有效），已关的返回“already closed”。
- **协调者知道发生了什么**：自己撤回、自己取代的，工具结果已说明；PR 了结的，它本来就会收到（或者按设置不收到）PR 事件；用户忽略或过期的不叫醒它，它在自己的历史里看到卡片描述带上 `closed, dismissed by the user …` 之类（`Decision.closedText`），关闭的卡不再标 `recommended`。提示词新增一条：卡片在用户回答前一直开着，变得没意义就用 `close_decision` 关；就同一线程和 PR 发新卡会自动关掉旧卡；被用户忽略/标记已处理的卡不是回答，不要按它的推荐行事。

### 5. 用户在聊天里用文字回答：不猜，给轻量操作

一条在卡片之后的用户消息是否在回答某张卡，系统判断不了：用户可能在聊别的事，可能同时有几张卡，可能是部分回答。猜错的代价不对称——把一张还需要回答的卡关掉，用户就看不到它了。所以系统不自动关闭，而是给两条轻量的路：

1. **协调者**读得懂那条消息：它看到用户用文字回答了某张卡，就调用 `close_decision`（理由如 “answered in the chat”）。这是提示词里列出的第一种情形。
2. **用户**自己点“⋯ → 标记为已处理”，一步完成。

### 6. 历史

回答和关闭都只改 payload，事件留在原处；`GET /threads/{id}/decisions`（不带 `pending`）返回全部卡及其终态。对话里的卡显示最终状态：已选项打勾 / 自己的回答 / 已自动回答 / 已关闭及原因。

## 测试

- `decision_close_test.go`：新卡取代同线程同 PR 的旧卡（另一 PR、无来源的卡不受影响；无编号的新卡取代该线程全部等待卡；工具结果和历史都说明）；PR 合并/关闭关掉关于它的卡（别的线程同编号的不动）；冲突消失只关冲突卡；过期（默认关、打开后关闭超龄卡、年轻的卡不动、卡仍在）；用户 handled / dismissed（已答、已关的跳过，关闭的卡不再接受回答，非法 reason 报错）；`close_decision`（缺理由、找不到、成功、重复、已答）。
- `decision_im_test.go` 的 `TestAClosedDecisionIsRestatedInChats`：关闭后 IM 改写卡片并不再等待回答。
- `internal/server/decisions_api_test.go` 的 `TestDecisionsNewestFirstAndDismiss`：列表最新在前；dismiss 接口；关闭的卡不再 pending 但保留；关闭的卡 choose 返回 409；非法 reason 400。
- 前端：`decision.test.ts`（合并后最新在前、对话里已关闭的卡即使服务端列表过时也不显示、关闭原因文案）、`DecisionCard.test.tsx`（关闭态无按钮、无菜单、显示原因；已答卡无菜单）、`CoordinatorStatus.test.tsx`（列表顺序、单卡菜单“标记为已处理”、“忽略较早的”确认后只关较早的卡）。
- `tool_list.golden` / `tool_calls.golden`、`TestToolsOfEachScope`、`TestCoordinatorSessionIsOfferedTheWholeToolTable` 加入 `close_decision`。

# 卡片也出现在它所关于的线程里

## 问题

决策卡只出现在协调者对话和顶栏里。用户在线程里工作，协调者问的正是这个线程的事（`thread_id` 指向它），却要离开线程去协调者那里回答。

## 设计

1. **一张卡，一份状态**。卡片仍然只是协调者主线程里的 `kind=decision` 事件，不复制到线程。`GET /threads/{id}/decisions` 在工作线程上返回本项目协调者关于它的卡（payload 的 `thread_id` 等于它；最新在前；`pending=true` 同样适用），在主线程上照旧返回它自己发的全部卡。没有 `thread_id` 的卡（关于整个项目）只在协调者那里出现。
2. **回答走同一条路**。线程里的卡点选项、写自己的回答、“⋯ → 标记为已处理 / 忽略”，都调用协调者的 `POST /threads/{main}/events/{eid}/choose` 和 `POST /threads/{main}/decisions/dismiss`，和协调者对话里的卡同一个处理函数。协调者收到的仍是同一条 `kind="answer"` 事件；线程不收到任何消息（`TestAThreadReadsTheCardsAboutIt` 断言线程事件数不变）。已答/已关的卡再答返回 409，所以两处不会各答一次。
3. **在线程里放在哪：和协调者对话里一样，在正常的上下文里**。卡片按提问的时间插入线程的 transcript（`withDecisions`），所有状态都显示：等待中可直接作答，答完显示所选项，关闭显示原因。不另外钉在输入框上方（用户的决定：这张卡在线程里应该和在协调者里一样，就在对话上下文中；钉一份会让同一张卡在一屏出现两次、还挤占线程的对话高度）。已加载页之前的卡等“加载更早的消息”时再出现，不堆在顶部。线程里的卡标题写“协调者需要你来决定”（线程对话里要说明是谁在问），来源行里线程自己的名字不是链接。
4. **同步**：卡片的每次变化（发卡、回答、关闭、被取代、自动回答）都以主线程的 `thread_event` 发布；页面除了更新协调者对话和顶栏，还把关于当前打开线程的卡更新进线程视图（`upsertDecisionAbout`）。打开线程、断线重连时读一次 `GET /threads/{thread}/decisions`，所以重新加载后状态正确。
5. **自动回答只看协调者的设置**：线程自己的自动回答（#3060，管线程自己的审批和提问）不会回答协调者关于它的卡；卡片的自动回答只由项目的“协调者自动回答”决定，和协调者视图里一样。协调者自动回答后，线程里看到的是同一张卡，同样显示“已自动回答”（`TestAThreadsAutoAnswerLeavesTheCoordinatorsCardAboutIt`、`ThreadPanel.decisions.test.tsx`）。
5. **计数不重复**：卡片不改变线程的状态——线程不会因为一张卡变成“等你处理”，所以“N 个等你处理”（按线程状态计）和“N 个决定等你回答”（按卡片计）各数各的，同一张卡只算一次（测试同上，断言线程状态仍为 idle）。

## 测试

- `internal/server/decisions_api_test.go` 的 `TestAThreadReadsTheCardsAboutIt`：线程只读到关于自己的卡（别的线程的、整个项目的不在）、最新在前、是协调者的原事件；从线程视图作答走协调者 choose，协调者恰好收到一条 answer，线程没有新事件；再答 409；pending 与重新读取都看到已答；线程状态不变。
- 前端 `decision.test.ts`（按时间插入、已加载页之前的卡不插、流更新/新增/忽略别的线程与无线程的卡）、`ThreadPanel.decisions.test.tsx`（对话里按时间出现且只出现一次、选项与“标记为已处理”走决策处理函数而不是 `send`、答完显示所选项、关闭显示原因）。

# 卡片的头：谁在问、要你做什么、会不会自动回答

用户提出（2026-12-10）：卡片上的“需要你来决定”没说清是谁在问；“在问你”对应英文的 ask，中文应写成“请你回答”。等你处理的三种卡统一用一行头（`transcript/CardHeader`）：

| 卡 | 中文 | 英文 |
| --- | --- | --- |
| 协调者的决策卡 | 协调者 · 请你决定 | Coordinator · Decision |
| 线程的审批 | #66 · 请你批准（在线程里：本线程 · 请你批准） | #66 · Approval（This thread · Approval） |
| 线程的提问 | #66 · 请你回答（在线程里：本线程 · 请你回答） | #66 · Ask（This thread · Ask） |

- **关于什么**：决策卡第二行仍是来源，“关于 #66 <标题> · PR #214”（在它所关于的线程里写“关于本线程 · PR #214”，不链接自己）。没有把来源挤进头里：标题一长，头在顶栏的窄卡片里会被截断，来源恰恰是最需要看全的部分。
- **右侧：会不会自动回答，按谁的设置**（悬停说明）。决策卡只看项目的“协调者自动回答”（`decisionAutoAt` 按服务端 `autoAnswerDeadline` 计算：off/未知值、设置打开前发出的卡都显示“不会自动回答”，否则“HH:MM 自动选推荐项”）；线程的提问看线程自己的设置（服务端给的 `auto_at`，“HH:MM 前没回答，将按“…”继续”）；审批永远“不会自动批准”（线程的自动回答只回答提问）。卡片答完或关闭后右侧不再显示。时间按界面语言格式化。
- **已答**：决策卡的标记改为“已由协调者自动回答”；线程提问的答复行写“已由线程按推荐答案自动回答”。
- **什么时候问的**（用户提出，2026-12-12：卡片没有时间，看不出是什么时候的、能不能忽略）：头的“谁 · 要你做什么”后接“· 5 分钟前”，同一行，灰色小字（`fontSizes.sm`、`text.secondary`，与消息的悬停时间同样式，不加强调色）。24 小时内用相对时间（`timeAgo`），更早用转录分隔线的“日期 · 时刻”（`dayLabel` + `clockLabel`，如“昨天 · 14:30”），悬停是完整日期时间（`fullLabel`），都按界面语言由 `Intl` 格式化，没有新文案。每分钟重绘一次，开着的页面不会一直停在“刚刚”；服务端时间略超前的卡读作“现在”。时间取自已有字段：决策卡与提议卡用事件的 `created_at`（对话里是条目的 `timestamp`），审批与提问用请求条目的 `timestamp`，不需要改 API。提议卡（`SuggestionsCard`）的头不是 `CardHeader`，时间放在它标题行的右侧，用同一个 `CardTime`。对话、“等你处理”、线程页三处是同一组卡，所以处处一样。
  - 窄卡（“等你处理”栏）一行放不下时：时间始终完整，右侧的自动回答说明先让出宽度，“谁 · 什么”再省略；头这一行不撑宽卡片。
  - 为什么相对时间而不是时刻：用户要判断的是“这张卡多旧、还要不要管”，“3 小时前”直接回答；跨天后相对时间（“2 天前”）反而要心算，改用日期。
- **#66 从哪来**：卡片在线程之外显示时（概览里线程卡片的请求弹层），由 `TranscriptHostProvider` 的 `asker` 给出线程编号；线程自己的视图不传，显示“本线程”。

测试：`transcript/CardHeader.test.tsx`（审批/提问的头、`asker`、自动回答说明、创建时间与 `cardTimeLabel`）、`NeedsYouView.test.tsx`（三类卡的时间与悬停）、`DecisionCard.test.tsx`（协调者视图的头、来源链接、按协调者设置的说明、已自动回答）、`ThreadPanel.decisions.test.tsx`（线程里“关于本线程”、线程自己设为 now 时仍按协调者设置显示、答完不显示）、`decision.test.ts`（`decisionAutoAt` 与服务端一致）。截图：`pr-assets/pr3112/headers/`。

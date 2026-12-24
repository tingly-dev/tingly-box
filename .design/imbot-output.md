# ImBot 输出预估 — Predicted Per-Platform Chat Output, and the Noise Problem

> 范围：Remote 经 ImBot 发送的消息、平台能力差异及降噪决定。
> 状态：重复权限确认已去除、`[RESULT]` 已纳入 quiet mode、Discord/Slack
> 错误按钮能力声明已移除，文字降级已恢复。真正按钮与 Restate 支持仍待实现。
> 配套图独立见 [`imbot-output.pencil.md`](./imbot-output.pencil.md)；
> 资源授权见 `bot-capability-access-control.md`，生命周期见 `imbot-sync.md`。

## 1. 当前结论

Processing 与 Task-done 仍是独立结构性消息；工具输出已有聚合，长任务仍可能刷屏。
权限确认不再额外重复发送，quiet mode 可以抑制 `[RESULT]`。Telegram、Feishu、Lark
支持原地改写提示；Discord/Slack 目前不渲染按钮，也不支持 Restate，但会像 DingTalk
一样提供文字回复说明。缺少编辑能力不等于存在可误点的残留按钮。

§3–§4 保留修复前的推演与问题排序，用于解释 §7 的决定；当前能力以 §6 为准。

## 2. 两条产出消息的路径

Remote 里能往 IM 发消息的代码只有两条源头，二者共用同一个 `imbot.Bot.SendMessage`/`imchannel.Channel`，但触发方式和内容完全不同：

- **Flow A — notify（hook 驱动，claude_code scenario plugin）**
  `remote/scenario/builtin/claudecode/plugin.go`。适用于用户在自己终端/无人值守跑 Claude Code、配置了 hook 把事件 POST 到 `/tingly/:scenario/notify` 的场景（"旁观模式"）。`PostToolUse` → "Tool call finished: X"，`Stop` → 最后一句话（截断到 240 字）或 "Task completed"，`Notification` → 原样转发或 "Needs attention"（`plugin.go:355-375`）。**每个 hook 事件都是一条新消息**，`imchannel.Channel.Send`（`imchannel.go:90-108`）从不编辑、不聚合。
- **Flow B — chat control（`@cc` via remote_agent，BotHandler → ClaudeCodeExecutor → streamingMessageHandler）**
  这是日常使用 Remote 的主路径：用户在聊天里 `@cc <任务>`，tingly-box 直接托管 Claude Code 进程并把每个 `claude.Message` 渲染成聊天消息（`remote/control/remoteagent/stream.go`）。本文下面的"典型输出"以这条路径为主，因为它是绝大多数用户实际感知到的"输出"。

两条路径都不做跨消息合并，也都不知道对方的存在——同一个 chat 里同时开着 notify 绑定和 `@cc` 时，两条路径会各自往同一个聊天窗口发消息，互不去重。

## 3. 修复前推演：一次典型 `@cc` 任务长什么样（历史）

以"改一个文件、跑一次工具调用、给出一句话结论"这种最简单的任务为例，按代码逐条还原实际会发送的消息（每一条都是**独立的物理消息**，除非标注"原地编辑"）：

1. `⏳ CC: Processing new session...`
   `───────────────`
   `💬 @cc`
   `📁 project-name`
   —— `executor_claude.go:90-97`，`BuildFooter`（`output.go:65-83`）。每轮固定发送。

2.（如果这轮触发了权限确认）弹出按钮消息 `🔐 Tool Permission Request / Tool: \`Bash\`` + [✅ Allow][❌ Deny][🔄 Always] —— `imprompter.go:396-435`。用户点按钮或回复文字后：
   - **在 Telegram / Feishu 上**：原消息被 `Restate` 原地改成 `... \n\n✅ *Approved*`，按钮消失（`imprompter.go:522-542`）。
   - **在其余 7 个平台上**：`RestateOrIgnore` 直接返回 false，退化成"再发一条新消息"，而**原来的按钮消息不会消失，永久留在聊天记录里，按钮仍可点击**（`core/restate.go:59-75`，见下节明细）。
   - **无论哪个平台**，还会**再多发一条**独立的确认消息：`✅ Allow · for tool: \`Bash\`` —— 这条来自 `remote/control/bot/prompt_reply.go:208`（`HandlePromptCallback`）/ `prompt_reply.go:276`（`HandlePromptTextReply`），和上面 `editPromptToResult` 是两处完全独立的代码，**永远同时触发，是一个稳定复现的重复消息 bug，和平台无关**。

3. 工具调用聚合消息，如 `🔧 3 tool call(s)\n• 🔧 Edit src/foo.go\n• ↳ ok\n• 🔧 Bash go test ./...\n…(+1 more)`（quiet 模式）或逐行展开（verbose 模式）—— `stream.go:198-364`。这是已经做了缓冲聚合的部分（见第 5 节），但缓冲区在遇到下一条"有文本"的消息时就会 flush，长任务里仍会拆成好几条。

4. 助手文字回复本身，例如 `已经把 foo.go 改好了，测试通过。` —— 单独一条。

5. `[RESULT] SUCCESS`
   `Duration: 4231ms (API: 3900ms)`
   `Cost: $0.0142`
   `Tokens: 812 in, 305 out`
   —— `render/formatter.go:366-420`。**这条固定发送，quiet 模式下也不例外**（`stream.go:257-263` 的过滤白名单里 `msgType == "result"` 直接放行）。用的是 `[SYSTEM]` `[RESULT]` `[SUBAGENT]` `[UNKNOWN]` `[STREAM] +JSON:...` 这种日志/调试风格的方括号标签，和同一个包里 `output.go` 已经定义好的 `✅ ❌ 🔧 💭` 图标体系完全不是一套东西——`render.TextFormatter` 没有复用 `remoteagent` 的图标常量。

6. `✅ Task done. Continue or /help.`
   `───────────────`
   `💬 @cc`
   `📁 project-name`
   + [🗑 Clear][📁 CD][🔧 Project] 按钮 —— `executor_claude.go:236,384-397`。同样固定发送。

**结果：一个 0 次权限确认、0 个额外工具调用之外的最简单任务，最少也是 4 条消息**（Processing → 回复 → [RESULT] → Task done）；真实的多步编码任务轻松做到 8–15+ 条，且第 1 条和第 6 条把同样的"分隔线 + agent 图标 + 项目路径"footer 在几秒内重复打印了两遍。

## 4. 修复前问题排序（历史，解决状态见 §7）

1. **结构性消息是固定成本，与任务内容无关**：Processing 横幅 + [RESULT] 统计块 + Task-done 卡片，三条消息不随任务简单/复杂而增减，简单任务里占比反而最高。
2. **`[RESULT]` 调试风格输出**：`[SYSTEM]` `[RESULT]` `[SUBAGENT]` `[UNKNOWN]` 这类方括号标签是给人 debug 用的格式，直接进了终端用户的聊天窗口；且这条消息不受 quiet mode 控制，用户关不掉。
3. **权限确认重复发送两次**，在全部平台上稳定复现（第 3 节第 2 条），是一个可以独立修的 bug，不需要等"要不要优化"的大决策。
4. **（更正）真正没有 `Restate` 的只有 Discord / Slack / DingTalk / Weixin / WeCom / WhatsApp**：`imbot.MessageRestater` 由 `telegram`、`feishu`、内部测试用的 `tingly` 实现；`lark.Bot` 用 Go 的接口方法提升（embeds `*feishu.Bot`）**继承了** `Restate`，所以字面 `grep -rl Restate imbot/platform/` 找不到 `lark.go` 并不代表 Lark 没有这个能力——上一版文档把 Lark 也算进"没有"是错的。对确实没有的这 6 个平台，进度消息、权限按钮消息一旦发出就永远留在聊天记录里，越用越长，失效的按钮还留在那里可以误触。
5. **（更正，比原文严重）Discord / Slack 的按钮能力是声明与实现脱节，不是"没有编辑能力"这么简单**：`core/platforms.go` 给两者都声明了交互 feature（`components`/`blockKit`），`SupportsInteraction()` 因此判 true，`imprompter.go` 就既不渲染文字兜底说明（`buildTextPermissionInstructions`/`buildTextSelectionInstructions` 只在 `!supportsKeyboard` 时才追加），也指望平台把 `opts.Actions` 渲染成按钮——但 `imbot/platform/discord/discord.go`、`imbot/platform/slack/slack.go` 的 `SendMessage`/`sendText` 从未读取过 `opts.Actions`（`grep -rn "opts\.Actions\|\.Actions\b" imbot/platform/{discord,slack}/*.go` 零匹配），**按钮从来没有渲染过**。结果是：Discord/Slack 上的权限确认 / `AskUserQuestion` 提示今天发出去就是一段光秃秃的文字，既没有按钮可点，也没有"回复 y/n/数字"的说明——用户实际上**看不出怎么回复**，直到会话超时按默认策略处理。这是一个功能性 bug，不是噪声/体验优化问题。
6. **DingTalk / Weixin / WeCom / WhatsApp 反而是"诚实"的一档**：`core/platforms.go` 对这 4 个平台没有声明任何交互 feature（DingTalk `Features` 里没有、Weixin 走默认空能力表、WeCom 只有 `"streaming"`、WhatsApp 没有），`SupportsInteraction()` 正确判 false，`imprompter.go` 正确追加"编号列表 + 回复数字"的文字兜底说明（`imprompter.go:474-514`）。比按钮更占屏幕、要求手动输入，但**至少用户知道该怎么回复**——好于 Discord/Slack 现在的状态。
7. **低 TextLimit 平台会被动二次拆条**：Discord 2000 字符、DingTalk/WeCom/WhatsApp ~4000 字符（`core/platforms.go`），`BaseBot.ChunkText()` 会把超长的 verbose 工具聚合块（最多 20 行才 flush，见 `toolBufferFlushThreshold`）或长回复自动切成 2+ 条，进一步增加消息数。
8. **verbose 默认开启**：`GetVerbose`（`handler_verbose.go:10-31`）里 `h.botSetting.Verbose == nil || *h.botSetting.Verbose` —— 没显式设置就是 true。目前只有 Weixin 通过 `PlatformBehavior.SuppressVerbose` 被强制静音（因为它的回复要绑定 `context_token`，多发根本会失败/错位，这是能力限制不是产品选择），WeCom 在能力上和 Weixin 几乎一样窄（`Features: ["streaming"]`，没有交互按钮）却没有拿到同样的 `SuppressVerbose`，是一个不对称的遗漏。

## 5. 已经存在的缓解措施（不是从零开始）

为避免这份文档显得"通篇都是问题"，值得明确记录当前代码里已经做对的部分，后续优化应该在这些基础上做增量：

- `streamingMessageHandler` 已经把 tool_use/tool_result 缓冲聚合成一条消息，而不是每个工具调用发一条（`stream.go:198-211, 302-327`），quiet 模式下还会把聚合结果压缩成"N 个工具调用 + 前 3 个预览 + (+N more)"（`stream.go:341-364`）。
- quiet/verbose 是逐 chat 可配置的（`chatStore` 里的 `Chat.Verbose`），不是全局唯一开关。
- 权限确认在 Telegram / Feishu（以及继承 Feishu 实现的 Lark）上已经用 `Restate` 做了"原地改写、按钮消失"，而不是无脑发新消息——`AsRestater` 这层抽象本身设计得很干净（`core/restate.go` 的注释写得很清楚：表达意图而非机制），只是目前只有三个平台接了。
- `api_retry`/`rate_limit` 这类瞬时失败通知，即使在 quiet 模式下也会保留（`isRetryNotice`，`stream.go:269-278`），这是刻意的、合理的例外，不是噪声。
- Weixin 的 `SuppressVerbose` 已经证明"按平台能力强制降噪，而不是留给用户/运营去配置"这个方向是可行的、已经在生产里跑着的模式（呼应 `.design/ux-principles.md` #6 合理默认值优于多一个开关）。

## 6. 分平台能力矩阵与预估体验

`SupportsInteraction()` 来自 `core/platforms.go` 的能力声明，按钮渲染还需平台实现。Discord/Slack 的错误声明已删除（`ae04e93`），当前返回 false 并走文字降级；真正按钮与回调仍未实现。判定方法：`grep -rn "opts\.Actions\|\.Actions\b" imbot/platform/<name>/*.go`（排除 `_test.go`）。

| Platform | 声明支持交互 `SupportsInteraction()` | 按钮实际渲染 | 编辑/撤下 `MessageRestater` | TextLimit | 预估体验 |
|---|---|---|---|---|---|
| Telegram | ✅ inlineKeyboards | ✅ | ✅ 原生编辑 | 4096 | 相对最好：权限卡片会原地收起；但 Processing / 工具聚合 / [RESULT] / Task-done 仍然是几条独立消息，长任务照样刷屏 |
| Feishu | ✅ interactiveCards | ✅ | ✅ 卡片可 patch | 40000 | 和 Telegram 一样，权限卡片体验最好；其余消息仍不合并 |
| Lark | ✅ interactiveCards | ✅（继承自 Feishu，`lark.Bot` 内嵌 `*feishu.Bot`） | ✅ **继承自 Feishu**（上一版文档写错，见 §4 第 4 条更正） | 40000 | 和 Feishu 体验一致，`lark.go` 本身只覆盖 `PlatformInfo`/`GetWebhookURL`，其余方法（含 `Restate`）全部走方法提升 |
| Discord | ❌ 声明已修正 | ❌ 未实现 components | ❌ | 2000 | 编号/文字回复说明已恢复；仍无按钮及原地编辑，长消息会拆条 |
| Slack | ❌ 声明已修正 | ❌ 未实现 Block Kit | ❌ | 40000 | 与 Discord 一样文字降级；不再属于“没有回复说明”的状态 |
| DingTalk | ❌ 无按钮 feature（声明正确） | ❌（符合声明） | ❌ | 4000 | 权限/问答正确退化成编号文字列表，要求手动回复数字；限额低 |
| Weixin | ❌（默认能力表，`Features: []`，声明正确） | ❌（符合声明） | ❌ | 默认（未声明，走保守默认） | 已被 `SuppressVerbose` 强制静音，是体验最差但也是唯一被"主动治理"过的平台；权限仍是文字列表；`context_token` 耦合使 notify 类主动消息更脆弱（回复不在同一上下文里会直接失败） |
| WeCom | ❌（`Features: ["streaming"]`，声明正确） | ❌（符合声明） | ❌ | 4000 | 能力和 Weixin 接近，但**没有**拿到 `SuppressVerbose`——目前会把完整的 verbose 消息流（含文字降级的权限请求）怼过去，预计是体验最差的平台 |
| WhatsApp | ❌（声明正确） | ❌（符合声明） | ❌ | 4096 | 同 DingTalk：按钮全部退化成文字编号列表，但至少可用 |
| Tingly（内部测试） | ✅ 全部 | ✅ | ✅ | 65536 | 仅供测试，不面向真实用户 |

## 7. 优化决定与剩余工作（逐项标注实施状态）

按"改动成本 vs. 收益"粗排，不代表最终优先级：

1. ~~去掉权限确认的重复发送~~ **已实现**（commit `c4e2bbf`）。
2. ~~`[RESULT]` 统计块纳入 quiet mode~~ **已实现**（commit `0f53c29`）；方括号调试风格（`[SYSTEM]`/`[RESULT]`/`[SUBAGENT]`/`[UNKNOWN]`）本身还没改，`render.TextFormatter` 仍未复用 `output.go` 的图标常量——留作后续。
3. **合并/精简结构性消息**：Processing 横幅 + Task-done 卡片各带一份 footer，能否把 Processing 横幅在支持 `Restate` 的平台（Telegram/Feishu/Lark）上直接原地改写成 Task-done 卡片，而不是分开发两条；不支持 `Restate` 的平台再退化成两条。这样"编辑能力强的平台体验更干净"能自然形成分层，而不是所有平台都按最低能力对齐。
4. **verbose 默认值按平台能力收敛，而不是按平台白名单强制关闭**：现状是"Weixin 特例静音，其余全部默认 verbose=true"，更一致的做法是让默认值跟着 `SupportsInteraction()`/`TextLimit` 这类已有能力信号走（例如：无按钮能力的平台默认 quiet，因为它们每条消息的相对噪声成本更高），WeCom 至少应该先补上和 Weixin 一致的 `SuppressVerbose`（这是个能力事实，不是产品选择，可以直接修，参考第 4 节第 8 条）。
5. **（更正）补齐 `Restate` 到 Discord / Slack**：Lark 已经有 `Restate`（继承自 Feishu），**不需要**额外实现，上一版文档把它也列进"待补齐"是错的。Discord/Slack 才是真正缺的两个，但缺的不只是 `Restate`——它们连按钮渲染和按钮点击的入站回调都没有（第 4 节第 5 条），"补 `Restate`" 这个提法本身预设了按钮已经存在，实际上要做的是三件事叠在一起的更大工作：① 把 `core.ActionSet` 渲染成 Discord message components / Slack Block Kit 按钮，② 接入站的 `InteractionCreate`（Discord）/ `interactive_message` 回调（Slack）事件，翻译成现有的 `payload`/`callback_data` 机制，③ 再实现 `Restate`。三者环环相扣，不能只做第③步；工作量和一个新平台接入接近，不是"小改动"，**本轮未做**，留作单独排期。**最小修复已实现**（commit `ae04e93`）：把 `core/platforms.go` 里 Discord/Slack 的 `Features` 去掉 `components`/`blockKit`，`SupportsInteraction()` 如实返回 false——权限确认/多选题现在会正确退化成 DingTalk 同款的文字兜底说明，"用户完全不知道怎么回复"的功能性 bug 已解决；真正的按钮支持仍是待办。
6. ~~DingTalk/Weixin/WeCom/WhatsApp（现在也包括 Discord/Slack）的文字降级问答~~ **部分已实现**（commit `d252666`）：回复说明现在放在消息最前面而不是最后——窄预览通知（微信这类平台的推送预览通常只截取开头几个字）之前会把说明截没了，现在不会。顺带修了 `AskUserQuestion` 的文字兜底会把问题/选项渲染两遍、结尾永远显示"Click a button below to select"（明明没有按钮）的问题——两个原因都是同一处代码（`imprompter.go` 在 `buildPromptText` 之后再 `append` 一段独立拼出来的说明）造成的，现在每个 `ToolPromptBuilder.BuildPrompt(req, supportsKeyboard)` 自己一次性拼完，不再有拼接两次的地方。**没做的**：回复内容无法识别时目前是静默 `return false`，交给下游当成普通聊天消息处理（不会给用户任何反馈，也可能被当成发给 agent 的新消息）。要不要在这种情况下改成"claim 消息 + 提示重试"，涉及一个需要产品判断的取舍——会改变"权限确认挂起时，用户还能在同一个 chat 里正常说话"这条现有行为，所以没有直接改，见 §8。
7. **长回复拆条而不是拒发**（2026-12-24 决定并实现）：平台发送统一"先拆后验"——`BaseBot.SplitText` 先按 `TextLimit` 拆条，再逐条 `ValidateTextLength`。之前 Slack/Discord/DingTalk/WhatsApp 先对整段校验，超长回复直接 `MESSAGE_TOO_LONG`，拆条代码从没跑到。拆条（`core/chunk.go`）的硬约束是**每条都不超限**：旧实现为了不切开代码块会把一条延长到上限的 150%，结果那条本身过不了校验（Telegram 上出现过）。现在落在围栏代码块里时，本条末尾补 ```` ``` ````，下一条用原围栏行（含语言，如 ```` ```go ````）重开，每条单独渲染正确；行内代码则尽量在反引号前断开。Telegram 的 markdown 先转成 entities 再拆（`markdown.SplitEntities`），跨条的 entity 按条裁剪、重算偏移，旧实现把整段的 entities 原样附到每一条上。**未覆盖**：WeCom（4000）和 Feishu/Lark（40000）的 `sendText` 仍是整段校验、不拆条——WeCom 的流式回复按 context token 回同一个请求，连发多条的语义未核实；Feishu 卡片/富文本上限高，实际很少碰到。

## 8. 待决策的问题

- ~~第 7 节第 1 条（重复确认消息）建议直接当 bug 修~~ 已按此原则处理并实现。
- `[RESULT]` 统计块是否要默认隐藏：这涉及"技术用户想看 cost/tokens" vs "普通用户觉得是噪声"的取舍，可能需要一个用户可见的开关，而不是完全去掉（呼应 ux-principles #6：默认值要选对，但"合理默认值优于多一个开关"不代表永远不能有开关，只是默认值要选对）。已按"默认隐藏，verbose 下仍可见"实现（commit `0f53c29`），如果需要一个和 verbose 分开的、更细的开关（例如"quiet 但仍想看 cost"），目前还没有。
- **无法识别的文字回复要不要 claim 并提示重试**（第 7 节第 6 条遗留）：现状是静默放行给下游当普通聊天处理。改成"claim + 提示"能让用户不再对着一段回复了没反应的 prompt 干等，但会改变"权限确认挂起时，用户仍可在同一个 chat 里正常说话/切换 agent"这条现有行为——`prompt_reply.go` 已经对 `@cc`/`@tb`/`/cc`/`/tb`/`/mock` 这类 handoff 命令显式放行，说明"挂起时仍可做别的事"是刻意保留的能力，不是疏漏。这个需要先确认：是否所有其他文字都应该被视为"这是在回答"，还是要留一个逃生舱（比如仍然放行、只是额外发一条不 claim 的提示）——不是纯技术判断，等确认方向再动。
- **（更正后的根因）消息层完全没有"这条消息是哪个 session/service 发出去的"这个关联，不是 pending-request 排序这一处小问题**。第一版记录只写到"`pendingRequests` 是 map、取 `[0]` 不保证是最新"，用户指出这只是症状——根因是**关联关系从消息发送这一层就不完整**，往下追了一遍，证据如下：
  1. **发送本身不携带身份**：`imbot.SendMessageOptions` / `SendResult`（`imbot/core/bot.go:52-90`）没有任何字段能装 session_id / request_id / agent type——`ReplyTo`/`ThreadID` 是平台层的回复/话题定位，不是身份；`Metadata` 是通用透传字段，但没有任何调用方真的把身份塞进去。
  2. **session 的消息记录只有单向**：`SessionMgr.AppendMessage` 唯一的生产调用点在 `executor_claude.go:74`，只记 inbound 的用户消息；助手的流式回复（`stream.go` 的 `sendMessage`）直接调 `bot.SendMessage`，从不写回 session。连"完成"事件本身都没把回复内容留痕——`SetCompleted(sessionID, "")`（`executor_claude.go:316`）永远传空字符串。
  3. **发出去的消息 ID 没人接**：`SendResult.MessageID` 每次 Send 都会返回，但 `remote/` 里除测试外只有接口声明用到它（`imchannel.go:34`），没有任何调用方把它存下来；`chat_store.go` 的 `ChatStoreInterface` 是 chat 粒度（绑定项目、当前 agent、白名单），没有消息粒度的表；找不到任何地方持久化过"这条 message_id 属于哪个 session"。
  4. **这不是"未来才会遇到"的假设性问题**：`remote/session/manager.go` 的 `Session.ChatID/Agent/Project` + `FindBy(chatID, agent, project)`/`ListByChat(chatID)`（`manager.go:209-266`）本来就允许同一个 chatID 下同时存在多个 session（不同 agent、不同 project，或者未来同 agent 多个并发实例）；`Chat.CurrentAgent`（`chat_store.go:125-126`）只是"未加前缀的消息默认路由到哪个 agent"的单值指针，不是并发锁，不阻止多个 session 同时活着。也就是说，**session 层已经具备多会话并发的结构，真正卡住的是消息层没有身份**——`IMPrompter.pendingRequests` 按 chatID 猜"最新一条"这个具体 bug，只是这个更大缺口暴露出来的第一个症状。

  往前看，要解的不是"给 pendingRequests 排个序"，而是给整条发送路径补上身份：`SendMessageOptions`（或其 `Metadata`）需要能稳定携带 `session_id`/`request_id`，Send 的调用方需要把它传进去，`SendResult.MessageID` 需要有地方接住并和身份关联存起来（哪怕只是内存表，先解决"同一进程内能查"）。有了这层关联，`reply-to` 原生回复、`pendingRequests` 排序这些具体修法才有地基——不然每个都是在同一个空洞上各自打补丁。

  **已实现（分支 `claude/gifted-feynman-lwrxtb-msg-session-identity`，commit `cab1786`），按确认过的 3 步范围**：① `SendMessageOptions.SessionID`（`imbot/core/bot.go`）——所有平台零改动，字段不用就是空；② 两条产消息路径把 session_id 传进去：Flow A（`claudecode/plugin.go` 的 push `Notify` 通过 `Meta["session_id"]`，交互式路径本来就有 `ask.Request.SessionID`，`imprompter.go` 的首次发送和非-Restate 平台的 fallback 发送都补上了）、Flow B（`streamingMessageHandler` 新增 `sessionID` 字段，从 `PreparedRequest.SessionID` 一路传进去）；③ 修真正的 bug——`GetPendingRequestsForChat` 之前直接遍历 map 返回，`HandlePromptTextReply` 取的 `[0]` 是 Go map 遍历顺序决定的，同一 chat 有 ≥2 个 pending request 时等于随机选；现在按 `createdAt` 降序排序，`[0]` 变成确定性的"最新一条"。

  **进一步讨论后又加了一层（commit `440946f`）**：纯按时间排序还是"猜"，只是猜得确定了。讨论时先提过"排队"（同一时间只放一个 pending，参考 `Executions.begin` 的单飞模式）——这个方向被否了，因为 Flow A（notify）和 Flow B（remote_agent）是刻意解耦的两个 consumer（见 `bot-arch.md` §1），排队等于把两者重新耦合，而且会莫名卡住 Flow A 里外部 Claude Code 进程的 hook 请求。改成给 `ask.Request` 加一个 `Source` 字段（`ask.SourceNotify` / `ask.SourceRemoteAgent`，字面量对应 `bot.NotifyConsumerName`/`binding.RemoteAgentScenario` 现成的名字，不引入新概念），在两个来源分别打标签，`GetPendingRequestsForChat` 排序规则升级成两级：**同一个 chat 里，`remote_agent` 来源永远排在 `notify` 来源前面，同来源内部再按时间**。原本也考虑过在 prompt 文案里加图标区分来源（🔔/💬）方便人眼分辨，但这本身是给"减少视觉噪声"这个大方向增负担，权衡后放弃——标签只用于内部排序，不体现在文案里。

  **没做的**：`SendResult.MessageID` 仍然没人持久化，`SessionMgr.AppendMessage` 仍然只记 inbound——这两块本轮明确排除在范围外，之前讨论时已经确认。

  ### "赌错会怎样"：分析 / 结论 / 设计

  **分析**：`Source` 优先级排序不是"解决"，只是"把纯随机的猜测换成一个有理由但仍会猜错的默认值"——`remote_agent` 优先的假设是"用户此刻在跟 agent 对话，回复大概率是回它"，如果用户其实是特意去处理那条 notify 推送，就会猜错，而且目前没有别的信号能纠正这个猜测。真正能做到"不用猜"的方案有三层，按"彻底程度 vs 成本"排列：① 原生 reply-to 匹配（平台支持时零 UX 成本，直接知道回的是哪一条）；② 没有原生回复的平台上用短标记文字兜底（UX 成本小，但只在稀有的"同时 ≥2 个 pending"场景才有感知）；③ 撞车时直接问一句消歧（要多发一条消息，只在真撞车时触发）。

  **结论**：
  - **① 原生 reply-to 匹配：做**——收益最大、零成本、覆盖面最广，已实现（见下方"设计"）。
  - **② 短标记文字兜底：放弃**——调研后需要它的平台已经从最初以为的 4 个（DingTalk/Weixin/WeCom/WhatsApp）缩小到只剩 DingTalk 一个（Weixin/WeCom/WhatsApp 都被①覆盖了）。为一个平台单独引入"`[2]` 标记 + `2y` 回复格式"的特殊交互，边际收益（DingTalk 上两个 pending 同时撞车本身就是稀有事件）配不上引入的特殊分支和用户要多记一种回复格式的成本。
  - **③ 撞车时直接问：放弃**——②不做之后，③（撞车时改问一句消歧）也就没有单独存在的理由，一并归为不做。
  - **④ `Source` 优先级排序**（commit `440946f`）：**定位从"主力机制"降级为"①命中不了时的兜底"**——覆盖 8/9 平台之后，只有 DingTalk、或者 reply-to 信号丢失/不匹配的边缘情况才会真正用到它。DingTalk 因此永久停在这一层：猜错时用户依然可以在同一个 chat 里正常说话纠正，不是不可恢复的错误。

  **设计**（分支 `claude/gifted-feynman-lwrxtb-reply-to`，commit `91eb37c`、`5d7f5b7`、`de0c9f3`）：

  - **覆盖范围**：调研之前假设只有 Telegram/Discord/Slack/Feishu/Lark 5 个平台有原生回复；实际查了 imbot 每个平台的入站适配器后发现 Weixin、WeCom 也已经把原生回复能力（`ReplyToID`）接进了 `core.Message.ThreadContext.ParentMessageID`；WhatsApp 的 webhook 本来就带 `context.id`，只是 `MessageEvent` 结构体没声明这个字段，字段一直被静默丢弃，这次补上了。**最终覆盖 8 个平台**（Telegram/Discord/Feishu/Lark/Slack/Weixin/WeCom/WhatsApp），只有 **DingTalk** 完全没有原生回复信号——这一点额外做了联网核实（不只看 vendor 的 SDK 代码）：钉钉官方"机器人接收消息"协议文档列出的回调字段和 vendor 的 `dingtalk-stream-sdk-go@v0.9.2-beta.1` 里 `chatbot.BotCallbackDataModel` 逐字段对得上，协议本身就没有 `quotedMsgId`/`parentMsgId` 这类字段——是**协议层限制，不是 SDK 没跟上**（阿里云开发者社区上也有人问过同样的问题，至今没有官方给出字段级别的答案，侧面印证这不是常见能力）。
  - **实现**：`ask.Request` 加了 `MessageID` 字段（`GetPendingRequestsForChat` 返回时回填，构造请求时还不知道），新增 `bot.ReplyToMessageID(msg)` 读取入站消息的回复目标，`bot.SelectPendingRequest(pendingReqs, replyToID)` 把"精确匹配"和"Source+时间兜底"这两层判断分开，精确匹配命中就直接用，不命中/没有回复目标才退回④的启发式。
  - **测试验证发现并修复的两个真 bug**：最初"8 个平台"的结论只靠读代码得出，只有 WhatsApp（新接的）有真断言测试。补了 `AdaptMessage`/`handleMessage` 级别的单测（`imbot/platform/{telegram,discord,feishu,weixin,wecom,slack}/*_reply_test.go`，每个平台覆盖"有回复信号→`ParentMessageID` 命中"和"无回复信号→`ThreadContext` 为 nil"）后，跑出来两个此前一直存在、文档误认为"已实现"的真 bug：
    - **Discord**：读的是 `msg.Reference()`——discordgo 提供的"生成一个指向本消息的引用"方法（给别人回复这条消息用），不是"本消息在回复谁"，结果 `ParentMessageID` 永远等于消息自己的 ID。改成读 `msg.MessageReference`（网关在这条消息本身是回复/thread-starter 时才会填的字段）。
    - **Weixin**：`ThreadContext`（连带 `ParentMessageID`）整体被套在 `if sessionID != ""` 里——`sessionID` 是微信客服会话 ID，跟"这条消息在回复哪条"（`msg.ReplyToID`）是两个独立概念，上游 SDK 自己的代码也证实 `SessionID` 确实会为空。改成 `sessionID != "" || msg.ReplyToID != ""`，两个信号不再互相牵连。

    Telegram、Feishu（连带继承的 Lark）、WeCom、Slack 四个平台测试一次性通过，是真的按文档说的那样在正确工作。
- 是否值得把 Flow A（hook notify）和 Flow B（`@cc` 流式）在同一个 chat 里共存时做去重/合流——目前没有证据表明这是常见用法，暂不列入本轮范围，但架构上两条路径完全独立这一点值得记录以防未来踩坑。

## 9. Permission requests are never shortened（2026-12-24）

**决定**：发到 IM 的权限请求（approval）必须完整展示命令、工具和参数，我们的代码不得截断或折叠；其它消息（verbose 工具行、`oneLine` 摘要、折叠的完成消息）保持原样。

- **原因**：之前 Projects 的 approval 只显示 `describeTool` 的摘要（命令第一行、最多 200 字符），notify 场景的 `BuildDefaultPrompt` 把每个参数截到 20 字节；多行命令 `set -e\n…\nrm -rf …` 在 IM 里只剩 `Run \`set -e\``，用户批准的不是他看到的东西。
- **渲染**：`interaction.ToolInputText` 按参数名排序、逐个完整输出；多行、含反引号或超过 80 字符的值放进代码块，`interaction.CodeBlock` 的 fence 比内容里最长的反引号串更长。Projects（`approvalBody`）：Bash 单行且摘要已完整时保留 `Approve: Run \`cmd\`` 一行，否则 `Approve: Run this command` + 完整代码块；其它工具在摘要下列出全部参数。notify（`BuildDefaultPrompt`）列出全部参数，跳过 hook 附带的上下文（`_last_assistant_message`、`_notification_message`），它们不是参数。
- **平台长度上限**：平台对超过 `TextLimit` 的消息整条拒发（`ValidateTextLength`），以前超长 approval 等于没发。现在 `imchannel` 的所有发送（`SendActions`、`Send`、`IMPrompter.Prompt`）按平台上限在换行处拆成多条、按顺序发送，按钮只挂在最后一条，所以用户先读完整命令再看到按钮；在代码块中间拆开时本条补上闭合 fence、下一条重新打开；单行超过一条上限时在满处硬拆。Restate 只替换带按钮的最后一条，前面几条保持原样。不用附件：拆条在所有平台都可用，命令仍直接在聊天里可读，不用再打开文件。
- **各平台**（上限见 §6）：Telegram 4096、Discord 2000、DingTalk/WeCom 4000、WhatsApp 4096 —— 长命令会拆成多条；Feishu/Lark/Slack 40000、Tingly 65536 —— 几乎总是一条；Weixin 没有声明上限，不拆，整条发出。

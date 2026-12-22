# Bot access in the chats table

Status: **built** (2026-12-09). The rounds below record how the design got here; the last one is what shipped.
Screenshots: project library `outputs/fold-bot-access-control-into-tab/` (`audit/`, the rounds in `proto*/`, the built
version in `final/`).

## What shipped

- **Table** (`components/bot/BotChatTable.tsx`, one per bot card, also with the Workspace off): chat · bound to
  (Workspace on) · messages (what happens to a message, then who may use the chat) · the first closed gate's fix, or
  Move · Control · Notify. On phones the row wraps with actions below the chat. A stop that is the bot's (off, paused, Remote off) is one banner above the rows. No chat yet: the
  `/pair` command and the group steps. The route is `components/bot/chatRoute.ts` (tested per gate).
- **Inline chat alias**: the pencil beside each direct chat or group edits only its local alias, via the same
  bot UUID + target kind + internal ID endpoints as the dialog. Enter/check saves and reloads the table; Esc
  discards. Errors keep the draft. Clearing restores the platform name or ID; the external name never changes.
- **Control** opens `ChatManageDialog` for that one chat: the old route diagram, scoped to it — who may use it (the
  first node, edited in place: DM can control / no access / blocked, any folder and files, `/pair` when unpaired;
  group switch and its people, add by ID, invite code) → the bot (Remote on/off) → Claude Code (the bot's profile,
  click to change) → the bound project (click to bind / move). The closed gate is amber with why and its fix under
  it; the nodes after it are dimmed. Rename next to the chat's name. Full screen below `sm`; the route scrolls
  sideways rather than stacking (the graph convention).
- **Bot row** (`BotCardList`, `/bots/overview`): the platform, alias and copyable ID identify the bot. The pencil
  edits only `name` (Enter/check to save, Esc/cancel to discard; clearing restores the fallback). The gear opens
  settings, not the alias. On phones the platform logo leaves room for the name and actions wrap.
- **Group header** has no Control or Notify actions. The gear opens connection and bot-wide settings
  (`RemoteChipMenu`): the Remote switch, new folder sessions’ profile and pairing. These remain bot-wide.
- **Notify** on each chat row opens the original `BotNotifyGroup` diagram with exactly one path:
  `POST /notify` → bot → this direct chat or group. The lookup uses the bot UUID, target kind and internal ID,
  not the external binding ID or alias. Refresh, test sends and API guide share the same scope; blocked targets
  are visible for re-enabling. No fallback to another chat. Reopening remounts the graph and clears probe state.
  The switch in the graph header still controls the whole bot’s Notify capability immediately, not chat access.
- Bindings come from Projects through `BotChatsLayer` (`bindingsFor`, `chatKey` / `imDestination` exported by
  `@tingly/projects`); with the Workspace off the table has no binding column and the route ends at Claude Code.
- Not changed: Projects' own `BotChats` (standalone `ImSettingsPage`) still reads `ImChat.state` (paired ≠ can
  control); in Tingly Box it no longer renders.

Builds on [projects-im.pencil.md](./projects-im.pencil.md) (Bind moved onto the bot page, #3069) and the access model in
[bot-capability-access-control.md](./bot-capability-access-control.md). UX checks against [ux-principles.md](./ux-principles.md).

## 1. Audit: what is on the bot page today

The page (`/bots/overview`, `BotOverviewPage`) is one card per bot. The card header has the bot switch, its label,
**Remote** and **Notify** chips, an **Access** button, restart, edit and delete. Its body is Projects' chats table
(`BotChats`): chat · bound to · status · Bind/Move.

The "routing diagram" is `RemoteControlGraph`. It opens in a dialog from the **Remote** chip (inside
`RemoteAgentBotCard`) and reads left to right:

| Node | What it shows | What it does |
|---|---|---|
| Access list (the whole `BotAccessDialog` inline) | `/pair CODE`; each direct chat with Can control / No access / Blocked, "Any folder and files", Rename; each group with a Remote switch, its members, Add member, Invite code, per-member "Any folder and files" | every access edit |
| Platform node | the platform | opens the bot's edit dialog |
| "Agent · Claude Code" | always the same | nothing |
| Profile node ("ds · 方案") | the bot's `default_agent` profile | opens `CCProfileDialog` |
| Card header around it | Remote on/off, "N can control", a warning when nobody can, edit/restart/delete | |

Group vs DM rules, allow lists and owners are all in the access list; there is no per-chat routing to agents (every
chat goes to Claude Code). Where a chat goes is the **binding**, which the diagram never shows.

Which facts live where:

| Fact | Chats table | Access dialog | Remote dialog (diagram) |
|---|---|---|---|
| Chats the bot has seen | ✓ | ✓ | ✓ |
| Where each chat is bound, Bind / Move / Unbind | ✓ | | |
| Who can control (DM tri-state, group switch + members) | | ✓ | ✓ (same component) |
| Any folder and files | | ✓ | ✓ |
| Rename a chat, pairing code, group invite code | | ✓ | ✓ |
| Remote on/off for the bot | chip colour only | | ✓ |
| "N can control" + nobody warning | | | ✓ |
| Claude Code profile | | | ✓ |
| Edit / restart / delete | header | | ✓ (again) |

Problems:

1. **The table's status lies.** `ImChat.state` is `ok` when a DM is paired and a group is not blocked. A paired chat
   with No access, a group with Remote off, a group with nobody added: all show "可用" with a primary Bind button,
   and their messages never reach the project (screenshot `audit/page-populated-zh.png`: the Feishu chat and group).
2. **Two homes for access** (Access button and the diagram's left half), and edit/restart/delete twice.
3. **The diagram explains nothing.** Three of its four nodes are constant (platform, "Claude Code", a profile that only
   applies to folder sessions started from chat, `remote/chat/project_route.go` `folderRef`). The real path a
   message takes (bot on → Remote on → chat allowed → bound → project running) is not drawn anywhere.
4. Nothing answers "why didn't my message reach the project?" without reading Go: the gates are in
   `remote/chat/handler_message.go` and `bot.AuthorizationGate`.

The newcomer profile has no bots, so it shows only the empty state and the step guide (`audit/page-newcomer-zh.png`);
nothing about the diagram applies there.

## 2. Design

### What a message goes through (the model every view reads)

For one chat, in order. The first failing step is the chat's status. Each step has the user-visible outcome (what the
person in the chat sees) and its fix.

| Step | Fails when | What the chat sees | Fix in the row |
|---|---|---|---|
| Bot | bot off / paused (session expired) | nothing | Turn on / Sign in again (bot-wide banner) |
| Remote Control | capability off | nothing taken in | Turn on (bot-wide banner) |
| Access, DM | blocked / not paired / not allowed | dropped / pairing hint / "not allowed" | Unblock / pairing command / **Allow** |
| Access, group | blocked / off in group / nobody added | dropped / ignored / ignored silently | Unblock / **Turn on here** / Add people |
| Binding | not bound | "pick a project with /bind first" | **Bind** |
| Project | paused | delivery fails, bot says why | Open project |

All of it is computed from data the page already fetches (`useRemoteAccess`, `capabilities`, `runtime.paused_until`,
the bindings and the project directory), so it is the production state, not a simulation (ux #7). Bot-wide steps are
said once, above the table, not on every row.

### What every row says (kept through round 4)

- **One summary line per bot**: "3 个聊天，2 个可以遥控" — the answer to "who can use this bot?" — and **让一个聊天进来**
  (Let a chat in), which opens the literal `/pair CODE` and the group instructions. It is open on its own while the
  bot has no chat (the empty state *is* the next step, ux #11).
- **Status says what happens to a message**, not an internal state: 进入项目 / 回复"无权限" / 只回复配对提示 /
  不响应 / 静默忽略 / 回复"先绑定" / 投递失败. Tooltip: the full reason.
- **One primary action per row = the fix for its first blocker** (允许 → 绑定 → nothing). A healthy row has the quiet
  Move (改绑).
- **Remote chip** is a small bot-level menu (round 5): the Remote switch, the Claude Code profile (the one bot-wide
  setting the diagram held) and `/pair`. The diagram and the Access button go away.
- Error: the access lists failing to load shows an inline error with Retry above the rows; the binding column still
  renders. Bot off / paused: a warning banner with its fix, rows stay visible (done ≠ locked).

### History: A and B, then C

The first round compared A (an access column with an inline menu, and rows that open in place) and B (fewer columns,
a side panel per chat). The user's call: blend them. B's side panel keeps the table simple but needs a visible
driver; A shows more at a glance, but rows that open into sub-tables are too many levels. C is that blend; A and B
are gone from the prototype.

### Variant C — the table, and how its detail surface evolved (round 4 is current)

**Table**, one level, four columns: 聊天 · 绑定到 · **消息 · 谁可以用** · actions.
- The third column has two lines: what happens to a message (进入项目 / 回复"无权限" / 不响应 …, coloured dot) and,
  below it in grey, who can use the chat plus whether it gets notifications ("可遥控 · 收通知",
  "Maya、Ivan 可遥控", "群里未开启"). The key facts need no click.
- Actions: the fix for the row's first blocker as the one primary button (允许 / 绑定 / 在群里开启), then **管理 ▾** on
  every row. Clicking anywhere on the row opens the Manage menu; links in the row (the project) still navigate.

**Round 5 (current): one dialog per chat; bot settings stay on the bot.** The user: IM Notify is fine as it is;
replace only the Remote diagram dialog; and 管理 shows only that user or group, not every chat. So:

- **IM Notify is untouched**: its chip opens the same dialog, diagram and all.
- **A row's 管理 opens that chat's management dialog** (the IM Notify dialog's frame: "管理私聊 / 管理群聊",
  "经由 <bot>", close; one bordered card):
  - name + rename pencil; on the right the DM's access dropdown (可遥控 / 未允许 / 屏蔽) or the group's "在群里遥控";
  - what happens to its messages (or the blocker) with its fix button, and "绑定到 X · 改绑" (the bind dialog);
  - 消息怎么走 as one compact line of checks;
  - DMs that can control: 任意目录和文件; unpaired: the `/pair` command; groups with Remote on: the members
    (可换目录, ×, add by ID, invite code).
- **Bot-level settings stay at bot level: the Remote chip is a small menu** with the Remote switch, the Claude Code
  profile for new folder sessions, and "要添加某人" with `/pair`. The route diagram and its dialog go.
- **The row's fix button** acts directly (允许, 解除屏蔽), opens the bind dialog (绑定), or opens the chat's dialog
  (在群里开启, 添加成员, 配对命令). A healthy row has 改绑.
- The Access button on the bot card goes (each chat's dialog is its home).

Round 4 put every chat of the bot in one dialog behind the Remote chip (`proto-e/`); rejected because 管理 should show
only that chat.
Round 3 (one dialog per concern behind a Manage menu, `proto-d/`) and round 2 (a side panel, `proto-c/`) are kept
below for the record.

### Notifications (rounds 2–3 only; dropped in round 4)

The IM Notify dialog (Notify chip → `BotNotifyGroup`) has its own diagram: `POST /notify` → platform → one leaf per
chat, each with test buttons (Notify, Confirm, Custom) and copy / disable / delete (`audit/notify-diagram-zh.png`).
Like the Remote one, the first two nodes are the same for every chat; the per-chat facts are what matter. They move to
the chat's **通知** dialog (same frame as the old one):
- a switch "接收通知" (writes `notify.access/receive/reply`, or the group's `notify` capability) with "可回复确认" /
  "只收不回";
- the target ID the API takes, with copy, and the literal `POST /api/v1/bots/<bot>/notify` line;
- 发测试通知 / 测试确认 (the same `useChatProbe` the dialog uses), the verdict on the line below;
- when the bot's Notify is off: one line and 开启.

The table's second line says "收通知" for chats that get them. The **Notify chip** becomes a menu like Remote: the
switch, and "API 指南…" (the existing guide). The notify diagram and its dialog go away. The Custom composer is the existing `NotifyTestDialog`, opened from "自定义消息…"; deleting a direct chat is in 高级.

### Dialogs, not a side panel (the user's call)

Round 2 argued for a side panel (table stays visible while going row to row). The user chose dialogs: each concern
gets a focused card, and the table's status line plus the Manage menu's current values already give the row-to-row
overview the panel was for. Dialogs also need no narrow-screen variant.

### The Remote diagram: **remove it, no "map" view**

Its only information beyond the access list is constant ("Claude Code") or a single bot setting (the profile, now in
the Remote chip's menu). The IM Notify diagram stays (user's call, round 4). The useful idea, the path a message takes, becomes the per-chat 消息怎么走 list, which is real per
chat, shows where it stops and offers the fix. A bot-level map would have to draw one path per chat to be true, which
is the table again.

### Bulk actions: not now

A bot has a handful of chats; the actions that would batch (allow, block, bind to one project) are one click each and
differ per row. Revisit if a bot routinely has dozens of chats (then: select rows → 允许 / 屏蔽 / 绑定到…).

## 3. User flows

**Connect a bot → let a chat in → bind it to a project.** Connect a bot (unchanged dialog) → its card opens with
"还没有聊天找过这个机器人" and the let-in panel already open: `/pair CODE` with copy for a DM, the steps for a group →
the person sends it; the chat appears as a row. Paired by code: status 回复"先绑定", action **绑定**. Paired by plain
message (platforms without pairing): status 回复"无权限", action **允许**, then **绑定** → the bind dialog (unchanged)
→ status 进入项目, action 改绑. Group: row appears with 不响应 and **在群里开启**; that turns it on and opens the 群成员 dialog; add people (by ID or invite code) → 绑定.

**Who can use this bot?** The summary line under the bot ("3 个聊天，2 个可以遥控") and the grey second line of each row (可遥控 / Maya、Ivan 可遥控 / 未允许). To add
someone: 让一个聊天进来. To remove: 管理 → 谁可以用… → the dropdown → 未允许 or 屏蔽; for a group member, × in 群成员….

**Why didn't my message reach the project?** Find the chat's row; the status says what the bot did with the message
(回复"无权限", 静默忽略, 回复"先绑定", 暂停中，收不到, …) and the row's button is the fix. The 谁可以用 dialog's
消息怎么走 lists every step with a check or a warning, so a chat with two problems (not allowed and not bound) shows
both, the second greyed until the first is fixed. Not covered (needs backend): a chat that never reached the bot at
all (wrong bot, bot not in the group) does not appear in the table; the let-in panel is the hint for that. A per-chat
"last message seen / last refusal" from the access store (`last_seen_at` exists on access resources but is not in
the list API) would close that gap.

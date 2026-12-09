# Bot access in the chats table

Status: **proposal + mock prototype, waiting for the user's choice of variant** (2026-12-09).
Prototype: `frontend/src/pages/bots/proto/` behind a mock-only switch (`?botsTable=a|b`, or the dashed
"原型（仅 mock）" switch above the platform tabs). Screenshots: project library
`outputs/fold-bot-access-control-into-tab/{audit,proto}/`.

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

### The table (both variants)

- **One summary line per bot**: "3 个聊天，2 个可以遥控" — the answer to "who can use this bot?" — and **让一个聊天进来**
  (Let a chat in), which opens the literal `/pair CODE` and the group instructions. It is open on its own while the
  bot has no chat (the empty state *is* the next step, ux #11).
- **Status says what happens to a message**, not an internal state: 进入项目 / 回复"无权限" / 只回复配对提示 /
  不响应 / 静默忽略 / 回复"先绑定" / 投递失败. Tooltip: the full reason.
- **One primary action per row = the fix for its first blocker** (允许 → 绑定 → nothing). A healthy row has the quiet
  Move (改绑).
- **Remote chip** is a menu: the Remote Control switch, and "新目录会话的 Claude Code 方案" (the one bot-wide setting the
  diagram held). The Remote dialog, the diagram and the Access button go away.
- Error: the access lists failing to load shows an inline error with Retry above the rows; the binding column still
  renders. Bot off / paused: a warning banner with its fix, rows stay visible (done ≠ locked).

### Variant A — access column + row expansion (`a-*.png`)

Columns: chat · **谁可以用** · 绑定到 · 状态 · action. The access cell is an inline editor: for a DM a menu (可遥控 /
未允许 / 屏蔽, plus "Any folder" as a chip when granted); for a group the names of the people who can control it.
The chevron opens the row in place: 谁可以用 (full editor: DM tri-state + Any folder, or group switch + members with
"换目录" and remove + add by ID + invite code) · 消息怎么走 (the step list with fixes) · 名字 (rename).

### Variant B — fewer columns + side panel (`b-*.png`)

Columns: chat · 绑定到 · 状态 · action, where status leads with the access fact ("可遥控 · 进入项目",
"未允许 · 回复无权限"). Clicking a row opens a right-hand panel: 消息怎么走 first (the diagram's replacement, as a
vertical path), then 谁可以用, then 名字, then the row's action.

### Recommendation: **A**

- "Who can use it" is the question people come to this page with; A answers it in a column for every chat at once,
  B only inside the status text or after a click.
- The common edits (allow a DM, block it, bind, move) are one click in the row in A. B needs a click to open the panel
  for anything beyond the row's primary action.
- A keeps the other bots and chats in view while editing; B's panel covers the rest of the page, which matters on a
  page that is a list of bots.
- B reads better for a group with many members and for debugging one chat end to end; A covers that with the
  expansion (wider, three sections side by side). If groups with many members become common, A's expansion can open
  the same panel later; nothing in the model changes.

### The diagram: **remove it, no "map" view**

Its only information beyond the access list is constant ("Claude Code") or a single bot setting (the profile, now in
the Remote menu). The useful idea, the path a message takes, becomes the per-chat 消息怎么走 list, which is real per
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
→ status 进入项目, action 改绑. Group: row appears with 不响应 and **在群里开启**; that opens the row with the
member editor; add people (by ID or invite code) → 绑定.

**Who can use this bot?** The summary line under the bot ("3 个聊天，2 个可以遥控") and the 谁可以用 column. To add
someone: 让一个聊天进来. To remove: the access menu → 未允许 or 屏蔽; for a group member, × in the expansion.

**Why didn't my message reach the project?** Find the chat's row; the status says what the bot did with the message
(回复"无权限", 静默忽略, 回复"先绑定", 暂停中，收不到, …) and the row's button is the fix. The expansion's
消息怎么走 lists every step with a check or a warning, so a chat with two problems (not allowed and not bound) shows
both, the second greyed until the first is fixed. Not covered (needs backend): a chat that never reached the bot at
all (wrong bot, bot not in the group) does not appear in the table; the let-in panel is the hint for that. A per-chat
"last message seen / last refusal" from the access store (`last_seen_at` exists on access resources but is not in
the list API) would close that gap.

## 4. Building it for real (after the choice)

- The table becomes the host's (Tingly Box owns access data); Projects supplies the binding cell and the bind dialog
  through the existing `BotChatsProvider`/slot, so with the Workspace off the same table renders without the
  绑定到 column and without the 绑定 step.
- `ImChat.state` either goes or gains the access reading, so standalone Projects' `ImSettingsPage` stops saying
  "可用" for chats that cannot use the bot.
- Delete `RemoteControlGraph`, `RemoteAgentBotCard` (its remaining users), the Remote dialog in `BotOverviewPage` and
  the Access button; `BotAccessDialog` stays only where a host has no table (`imHost.accessDialog`), or is replaced
  there by the same row editors.
- Strings into the locale files (en/zh/ru); tests for the step computation (one per blocker) and the row actions.
- Remove `pages/bots/proto/` and the switch.

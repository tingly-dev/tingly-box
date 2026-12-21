# Feishu/Lark: bot menu and interactive cards

Status: menu wiring and card fixes **decided and built**; status cards and streaming cards are **proposed**. Research and sources:
[`../.research/feishu-bot-menu-and-cards.md`](../.research/feishu-bot-menu-and-cards.md).
Related: `im-feishu.md` (SDK construction), `imbot-output.md` (per-platform
output and Restate), `projects-im.md` and `remote-into-projects.md` (chat
commands, threads, cards), `bot-capability-access-control.md` (the gate every
inbound path passes).

## Context

Feishu bots can have a **custom menu** (机器人自定义菜单) and rich
**interactive cards**. Platform constraints that shape the design:

- The menu is set **only in the developer console**, is the **same for every
  user**, exists **only in one-to-one chats**, and needs a published app
  version. A "push event" item delivers `application.bot.menu_v6` with
  `event_key` and the operator — **no chat id, no message id**.
- A sent card can be patched only if the old and new card both set
  `update_multi: true`. Card presses must be answered in 3 s. Streaming needs
  CardKit (card JSON 2.0, `cardkit:card:write`).
- We receive over the long connection: authenticated at connect, no public
  URL, no per-event signature.

People use the IM chat mostly for Projects work — switching project, following
a thread, `btw` — not the old generic quick commands, so the menu carries
Projects actions.

## Decisions

1. **Menu clicks are commands.** An `event_key` `cmd:<name>` (lowercase word,
   no arguments) is emitted by the Feishu adapter as the text `/<name>` from
   the clicking user in their one-to-one chat, `Metadata["via"]="menu"`, no
   message id. It then takes the same path as a typed command:
   `AuthorizationGate`, pairing, `handleSlashCommand` / Projects'
   `ChannelCommand`. An unknown command gets the usual "Unknown command"
   reply and is never sent to an agent. Other keys are ignored. *Why:* no new
   interface and no second authorization path; the command set stays the one
   list in `agent.Commands` + Remote's own.
2. **The chat a click belongs to** is the operator's `user_id`, else
   `open_id` — the id that user's one-to-one messages carry
   (`convertLarkMessageToCore`). So a click acts on that user's DM binding:
   In Feishu DMs, `cmd:project` and `/project` show the current project and
   buttons for every project in `/p N` order. ★ marks favorites and ✓ marks
   the current project. Tapping it neither rebinds nor consumes the card. `project:choose:<id>` uses the existing
   picker permission (Start), not the `project:switch` folder-path handler.
   Only the latest card in that DM is live; claim it once by message ID,
   check the operator, pairing, original place and still-listed project ID,
   then use the same `ToProject` as typed selection. Replace the card with
   the result (send text if PATCH fails). `/project N` and name selection
   still work; use the numbered list when no card can be sent.
   Groups have no menu; they keep typed commands and cards.
3. **Redelivered menu events are dropped** by `event_id` (10 min memory),
   since a repeated `new`/`stop` would run twice.
4. **No installer.** Feishu has no menu API, so `SetupCommandMenu` has no
   Feishu/Lark entry; the log-only "quick actions" stub and the unused webhook
   placeholders (including a `VerifyWebhook` that returned `true`) are removed.
   Feishu/Lark no longer declare `delete` or `nativeCommands`.
5. **Every card is a shared card** (`update_multi: true`) so `Restate` reaches
   everyone who sees it.

## Menu items

Each maps onto an existing action; nothing new is invented. Labels follow the
bot's message language, which is English today (`msgcat.Text` uses `EN`);
Chinese labels are given for tenants that want them. Floating style (5 top
items × 10 sub-items); parent items carry no event.

| Menu (en / zh) | `event_key` | Runs | What the user sees |
|---|---|---|---|
| Switch project / 切换项目 | `cmd:project` | `/project` (Remote `projectDirectory`) | Feishu DM: click a project name to switch; typed selection remains available |
| Threads / 线程 › Thread list / 线程列表 | `cmd:session` | `/session` (Projects `threadList`) | The project's threads; `/session N` follows #N |
| Threads / 线程 › New session / 新会话 | `cmd:new` | `/new` | In a folder chat, the next message starts a new session; a project chat is told to ask its coordinator |
| Threads / 线程 › Stop / 停止 | `cmd:stop` | `/stop` | Interrupts the current turn |
| Status / 状态 | `cmd:status` | `/status` | Where the chat is bound and how its session runs |
| Folder / 文件夹 | `cmd:dir` | `/dir` | Folder picker (buttons) |
| Help / 帮助 | `cmd:help` | `/help` | Command list |

**`btw` is not a menu item (decided).** `/btw` needs the question as its
argument and a menu click cannot carry text, so a `btw` item would only answer
"Usage: /btw <question>". We don't add a "next message is the question" mode
for it; `btw` stays a typed command (`/btw <question>`).

## Setup the user does

1. Feishu console → app → 机器人 → 机器人自定义菜单 → 开启, floating style;
   add the items above with action 推送事件 and the listed `event_key`.
2. 事件与回调 (long connection): subscribe `application.bot.menu_v6`, keep
   `im.message.receive_v1` and the callback `card.action.trigger`.
3. Publish a new version (takes ~5 min).

No new scopes. (`contact:user.employee_id:readonly` makes chats keyed by
`user_id`; without it everything is keyed by `open_id`, consistently.)

## Proposed next steps

- **Status / control card:** `/status` (and the menu item) answers with a card
  — binding, thread, running/idle — with Stop / New / Switch thread buttons,
  built from `core.ActionSet` and refreshed by `Restate`; Telegram renders the
  same set as an inline keyboard.
- **Streaming turn card (CardKit):** one updating card per turn with Feishu's
  native "生成中…" state, replacing the Processing banner + Task-done pair
  (`imbot-output.md` §7.3). Needs an optional streaming capability in imbot,
  card JSON 2.0 and `cardkit:card:write`; its own design.
- **One-click registration** could pre-subscribe the menu event and card
  callback through the SDK's `AppAddons`; menu items still need the console.
- **A Web hint** listing the menu items in the bot's settings (one info
  popover) — UI work, not started.

Rejected:

- Group chat menu (`ChatMenuTree`): items can only open links.
- Message shortcut: opens a hosted web page, not a bot event.
- "Send text" menu items (label sent as the message): labels would have to be
  the command words and old clients hide them.
- Webhook mode: needs a public URL; the long connection covers menu and cards.

## Security

- Long connection only; events are Feishu's after connect auth. If webhook
  mode is ever added it must use the SDK dispatcher with Verification Token +
  Encrypt Key.
- A menu click is authorized as a command from its operator; the key is
  validated to one lowercase word and never carries arguments.
- Card presses keep the existing chat check (`pressChat`).

## Testing

- `imbot/platform/feishu/bot_menu_test.go`: click → `/name` in the user's DM
  (user_id, open_id fallback), other keys ignored, missing operator dropped,
  duplicate `event_id` dropped; every rendered card sets `update_multi`.
- `TestFeishuProjectPicker` covers success, repeats, lost permissions, wrong actor/card, unbinding and removed projects.
- Remote already covers the typed commands the menu emits
  (`Test_BoundChatCommandsGoToItsProject`, `TestProjectCommandPicksByNumberOrName`).
- Manual, before relying on it: one real tenant run — menu click in a DM, and
  Restate of an answered prompt in a group.

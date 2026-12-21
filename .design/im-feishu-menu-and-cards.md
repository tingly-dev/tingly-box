# Feishu/Lark: bot menu and interactive cards

Status: **proposed** — options below await the user's choice; nothing is decided
or built yet. Research and sources: [`../.research/feishu-bot-menu-and-cards.md`](../.research/feishu-bot-menu-and-cards.md).
Related: `im-feishu.md` (SDK construction), `imbot-output.md` (per-platform
output and Restate), `projects-im.md` (cards, replies, thread naming),
`bot-capability-access-control.md` (the gate every inbound path passes).

## Context

Feishu bots can have a **custom menu** (机器人自定义菜单) and rich
**interactive cards**. We render cards with buttons and handle their presses,
but the "quick actions" code is a stub that only logs, and we use none of:
the menu, card inputs/forms, toasts, or streaming cards.

Platform constraints that shape the design:

- The menu is set **only in the developer console**, is the **same for every
  user**, exists **only in one-to-one chats**, and needs a published app
  version. A "push event" item delivers `application.bot.menu_v6` with
  `event_key` and the operator, **no chat id**.
- A "send text" item sends its label as the user's message (client ≥ 7.22).
- Card presses must be answered in 3 s; a sent card can be patched only if
  both versions set `update_multi: true`; streaming needs CardKit (JSON 2.0,
  `cardkit:card:write`).
- We receive over the long connection: authenticated at connect, no public
  URL, no per-event signature to check.

## Options

### A. Menu → existing commands (minimal)

- Subscribe `application.bot.menu_v6` in the Feishu adapter. An `event_key`
  of the form `cmd:<name>` becomes an ordinary inbound text message `/<name>`
  in the one-to-one chat (chat id = operator `user_id`, else `open_id`, as
  `convertLarkMessageToCore` does), tagged `Metadata["via"]="menu"`. Unknown
  keys are dropped and logged; the key never becomes free text or arguments.
- It then flows through `AuthorizationGate` and `handleSlashCommand`
  unchanged, so pairing, privilege tiers and audit apply as for typed commands.
- Replace the `SetQuickActions` stub: `SetupCommandMenu` for Feishu produces
  the **menu spec** (label, `event_key`) from the command registry; the bot's
  Web settings show it in one info popover ("Add these items in the Feishu
  console"), per `guidance-minimal-single-entry`.
- One-click registration passes `AppAddons` with the event
  `application.bot.menu_v6` and callback `card.action.trigger`, so new apps
  are subscribed; menu items are still entered by hand.
- Suggested menu (floating style allows 5 × 10): **New**, **Stop**,
  **Status**, **Folder/Project** (`dir`, `project`), **More** (`verbose`,
  `compact`, `mute`, `help`).
- No new imbot interface. Telegram already shares the registry.

### B. A + status and control cards (medium)

- Menu "Status" (and `/status`) answers with a card: binding, current thread,
  running/idle, with buttons Stop / New / Verbose on-off / Switch thread.
  Built from the existing `core.ActionSet` and pressed through the existing
  callback path; refreshed with `Restate`. Telegram renders the same set as an
  inline keyboard, so this is shared, not Feishu-only.
- Add `update_multi: true` to every card, which `Restate` needs per the
  PATCH doc (verify on a real tenant first).
- Answer card presses with a toast where a press would otherwise look inert.
  Needs a small optional hook on the callback (an ack text), not a new
  interface for other platforms.

### C. B + streaming turn card and card inputs (fuller)

- One CardKit card per agent turn: "processing" shown natively ("生成中…"),
  text streams in, the card closes into the done state. Replaces the separate
  Processing banner and Task-done card on Feishu (`imbot-output.md` §7.3).
- Free-text answers and profile choice via card `input` / `select_static`
  (JSON 2.0 forms).
- Needs a new **optional** imbot capability, e.g. `core.StreamingSender`
  (begin / append / finish by message ref), with a fallback to today's
  messages. Telegram (edit-in-place) and Slack (`chat.update`) could implement
  it later. Requires moving our cards from `larkcard` 1.0 to JSON 2.0
  (callback responses must keep the version) and scope `cardkit:card:write`.

Rejected:

- Group chat menu (`ChatMenuTree`): items can only open links.
- Message shortcut: opens a hosted web page, not a bot event.
- "Send text" menu items as the product path: no code, but labels must be the
  command words (`/new`) and old clients hide them. Kept as the documented
  fallback for users who don't want to wait for A.
- Webhook mode for events: needs a public URL; the long connection already
  covers menu and card callbacks.

## Recommendation (proposed)

**A now, B next on the same branch line, C as a separate decision.** A is
small, reuses the command path and the gate, and fixes a stub that misleads
readers. B is mostly reuse and makes Telegram better too. C is the real UX
win for long turns but changes the card format and adds a capability; it
deserves its own design once A/B are in use.

## Setup the user does (A)

1. Feishu console → app → 机器人 → 机器人自定义菜单 → 开启, floating style.
2. Add items with action "推送事件" and the `event_key`s shown in our bot
   settings (`cmd:new`, `cmd:stop`, …). Parent items get no event.
3. 事件与回调: subscribe `application.bot.menu_v6` (and keep
   `im.message.receive_v1`, callback `card.action.trigger`), long connection.
4. Publish a new version.

Scopes: none new for A/B beyond what messaging already needs
(`im:message`, `im:message:send_as_bot`, `im:message.p2p_msg:readonly`,
`im:message.group_at_msg:readonly`, optional `contact:user.employee_id:readonly`).
C adds `cardkit:card:write`.

## Security

- Long connection only; events are trusted as Feishu's after connect auth.
  Delete the unused webhook placeholders (`VerifyWebhook` returning `true`,
  `HandleWebhook`, `HandleCardAction`, `SetCardHandler`) so nobody routes to
  an unverified path; if webhook mode is ever added it must use the SDK
  dispatcher with Verification Token + Encrypt Key.
- A menu event is a command from its operator, authorized by the gate like a
  typed one. `event_key` is matched against an allow-list built from the
  registry.
- Card presses keep the existing chat check (`pressChat`).
- Dedupe menu events by `event_id` (short TTL), since a redelivered "new" or
  "stop" would run twice.

## Testing

- Unit: feed a constructed `larkapplication.P2BotMenuV6` to the handler and
  assert the emitted `core.Message` (chat id from `user_id` / `open_id`, text,
  `via`), unknown keys dropped, duplicate `event_id` dropped — the same
  pattern as `card_callback_test.go`.
- Remote: a chat-handler test that a menu-originated `/stop` passes the gate
  and runs, and is denied for an unpaired chat.
- B: `update_multi` present in rendered cards; status card buttons round-trip.
- Manual: one real tenant run (menu click, Restate in a group) before release,
  since no mock reproduces Feishu's client.

## Open questions

- Which option(s) to build.
- Menu labels: English, Chinese, or follow the bot's message language
  (labels are typed into the console once, so one language per app).
- Does a Feishu "application config" OpenAPI exist that can write the menu?
  Not found in the docs read; if it exists, A could install the menu itself.

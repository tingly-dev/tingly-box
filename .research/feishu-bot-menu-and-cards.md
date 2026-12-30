# Feishu/Lark bot features we do not use yet: bot menu, cards, streaming

Research date: 2026-12-21. SDK checked: `github.com/larksuite/oapi-sdk-go/v3 v3.14.0`
(the version `imbot/go.mod` pins). §1 and §4 describe the code as it was before the fixes; decisions live in
[`../.design/im-feishu-menu-and-cards.md`](../.design/im-feishu-menu-and-cards.md).

## 1. What we have today (code facts)

| Area | Where | State |
|---|---|---|
| Event intake | `imbot/platform/feishu/feishu.go` `StartReceiving` | WebSocket long connection (`larkws`), dispatcher subscribes **only** `im.message.receive_v1` and `card.action.trigger`. |
| Card buttons | `action_render.go`, `card_callback.go` | `core.ActionSet` → message card (schema 1.0 via `larkcard`), button `value` carries the payload and the target chat (`buttonChatKey`). Press → `core.Message` with `Payload`, same channel as text. Chat is trusted only if it matches the press's `open_chat_id` or the presser (`pressChat`). |
| Card update | `action_render.go` `Restate` | `im/v1/messages/:id` PATCH, whole card. Cards are built **without** `config.update_multi`. |
| "Quick actions" | `menu_setup.go`, `feishu.go` `SetQuickActions` | **Stub.** Builds a list from the command registry and only logs "configure it in the console"; `GetQuickActions` returns a fixed map. The README claims a `/` menu exists — Feishu has no such thing for bots. |
| Edit / delete | `feishu.go` | `EditMessage`, `DeleteMessage` return "not implemented" (README table says ✅). |
| Webhook path | `feishu.go` `HandleWebhook`, `VerifyWebhook`, `HandleCardAction`, `SetCardHandler` | Unused placeholders; `VerifyWebhook` returns `true`. Nothing routes to them. |
| Processing state | `core.ReactionReceived` etc. | A reaction on the user's message; no typing indicator. |
| One-click app creation | `registration.go` | Calls SDK `registration.RegisterApp` with no `Addons`, so the app gets the platform's default template (scopes/events not chosen by us). |

Other platforms:

- **Telegram** (`telegram/menu_setup.go`): `setMyCommands` (default scope, all chats) + menu button type `commands`. Same registry, so the menu is the command list.
- **Command registry** (`remote/chat/command_specs.go`, `remote/agent/agent.go`): Remote's own `cd`, `dir`, `project`, `mute` + session commands `session`, `new`, `stop`, `clear`, `status`, `verbose`, `yolo`, `compact`, `btw`; aliases in `remote/commands/aliases.go`. `/help`, `/pair` (`/bind`), `/join` unlisted.
- **Menu installer table**: `imbot.SetupCommandMenu` (`imbot/imbot.go`) maps Telegram and Feishu/Lark; called once at bot start from `remote/bot/manager.go`.
- **Slack / Discord**: no buttons, no native commands (`.design/imbot-output.md` §6–7).

## 2. Feishu platform facts (with sources)

### 2.1 Bot custom menu (机器人自定义菜单)

Source: [机器人菜单使用指南](https://open.feishu.cn/document/client-docs/bot-v3/bot-customized-menu?lang=zh-CN).

- **Configured only in the developer console** (应用能力 → 机器人 → 机器人自定义菜单 → 开启). No OpenAPI to set it is documented; a new app version must be **published** and takes ~5 min.
- **One-to-one chats only**: "仅支持单聊场景，不支持群聊场景". Global per app — the same menu for every user; no per-chat or per-user menu.
- Styles and limits: switchable menu (client ≥ 5.27) 3 top-level × 5 sub-items; floating menu (client ≥ 7.22) 5 × 10. Names ≤ 60 chars.
- Three actions per item: open a link (desktop/mobile/AppLink), **send text message** (the item's label is sent as the user's message; client ≥ 7.22), **push event**.
- Push event → `application.bot.menu_v6` ("机器人自定义菜单事件"), subscribed under 事件与回调. Works over the long connection like other events.
- Payload (SDK `service/application/v6/model.go` `P2BotMenuV6Data`): `operator{operator_name, operator_id{user_id, open_id, union_id}}`, `event_key`, `timestamp`. **No chat id and no message id.** The reply goes to the operator (by `user_id`, or `open_id`).
- Parent items should not carry an event (community note: [dsh-feishu-cui](https://dshmp.com/en/plugins/dsh-feishu-cui)). Community walk-throughs: [feishu-codex](https://github.com/ifengzhi/feishu-codex), [ixiqin.com](https://www.ixiqin.com/category/tech/feishu-application-development/).

### 2.2 Group chat menu (群菜单)

SDK `im/v1` `ChatMenuTree` / `ChatMenuItem`: per-group menu set **by API**, but item `action_type` is only `NONE` or `REDIRECT_LINK`. Links only — no event to the bot. Not useful for commands.

### 2.3 Message cards and callbacks

Source: [卡片回传交互](https://open.feishu.cn/document/uAjLw4CM/ukzMukzMukzM/feishu-cards/card-callback-communication?lang=zh-CN).

- Callback `card.action.trigger`; reply **within 3 s** (else error 200341).
- Response may carry a `toast` (info/success/error/warning, i18n) and/or a replacement `card` (`raw` JSON or `template`). A 2.0 card must be answered with 2.0 (error 200830).
- `event.token` allows **2 delayed updates within 30 min**.
- Request: `operator{open_id, user_id (needs contact:user.employee_id:readonly), union_id}`, `action{value, tag, name, form_value, input_value, option(s), checked}`, `context{open_message_id, open_chat_id}`. So cards can carry inputs, selects and forms, not only buttons.
- `header.token` is the app's Verification Token.

Updating a sent card — [更新应用发送的消息卡片](https://open.feishu.cn/document/server-docs/im-v1/message-card/patch?lang=zh-CN):

- **Both the old and the new card must declare `config.update_multi: true`** (shared card). Our cards do not set it — see the risk in §4.
- Only messages ≤ 14 days old; 5 QPS per message; 1000/min, 50/s overall; card ≤ 30 KB; not for batch-sent or "visible to some" cards; scope `im:message` / `im:message:send_as_bot` / `im:message:update`.

### 2.4 Streaming cards (CardKit)

Sources: [流式更新卡片 (overview)](https://open.feishu.cn/document/cardkit-v1/streaming-updates-openapi-overview?lang=zh-CN), [流式更新文本 API](https://open.feishu.cn/document/cardkit-v1/card-element/content?lang=zh-CN).

- Create a card entity (`POST /cardkit/v1/cards`, JSON **2.0** only) with `config.streaming_mode: true`, send it as `interactive` by `card_id`, then `PUT .../cards/:card_id/elements/:element_id/content` with the full text each time; a text extending the old one renders with a typewriter effect. A strictly increasing `sequence` is required.
- In streaming mode the per-message PATCH QPS limit does not apply. Streaming mode auto-closes after ~10 min (error 200850 / 300309, reopen via settings). Until closed with `PATCH .../settings {"streaming_mode": false}` the chat list shows "生成中…" — this is the platform's "processing" indicator.
- Client 7.20–7.22: default print parameters only; ≥ 7.23 configurable.
- Scope: `cardkit:card:write`. SDK has `service/cardkit/v1` (`card.Create/Settings/Update`, `cardElement.Content/Patch/...`).
- Practice notes: [知乎](https://zhuanlan.zhihu.com/p/2062835302134293771), [CSDN](https://blog.csdn.net/qq_34846662/article/details/157552376).

### 2.5 Other features

- **Message shortcut (消息快捷操作)** — [guide](https://open.feishu.cn/document/client-docs/extensions/message-shortcut?lang=zh-CN): adds an app to a message's "…" menu, but it opens a landing page (web app / gadget). Needs a hosted page; not a bot event. Out of scope.
- **Slash commands**: Feishu has no native `/` command registration for bots. Our text `/cmd` parsing is the only way; that is what the stub's comment wrongly called "quick actions".
- **Group vs p2p**: in groups the bot receives only messages that @mention it (scope `im:message.group_at_msg:readonly`) unless granted all group messages; the menu does not exist in groups; card presses carry `open_chat_id` (`oc_…`) in both. One-to-one chats are keyed by the user's id in our adapter (`convertLarkMessageToCore`), so a menu event maps onto the same chat id.
- **Other bot events in SDK v3.14.0** usable later: `im.chat.access_event.bot_p2p_chat_entered_v1` (user opens the bot chat — a natural "welcome / pair" moment), `im.chat.member.bot.added_v1` (bot added to a group).
- **Long connection security** — [使用长连接接收事件](https://open.feishu.cn/document/server-docs/event-subscription-guide/event-subscription-configure-/request-url-configuration-case?lang=zh-CN), [使用长连接接收回调](https://open.feishu.cn/document/event-subscription-guide/callback-subscription/step-1-choose-a-subscription-mode/configure-callback-request-address?lang=zh-CN): authenticated once at connect with App ID/Secret; frames are encrypted in transit; no decrypt/verify step and no public URL. Webhook mode would need Verification Token + Encrypt Key + signature checks (the SDK's `dispatcher.NewEventDispatcher(token, encryptKey)` does them).
- **One-click registration presets** — SDK `scene/registration` `AppAddons` can pre-fill **public** scopes, events (e.g. `application.bot.menu_v6`) and callbacks (`card.action.trigger`) on the confirmation page. The menu items themselves are not part of it.

## 3. Feature → use-case map

| Use case | Today | Feishu feature that fits | Size |
|---|---|---|---|
| New / stop / status / verbose in a DM | typed `/new` … | Bot menu, push event → command | Small |
| Same, zero code | — | Bot menu, "send text" action with label `/new` | None (console only), label = command word, client ≥ 7.22 |
| Bind DM to folder / project | `/dir`, `/project`, `/cd` → button pickers | Menu item → existing picker card | Small (reuses pickers) |
| Switch thread / follow | `/session N` | Menu → status card with buttons | Medium |
| Show status | `/status` text | Status card (buttons: Stop, New, Verbose) refreshed by Restate | Medium |
| Approve / answer question / decision card | buttons + text replies (works) | Same; plus `input_value` / form for free-text answers, toast on press | Medium (forms need 2.0) |
| Choose profile | not in IM | `select_static` in a card | Medium, needs a command first |
| Processing state | reaction + separate banner and done card | CardKit streaming card ("生成中…", typewriter), one card per turn | Large |
| Group chats | typed `@bot /cmd`, cards | No menu in groups; cards only | — |

## 4. Risks found while reading

1. **`update_multi` missing** on every card we send. Per the PATCH doc both versions must set it; Restate (taking down approval buttons, rewriting "Started …") may fail or update only for some viewers, most visibly in groups. Not verified on a real tenant.
2. **README overstates**: "Quick actions (`/` menu) ✅", "Edit ✅", "Delete ✅" are not true.
3. **`VerifyWebhook` returns true** and the webhook/card placeholders are dead code; harmless while unrouted, dangerous if someone routes them.
4. **No event dedupe**: a redelivered event would run a command twice. Today the handlers ack fast, so it is theoretical; a menu "stop"/"new" makes it matter a bit more.

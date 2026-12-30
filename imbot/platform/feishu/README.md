# platform/feishu

Feishu (飞书) bot implementation using the official
[Lark OpenAPI SDK](https://github.com/larksuite/oapi-sdk-go).

## Authentication

**Type:** `oauth`

Create a **self-built app** in the [Feishu Open Platform](https://open.feishu.cn/),
enable the required permissions, and copy the **App ID** and **App Secret**.

```go
Auth: core.AuthConfig{
    Type:         "oauth",
    ClientID:     "cli_xxxxxxxxxxxxxxxx",    // App ID
    ClientSecret: "xxxxxxxxxxxxxxxxxxxxxxxx", // App Secret
}
```

## Configuration

```go
&core.Config{
    Platform: core.PlatformFeishu,
    Auth: core.AuthConfig{
        Type:         "oauth",
        ClientID:     os.Getenv("FEISHU_APP_ID"),
        ClientSecret: os.Getenv("FEISHU_APP_SECRET"),
    },
}
```

No additional options are required for standard usage.

## Connection model

`Connect` performs two steps:

1. **Authentication check** — calls `GetTenantAccessTokenBySelfBuiltApp` to
   verify the credentials immediately.
2. **WebSocket long connection** — starts `larkws.Client` which maintains a
   persistent WebSocket to Feishu's event-push endpoint
   (`open.feishu.cn`). Events are dispatched by `dispatcher.EventDispatcher`.

No public inbound webhook URL is required; the bot initiates the connection.

## ID routing

`SendMessage` automatically selects `receive_id_type` from the target ID's
prefix (Feishu writes the ID kind into the prefix):

| Prefix | `receive_id_type` | Meaning |
|---|---|---|
| `oc_` | `chat_id` | Conversation (group or one-to-one) |
| `ou_` | `open_id` | User, scoped to this app |
| `on_` | `union_id` | User, scoped to the app developer |
| *(contains `@`)* | `email` | Email address |
| *(no prefix)* | `user_id` | Tenant-assigned user id |

## Capabilities

| Feature | Supported |
|---|---|
| Send text | ✅ |
| Send media (image, audio, video, document) | ✅ |
| Interactive cards with buttons (`core.ActionSet`) | ✅ shared cards (`update_multi`) |
| Card button callbacks (`card.action.trigger`) | ✅ |
| Restate a sent card (`Restate`, card PATCH) | ✅ needs new text; cards only |
| Bot custom menu (机器人自定义菜单) clicks | ✅ one-to-one chats, see below |
| Reactions | ✅ |
| Edit message (`EditMessage`) | ❌ not implemented |
| Delete message (`DeleteMessage`) | ❌ not implemented |
| `/` command list registered with the platform | ❌ Feishu has none; `/cmd` text is parsed by the consumer |
| Text limit | 40 000 chars |

## Bot custom menu

Feishu has no API to install a bot menu: it is set in the developer console
(应用能力 → 机器人 → 机器人自定义菜单) and appears only in the one-to-one chat
with the bot. An item whose action is **推送事件 (push event)** sends
`application.bot.menu_v6` over the long connection with the `event_key` typed
in the console and the user who clicked — no chat id.

The bot accepts `cmd:<name>` only for `project`, `session`, `new`, `stop`,
`status`, `dir` and `help`, with no arguments:
the click is emitted as the text `/<name>` from that user in their one-to-one
chat (chat id = their `user_id`, else `open_id`, like their messages), with
`Metadata["via"] = "menu"` and no message id. Other keys are ignored and a
redelivered event id is dropped. Subscribe the event under 事件与回调 and
publish a new app version for menu changes to take effect.

The items Remote expects are listed in `.design/im-feishu-menu-and-cards.md`.
Only commands that need no argument belong in the menu: `btw`, which needs its
question, is deliberately left out and stays typed (`/btw <question>`).

## Files

| File | Purpose |
|---|---|
| `feishu.go` | `Bot` struct, lifecycle, send/react; receive-id routing; `Domain` (feishu/lark) |
| `adapter.go` | Converts Feishu/Lark event payloads → `core.Message` |
| `types.go` | Feishu-specific event and payload structs |
| `action_render.go` | Renders a `core.ActionSet` as a Feishu action card |
| `card_render.go` | `CardRenderer` — converts a platform-neutral card into Feishu card JSON |
| `card_callback.go` | Handles card button-press callback events |
| `bot_menu.go` | Turns bot custom menu clicks (`cmd:<name>`) into commands |
| `registration.go` | One-click app registration (QR-based provisioning) outcome types |

# platform/weixin

WeChat (微信) personal and official account bot implementation using the
[tingly-dev/weixin](https://github.com/tingly-dev/weixin) SDK.

## Authentication

**Type:** `token` (combined format)

Credentials are sourced from multiple `AuthConfig` fields that are reused for
WeChat-specific semantics:

| `AuthConfig` field | WeChat meaning |
|---|---|
| `Token` | `"bot_id:token_key"` combined token string |
| `AccountID` | WeChat bot / account ID |
| `AuthDir` | WeChat user ID |

```go
Auth: core.AuthConfig{
    Type:      "token",
    Token:     "mybot:secretkey123",
    AccountID: "mybot",
    AuthDir:   "target_user_id",
},
```

## Configuration

```go
&core.Config{
    Platform: core.PlatformWeixin,
    Auth: core.AuthConfig{
        Type:      "token",
        Token:     os.Getenv("WEIXIN_TOKEN"),
        AccountID: os.Getenv("WEIXIN_BOT_ID"),
        AuthDir:   os.Getenv("WEIXIN_USER_ID"),
    },
    Options: map[string]interface{}{
        // Required: base URL of the WeChat gateway service.
        "baseUrl": "https://weixin-gateway.example.com",
        // Alternative key name also accepted:
        // "base_url": "https://weixin-gateway.example.com",
    },
}
```

## Connection model

The bot wraps `wechat.WechatBot` from the tingly-dev weixin SDK and receives
messages by **HTTP long-polling** `ilink/bot/getupdates` on the configured
`baseUrl` (sends are plain POSTs). Each bot is associated with a single WeChat
account identified by `accountID`.

The SDK owns the receive loop, as with WeCom: `receiveMessages` calls
`WechatBot.Run`, and `sdkEventHandler` (`events.go`) maps what it reports onto
the bot. `Run` never gives up on a failed poll. It keeps the sync buffer,
backs off with jitter (1s doubling to 30s), uses the server's long-poll
timeout, and caches each message's `context_token` for replies. The SDK's own
HTTP transport drops stale keep-alive connections after a transport error.

- Three failed polls in a row (`reconnecting` events) set the status error
  (`cannot reach Weixin: …`) and emit one error event; `reconnected` clears
  it (`core.BaseBot.ReportReconnecting`/`ReportReconnected`, shared with
  WeCom).
- Errcode -14 (`session_paused`) marks the bot paused until the retry time,
  set with `sessionPauseSeconds`; `session_resumed` clears that.
- A panic in the message path is recovered per message and does not end
  polling.

## Capabilities

| Feature | Supported |
|---|---|
| Send text | ✅ |
| Send media (image, audio, video, document) | ✅ |
| Basic message routing per account | ✅ |
| Reactions | ❌ |
| Edit / Delete message | ❌ |

## Files

| File | Purpose |
|---|---|
| `weixin.go` | `Bot` struct, lifecycle, send methods; React/Edit/Delete return "not supported" |
| `events.go` | `sdkEventHandler`: SDK poll events → messages, status and error events |
| `adapter.go` | Converts WeChat message types → `core.Message` |
| `pairing.go` | `InteractionHandler` — QR-code login and account management for a provisioned bot |
| `qr_client.go` | `QRClient` — provisions bot credentials via the Weixin iLink QR onboarding flow |

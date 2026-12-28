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

The poll loop never exits on a failed poll. It keeps the sync buffer and
retries after a capped, jittered backoff (1s doubling to 30s, reset on
success). After a transport error (reset, EOF, timeout) it closes the idle
keep-alive connections of `http.DefaultTransport`, which the SDK uses for
every call, so the next request dials afresh instead of reusing a connection
over the path that just broke. Three failures in a row set the bot status
error (`cannot reach Weixin: …`) and emit one error event; the first good poll
clears it. Errcode -14 (session expired) is handled separately: polling pauses
for `sessionPauseSeconds`.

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
| `poll_retry.go` | Backoff, idle-connection flush and status reporting for failed polls |
| `adapter.go` | Converts WeChat message types → `core.Message` |
| `pairing.go` | `InteractionHandler` — QR-code login and account management for a provisioned bot |
| `qr_client.go` | `QRClient` — provisions bot credentials via the Weixin iLink QR onboarding flow |

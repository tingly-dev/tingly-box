# Security: Design Decisions

> Audience: tingly-box backend contributors. This document records
> security-relevant policy decisions, one section per decision.

---

## Random default authentication tokens

### Problem

tingly-box gates its Web UI and control-plane API behind a `UserToken`,
and its model proxy behind a `ModelToken`. Historically both had
well-known compile-time defaults — `tingly-box-user-token` and
`tingly-box-model-token` — defined in `internal/constant/constant.go`.

A fresh install would write the literal default string into
`config.json` and use it as the operative credential. Because the value
is public (in the source tree, in every release binary), anyone who can
reach the loopback port on a brand-new box can log in as the operator.
For a gateway that proxies developer LLM traffic and stores upstream
provider keys on the operator's behalf, that is the wrong default.

An earlier mitigation added secure-random generation
(`config.GenerateUserToken`, 32 bytes from `crypto/rand`, hex encoded,
`tb-user-` prefix → 256 bits of entropy) and a startup warning when the
default string was detected — but **three code paths still wrote the
well-known constant**:

1. `NewConfig`: on `crypto/rand` failure, fell back to `DefaultUserToken`.
2. `NewConfig`: on JWT-generation failure for the ModelToken, fell back
   to `DefaultModelToken` (a separate bug then immediately overwrote
   that with an empty value, corrupting rather than weakening the
   config).
3. `CreateDefaultConfig` (the actual first-run path most installs took):
   unconditionally assigned `c.UserToken = constant.DefaultUserToken`
   without ever calling the random generator.

### Policy

A configuration that does not already contain a `user_token` or
`model_token` MUST receive a fresh cryptographically random value before
it is persisted. There is no "safe default" fallback string.

If `crypto/rand.Read` fails, bootstrap returns an error and the process
exits. Booting with a known-weak token is a worse failure mode than
refusing to boot.

| Path                                            | UserToken                                 | ModelToken                                  | On generator error |
|-------------------------------------------------|-------------------------------------------|---------------------------------------------|--------------------|
| `NewConfig` — no token on an existing config    | `GenerateUserToken()` → `tb-user-<64 hex>` | `GenerateModelToken()` → `tb-model-<64 hex>` | Return error       |
| `CreateDefaultConfig` — true first run          | `GenerateUserToken()` → `tb-user-<64 hex>` | `GenerateModelToken()` → `tb-model-<64 hex>` | Return error       |

The model token used to be `"tingly-box-" + JWT`. On a first run that JWT
was signed before `JWTSecret` was set (an empty HMAC key) and its only
variable claims were the issue time, so anyone who could guess the install
second could rebuild it. A token must be random, not derived; signing it
adds nothing because tokens are compared as strings, never verified.

`JWTSecret` and `multi_tenant.api_token_secret` are generated as 32 bytes
from `crypto/rand` (hex) when empty. Older versions generated them from the
clock; existing values are left as they are (see "No time-based checks").

`config.json` holds every token and secret, so `Save` writes it `0600` and
tightens an existing `0644` file. Token checks use a constant-time compare
(`middleware.TokenEqual`).

### Legacy installs

**There are no default tokens** (decision 2026-12-15). The two
`Default*Token` constants in `internal/constant/constant.go` are only the
strings older versions shipped, kept so startup can recognise them
(`config.ensureTokens`, `internal/config/token_bootstrap.go`):

- An **empty** token gets a random one.
- A token that still holds a **well-known default**
  (`tingly-box-user-token`, `tingly-box-model-token`) is replaced at startup,
  with a log line saying why: a known token is no credential, and the CLI
  binds every interface by default. A new user token is printed with its
  `/login/<token>` link, as on a first run; a replaced model token gets a
  `SECURITY` banner telling the operator to re-apply client configs, since
  those clients now get 401.
- **Any other value is kept.** Tests that need a known token write a strong
  one into `config.json` before starting the server
  (`tests/test_automation.py`) or read `config.json` after startup
  (`internal/protocoltest`, `tests/stress/soak.py`). A switch to keep legacy
  tokens and env vars that set a token were both tried and dropped.

**No time-based checks** (decision 2026-12-15, to keep this change small).
Not detected: a model token that an older first run derived from the install
time (`"tingly-box-" + JWT`), and clock-derived `jwt_secret` /
`api_token_secret`. Users of those installs can reset the model token in
System > Access Control. A warning for tokens older than 30 days was
considered acceptable but left out; it would need a per-token reset date in
`config.json`.

### Why keep the default constants at all

Deleting them would silently break:

- The detection branch in `NewConfig` and the `is_default` flag exposed
  by `GetUserToken` to the Web UI.
- The "real token vs test token" assertion in
  `internal/servertest/server_test.go`.

The right read of these constants today is *"the string we look for in
older configs"*, not *"the value we hand out to new configs"*. Renaming
to make that clearer is a follow-up.

### Web UI token lifecycle

The browser keeps the user token in `localStorage` (`user_auth_token`, per
origin) and sends it as `Authorization: Bearer` on every control-API call,
streams included (fetch, not `EventSource`). Two rules keep a valid session
from looking expired:

- At startup only a **401** from `/api/v1/auth/validate` drops the stored
  token. A 5xx or proxy 502/503 (tingly-box restarting behind a reverse
  proxy) keeps it.
- A 401 on any control-API response (`coalescedFetch`, `projectsFetch`)
  re-validates the token stored *now* (another tab may have reset it) and
  only then opens the "log in again" prompt (`services/authState.ts`).

### Out of scope (follow-ups)

- No rate-limiting on the Web UI login endpoint. Brute-force protection
  rests entirely on token entropy. Acceptable at 256 bits; if we ever
  shorten the token, rate-limiting must come in first.

### Files involved

| File                                       | Role                                                                                  |
|--------------------------------------------|---------------------------------------------------------------------------------------|
| `internal/constant/constant.go`            | Holds `DefaultUserToken` / `DefaultModelToken` — detection-only, not fallback.        |
| `internal/config/util.go`           | `GenerateUserToken`, `GenerateModelToken`, `GenerateSecureToken`, `IsDefaultToken`.   |
| `internal/config/config.go`         | `NewConfig` bootstrap and `CreateDefaultConfig`. Both refuse legacy defaults.         |
| `internal/server/server_webui_api.go`            | `GetUserToken` (exposes `is_default`), `ResetUserToken`, `ResetModelToken`.           |
| `internal/servertest/server_test.go`      | Distinguishes real vs test tokens via the legacy default string.                      |

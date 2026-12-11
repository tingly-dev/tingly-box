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

`JWTSecret` and `multi_tenant.api_token_secret` are 32 bytes from
`crypto/rand` (hex). Older versions wrote `time.Now().UnixNano()`; startup
replaces such a value (empty, or ≤ 20 decimal digits) silently, because
nothing verifies a signature made with it.

`config.json` holds every token and secret, so `Save` writes it `0600` and
tightens an existing `0644` file. Token checks use a constant-time compare
(`middleware.TokenEqual`).

### Legacy installs

The two `Default*Token` constants are retained in
`internal/constant/constant.go`, but their **only** remaining purpose is
detection. On startup, if `cfg.UserToken == constant.DefaultUserToken`,
or the model token is the guessable legacy form
(`config.IsPredictableModelToken`: the JWT verifies with an empty key),
we emit a multi-line `SECURITY WARNING` pointing the operator at the
rotation flows:

1. Web UI → System page → Access Control → "Reset user token".
2. CLI: `tingly-box auth token --reset` (planned).

We deliberately do **not** silently rotate at startup:

- The operator may have automation, bookmarks, or other clients pinned
  to the existing value. Rotating without consent would lock them out
  of their own box on an unrelated upgrade.
- A persistent warning is more likely to drive rotation to completion
  than a one-shot silent rewrite the operator never sees.

Rotation is already wired server-side in
`internal/server/server_webui_api.go` (`ResetUserToken`, `ResetModelToken`);
both routes require an authenticated session, so a legacy-default
holder can rotate from inside the Web UI without any out-of-band trust
bootstrap.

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

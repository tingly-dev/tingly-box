# Quota freshness: a kept reading is for people, not for decisions

> Status: **proposed** (2026-12-20), waiting for the user's choice of option.
> Applies to: `ai/quota`, everything that calls `Manager.GetQuota` / `ListQuota`,
> `internal/protocolserver/quota.go` (relay), `internal/server/limits.go`,
> `internal/routing/stage_smart_routing.go`, `internal/server/module/{statusline,scenario,providerquota,provider}`,
> `internal/command/quota.go`, and the frontend quota components.
> Related: `.design/quota-backoff.md` §5 (keep last reading on failure),
> `.design/quota-semantics.md`, `.design/quota-relay.md`.

## 1. Problem

When a quota fetch fails (401/403, a key without quota scope, or any other
failure), `GormStore.Save` keeps the last good reading and only swaps in
`LastError` / `LastErrorAt` (`ai/quota/store.go` `Save`). People can still look
at that reading. `quota-backoff.md` §5 already says such a reading is
**display only, not for decisions**.

That rule is enforced **by each reader on its own**: every caller has to
remember `usage.LastError == ""`. Two callers forgot, and an old reading is
treated as current quota:

| Leak | Where | Effect |
|---|---|---|
| **Relay strips the error** | `internal/protocolserver/quota.go` `HandleScenarioQuota` → `ai/quota/relay.go` `RelayUsage` | The central box puts the kept windows into the relay with no `last_error`. The edge's `tingly_box` fetcher stores the result as a fresh, error-free snapshot. The edge's smart routing, `quota_percent` limits and status line then act on it as current. |
| **`quota_percent` limits block on it** | `internal/server/limits.go` `wireLimitsQuota` | `usage.Pct(WindowKindLimit)` without a `LastError` check. A kept 95% reading can block an account for hours after the key lost quota scope, even though "unknown never blocks" is the stated rule. |

A third gap is age. A row **without** an error can still be old. This happens
when quota fetching is turned off for that provider
(`Config.Providers[name].Enabled=false`), the provider is disabled, or the
refresher is not running. `GetQuota` never fetches, and no decision path checks
`FetchedAt` / `ExpiresAt`. So "no error" does not mean "current".

Both leaks are reproduced by tests that fail on main (skipped unless
`TB_STALE_QUOTA_REPRO=1`):

- `ai/quota/stale_repro_test.go` `TestStaleQuotaRepro_RelayLaundersKeptReading`
  (real `Manager` + `GormStore`: one good fetch at 95%, then a 403; `RelayUsage`
  of what `GetQuota` returns reports 95% used with `last_error=""`).
- `internal/server/limits_stale_quota_test.go`
  `TestStaleQuotaRepro_LimitsQuotaPercentBlocksOnKeptReading` (verdict
  `blocked/quota` on a 403 reading that is 3 h old).

## 2. Consumer map

"Kept?" means the consumer can receive the last-known reading after a failed
fetch. "Tells apart?" means it can tell that reading from a fresh one.

| Consumer | Code | Audience | Kept? | Tells apart? | Today |
|---|---|---|---|---|---|
| Smart routing `service_quota` | `internal/routing/stage_smart_routing.go:415` | decision | yes | yes, `LastError==""` | OK on error; **no age check** |
| Limits `quota_percent` | `internal/server/limits.go:36` (`wireLimitsQuota`) → `internal/limits/registry.go` | decision | yes | **no** | **leak** (repro) |
| Relay `GET /tingly/:scenario/quota` | `internal/protocolserver/quota.go:55`, `ai/quota/relay.go` | another box's decisions and display | yes | **no, error dropped** | **leak** (repro) |
| Edge `tingly_box` fetcher | `ai/quota/fetcher/tinglybox.go` | stores what the relay sent | n/a | **no**: an old central reading arrives looking fresh | inherits the leak |
| Auto-claim rewards | `ai/quota/redeem.go:149` `AutoRedeem` | decision | yes | yes | OK |
| `Summary` "warning" count | `ai/quota/manager.go:258` | display, aggregate | yes | yes | OK |
| Terminal status line (Claude Code statusline script → `/statusline`) | `internal/server/module/statusline/handler.go:46` `quotaForStatusLine` (`populateQuotaData`, `buildQuotaInline`) | shown in the agent's terminal | yes | yes, hides it | OK on error; **no age check** |
| Session route `GET /scenario/:scenario/route` (Projects session QuotaCard / SessionQuotaRing, `RouteStatusLine`) | `statusline/handler.go:534` `ResolveRoute` → `scenario/models.go:179` | person (web) | yes | **no**: `RouteQuotaSegment` has no error or age field | shows an old reading as current |
| Provider quota API `/api/v1/provider-quota[/:uuid\|/batch\|/summary\|/history]` | `internal/server/module/providerquota/handler.go` | UI, Python SDK (`sdk/python/tingly/client.py`), any script holding the admin token | yes | only if the reader checks `last_error` / `last_error_at > fetched_at` | raw |
| Provider models API (quota attached) | `internal/server/module/provider/handler.go:538,579` | UI (ModelsPanel) | yes | same, raw `ProviderUsage` | raw |
| CLI `tingly-box quota` | `internal/command/quota.go:254` `printQuotaDetails` | person, or an agent running it through Bash | yes | partly: a `Status: Error:` header, but the windows below are printed like current ones | ambiguous |
| UI credentials / quota menu (`QuotaCell` via `ProviderQuotaPanel`, `QuotaMenu`) | `frontend/src/components/credential/QuotaCell.tsx:195` | person | yes | yes: dims on `last_error` or age > 1 h, error in tooltip | OK |
| UI routing graph | `frontend/src/components/nodes/ServiceNodeQuota.tsx:41` | person | yes | **only by age > 1 h**, ignores `last_error` | a 403 reading from 10 min ago looks current |
| UI dashboard history | `frontend/src/components/dashboard/QuotaHistoryView.tsx:90` | person | history rows | yes, skips error rows | OK |
| UI ModelsPanel | `frontend/src/components/model-select/ModelsPanel.tsx:140` | person | yes | partly (`last_error` hides the raw row only) | partial |
| Projects prompts / thread tools / Projects MCP / other MCP tools | — (`grep quota` in `projects/`, `remote/`, `internal/mcp` finds no provider-quota reader) | agent | — | — | **no consumer today** |
| `quotawindow` worker | `internal/worker/quotawindow` | sends hourly nudges, reads no snapshot | — | — | n/a |

So **no agent prompt, tool or MCP server reads provider quota today**. The
agent-facing exposure is indirect:

- routing and limits decisions taken for the agent's requests;
- the relay into another box;
- the raw HTTP API and CLI that an agent with shell access can call.

## 3. What a snapshot carries today

`ProviderUsage` (`ai/quota/types.go`):

- `FetchedAt`: time of the last **successful** read. It stays unchanged on a failure.
- `ExpiresAt`: set by each fetcher to fetch + 5 min. It stays unchanged on a failure.
  Only `IsExpired()` reads it, and nothing in a decision path calls that.
- `LastError` / `LastErrorAt`: the newest failure. `LastErrorAt > FetchedAt`
  means "the latest attempt failed and the reading is old".
- `Backoff`: runtime only.

There is **no freshness flag** and **no failure classification**. 401, 403,
"no quota scope", 5xx, timeout and parse errors are all a free-text `LastError`
(by design, `quota-backoff.md` §6). "Keep last" is the
`usage.LastError != "" && !usage.hasReading()` branch in `GormStore.Save`.
`Manager.saveUsage` re-reads the stored row so the refresh response matches it.

## 4. Options

### A. One freshness verdict computed on read, and a decision-only accessor (recommended)

- `ai/quota` gets
  `func (p *ProviderUsage) Freshness(now time.Time, ttl time.Duration) Freshness`
  with these values:
  - `fresh`: no error newer than `FetchedAt`, and `now - FetchedAt <= ttl`.
  - `stale`: no error, but older than `ttl` (refresher off, provider disabled, server was down).
  - `failed`: the newest attempt failed; the reading kept is last-known.
  - `unauthorized`: same as `failed`, but the failure was 401/403 or "no quota scope".
- `ttl` is `Config.CacheTTL`, 20 min by default. It already means "stored-data
  validity period" and is above `RefreshInterval` (5 min), so a missed tick does
  not flip a provider to stale. The fetchers' `ExpiresAt` (5 min) is not used:
  it equals the tick interval and would flap.
- `Manager.CurrentQuota(ctx, uuid) (*ProviderUsage, error)` returns the usage
  only when `fresh`. Otherwise it returns `ErrQuotaNotCurrent`, wrapping the
  freshness and reason. `routing.QuotaProvider`, `protocolserver.QuotaReader`
  and the limits `QuotaFunc` switch to it. Their interfaces lose `GetQuota`, so
  a new decision-side caller cannot reach the display read by accident.
- `GetQuota` / `ListQuota` stay for display. The JSON gains a derived,
  never-stored `freshness` field (and `freshness_reason` when not fresh).
- **Classification of `unauthorized`**: a sentinel `quota.ErrUnauthorized`.
  Fetchers wrap it on 401/403. The existing explicit cases (Fireworks, OpenRouter
  credits, tinglybox 403, Kimi 403) are the first to change. A fallback matcher
  on `status code: 401|403` covers the rest. It is stored as a short prefix on
  `LastError` (`unauthorized: …`), so no schema change is needed.
- Cost: one method plus small edits at each call site. No schema migration.
  Existing API readers keep working. The safety relies on decision code using
  `CurrentQuota`; narrowing the interfaces enforces that for the code that exists.

### B. Separate types for display and decision

- The same `Freshness`, plus a distinct `CurrentUsage` type that only
  `Manager.CurrentQuota` can construct. Routing, limits and relay accept only
  `CurrentUsage`, so the compiler rejects a display snapshot.
- Stronger than A for future code. But `Pct` / `Tightest` / `RelayUsage` /
  `QuotaSegments` get duplicated or wrapped, and the churn touches the GLM
  reset-card thread's files. It is more machinery than one rule needs.

### C. Keep the last-known reading out of the main row

- `provider_usage` always holds the latest attempt: a failure wipes the windows.
  The last good reading moves to a `last_known` JSON column (in line with
  "prefer a column over a new table"). Display endpoints merge the two.
- Fails closed: any naive reader, including the relay, external scripts and the
  Python SDK, sees no numbers after a failure.
- Costs: a migration. The UI, CLI and SDK must learn to read `last_known` to keep
  showing it. External readers lose the windows they have now (a behaviour change
  for the API). It does nothing for the "old but no error" case.

## 5. Recommendation: A

What each consumer does under A:

| Consumer | Change | What it sees when not fresh |
|---|---|---|
| Smart routing `service_quota` | `CurrentQuota` instead of `GetQuota` + `LastError` | unknown: the op passes, as today on error. Now also on age. |
| Limits `quota_percent` | `CurrentQuota` | unknown: never blocks (fixes the repro) |
| Relay | read `CurrentQuota` for each upstream. If upstreams had readings but none is current, set `last_error: "upstream quota not current"` on the relay, so the edge keeps its own last-known as `failed` instead of storing a fresh-looking empty or old one | the edge sees `failed` and its decision paths ignore it |
| Edge `tingly_box` fetcher | none needed once the relay only sends current data. It already keeps the relay's `fetched_at` (the oldest upstream reading), so freshness ages correctly on the edge | — |
| Terminal status line | `quotaForStatusLine` uses `Freshness == fresh` | nothing, as today, and now also on age |
| Session route (`/scenario/:scenario/route`) | add `freshness` and `fetched_at` to `RouteQuotaSegment`. SessionQuotaRing / RouteStatusLine render a non-fresh segment dimmed with a tooltip "Last known · updated 3h ago · not current", like `QuotaCell` | for a person: labelled last-known |
| Provider quota API, provider models API | add derived `freshness` (+ `freshness_reason`). Windows unchanged | windows plus an explicit `freshness: "unauthorized"` |
| Python SDK | regenerate the model (`sdk/python/scripts/extract_quota_schema.py`). Add `is_current` | the field |
| CLI | when not fresh, print `Last known (<freshness>: <reason>) — not current quota` above the windows instead of the bare `Status: Error:` header | an explicit line an agent cannot misread |
| UI `QuotaCell` / `ServiceNodeQuota` / ModelsPanel | dim on `freshness !== 'fresh'` from the server, replacing the client-side `STALE_AFTER_MS = 1h` and the separate `last_error` checks. Tooltip text "Last known, not current" in `text.secondary`. No accent colour, no new component (reuse the `QuotaCell` dim + tooltip) | a person sees the label |
| Auto-claim, `Summary` | switch the `LastError` checks to `Freshness` for one rule | — |
| Projects / MCP | nothing reads quota today. Rule for later: an agent-facing quota tool must use `CurrentQuota` and answer `unavailable: <freshness reason>` (for example "no permission to read quota") rather than any number | — |

**How long counts as fresh**: `CacheTTL`, 20 min by default, per provider,
measured from `FetchedAt`. A failure makes the reading non-fresh immediately,
whatever its age.

**Compatibility**:

- The stored schema is unchanged.
- JSON gains optional fields only.
- The relay stays backward-compatible: an older edge ignores `freshness`, and the
  relay now simply omits non-current upstreams.
- The frontend falls back to today's `last_error` / age logic when `freshness` is
  absent, so it can talk to an older server through the remote-host gateway.
- `routing.QuotaProvider` and `protocolserver.QuotaReader` change their method
  name. Both are internal.

**Not doing**:

- No per-error-class refresh policy (`quota-backoff.md` §6 stands).
  `unauthorized` is only a label for readers.
- No change to the history table.
- No change to what `GetQuota` returns for display.

## 6. Interaction with the GLM reset-card thread

The "Fix GLM quota reset cards parsing" thread edits
`ai/quota/fetcher/zai_glm_reset.go` (reset cards are `Breakdowns` with
`Redeem`). Option A does not touch fetchers' parsing. The only shared files are
the 401/403 wrapping lines in fetchers, and GLM's is not among the first ones.

One design contact: a kept reading can still list a reset card that is already
spent. `AutoRedeem` already skips kept readings. The manual "use" button
(`POST /provider-quota/:uuid/rewards/:id/use`) should be disabled while
`freshness !== 'fresh'`. That is a UI line in this change, not in theirs.

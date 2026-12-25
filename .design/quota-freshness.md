# Quota freshness: a kept reading is for people, not for decisions

> Status: **decided and implemented** (2026-12-20). Option A, with a 1-day freshness window (the user's pick).
> Applies to: `ai/quota`, everything that calls `Manager.GetQuota` / `ListQuota` / `CurrentQuota`,
> `internal/protocolserver/quota.go` (relay), `internal/server/limits.go`,
> `internal/routing/stage_smart_routing.go`, `internal/server/module/{statusline,scenario,providerquota,provider}`,
> `internal/command/quota.go`, and the frontend quota components.
> Related: `.design/quota-backoff.md` §5 (keep last reading on failure),
> `.design/quota-semantics.md`, `.design/quota-relay.md`.

## 1. Problem

When a quota fetch fails (401/403, a key without quota scope, or any other
failure), the store keeps the last good reading (`quota.LatestAfterSave`,
applied by `internal/db.QuotaStore.Save`). It only swaps in
`LastError` / `LastErrorAt`, so people can still look at the old reading.
`quota-backoff.md` §5 already said such a reading is *display only*.

That rule depended on every reader checking `LastError == ""` itself, and two
readers did not:

- **The relay.** `HandleScenarioQuota` passed the kept reading to `RelayUsage`,
  which dropped the error. The downstream box stored it as a fresh, error-free
  snapshot and routed on it.
- **`quota_percent` limits.** `wireLimitsQuota` read `Pct` with no check, so a
  kept 95% reading could block an account for hours after its key lost quota
  scope.

A row with no error could also be old: quota fetching turned off for the
provider, the provider disabled, or the refresher not running. Nothing on a
decision path looked at its age.

## 2. Decision

**One freshness verdict per reading, computed on read.** Decisions go through
one accessor that returns only fresh readings. Display keeps the last-known
reading and labels it.

### 2.1 The verdict (`ai/quota/freshness.go`)

`ProviderUsage.FreshnessAt(now, freshFor)` returns one of four values:

| Freshness | When |
|---|---|
| `fresh` | No failure newer than `FetchedAt`, and `now − FetchedAt ≤ FreshFor` |
| `stale` | No failure since, but older than `FreshFor` (or never read) |
| `failed` | The newest attempt failed: `LastErrorAt ≥ FetchedAt`, or `LastErrorAt` unset |
| `unauthorized` | As `failed`, but the error reads as a refused credential: the fetchers' status phrasing for 401/403 (`status 403`, `status code: 401`), unauthorized, forbidden, `permission_denied`, no quota scope, "does not share quota", no API key. A bare number or "permission" (a path, a local I/O error) does not count |

- **The window.** `Config.FreshFor`, default `DefaultFreshFor` = **1 day**.
  A failure ends freshness at once, whatever the reading's age. The fetchers'
  `ExpiresAt` (5 min) is not used for this.
- **Classifying failures.** The class is read from `LastError` text with a
  regexp. Fetchers still report failures as free text (`quota-backoff.md` §6),
  so no fetcher and no schema changed.
- **Annotation.** The Manager fills the derived JSON fields `freshness` and
  `freshness_reason` in `GetQuota`, `ListQuota`, refresh results and `Summary`.
  They are never stored.
- **`IsCurrent()`** uses the Manager's verdict when the usage carries one.
  Otherwise it judges with the default window, so a usage built elsewhere is
  not current by accident.

### 2.2 The decision read

`Manager.CurrentQuota(ctx, uuid)` returns the reading only when it is `fresh`.
Otherwise it returns a `*NotCurrentError` (wraps `ErrQuotaNotCurrent`, carries
the freshness and its reason). `ErrUsageNotFound` and `ErrProviderUnsupported`
pass through unchanged.

`routing.QuotaProvider` now declares **only** `CurrentQuota`. The smart-routing
stage and the `quota_percent` limits wiring therefore cannot reach the display
read. An answer that is not current means unknown: the `service_quota` op
passes, and `quota_percent` never blocks.

Any future agent-facing quota tool (Projects, MCP) must use `CurrentQuota`. When
the reading is not current it answers `unavailable: <freshness reason>`, never
with a number.

### 2.3 What each consumer does

| Consumer | Code | Reads | When not fresh |
|---|---|---|---|
| Smart routing `service_quota` | `internal/routing/stage_smart_routing.go` | `CurrentQuota` | unknown: the op passes |
| Limits `quota_percent` | `internal/server/limits.go` `wireLimitsQuota` | `CurrentQuota` | unknown: never blocks |
| Relay `GET /tingly/:scenario/quota` | `internal/protocolserver/quota.go` → `ai/quota/relay.go` `RelayUsage` | `GetQuota` (annotated) | the error and freshness are **kept**, see §2.4 |
| Edge `tingly_box` fetcher | `ai/quota/fetcher/tinglybox.go`, `manager.go` | stores the relay, keeps its `fetched_at` | stored with the relayed error, so the edge judges it `failed` / `unauthorized`. A relayed error neither widens the edge's backoff nor leaves it in one: the central box answered fine. |
| Auto-claim rewards | `ai/quota/redeem.go` | `FreshnessAt` | skipped |
| `Summary` warning count | `ai/quota/manager.go` | annotated | not counted |
| Terminal status line | `internal/server/module/statusline/handler.go` `quotaForStatusLine` | `IsCurrent` | shows nothing: the terminal cannot label it |
| Session route `GET /scenario/:scenario/route` | `statusline.QuotaSegments` → `scenario/models.go` | annotated | segments carry `freshness` + `fetched_at`, and the UI labels them. `limit_reached` is set only on a fresh segment: "exhausted" is a claim about now |
| Provider quota API, provider models API, Python SDK | `providerquota/handler.go`, `provider/handler.go` | annotated | windows as before, plus `freshness` / `freshness_reason` |
| CLI `tingly-box quota` | `internal/command/quota.go` | annotated | prints `Not current: last known figures from <time> (<freshness>), not current quota` above the figures, and no `✅ Status: OK` |
| UI: credentials table, quota menu (`QuotaCell`) | `frontend/src/features/credential/QuotaCell.tsx` | `freshness` | dimmed, with a "Last known, not current" line. The "use" button on a reward is hidden: a last-known reading may list a card already spent |
| UI: routing graph (`ServiceNodeQuota`) | `frontend/src/features/routing/nodes/ServiceNodeQuota.tsx` | `freshness` | ring dimmed, same tooltip line |
| UI: Projects quota ring, rail card, route status line | `SessionQuotaRing.tsx`, `QuotaCard.tsx`, `RouteStatusLine.tsx` | segment `freshness` | dimmed, same label. A last-known "limit reached" does not trigger the "quota exhausted" warning |
| UI: dashboard history | `QuotaHistoryView.tsx` | history rows | unchanged: it already skips error rows |

**One frontend rule** lives in `frontend/src/features/credential/quotaFreshness.ts`
(`isQuotaCurrent`, `NOT_CURRENT_OPACITY`):

- The server's `freshness` decides when present.
- Against an older server, it falls back to `last_error`, or an age over 1 day.
  This replaces the old client-side `STALE_AFTER_MS = 1 h`.
- A route segment with no time stays current, as before.

The label is plain `text.secondary` with no accent colour. It reuses QuotaCell's
dim (opacity 0.5) and the existing tooltips, with no new component.

### 2.4 The relay

The relay stays one `ProviderUsage` per box, so its rule is about the relay as
a whole:

- **At least one upstream is fresh:** only fresh upstreams' windows go out, and
  the relay is current. A non-fresh upstream beside them is left out, so it is
  unknown on the edge, as it would be here.
- **No upstream is fresh, but some have readings:** their last-known windows go
  out with
  - `last_error: "upstream quota not current (<freshness>)"`,
  - `last_error_at` (the newest upstream failure, or now for a merely stale reading),
  - `freshness`,
  - `fetched_at` (the oldest reading).

  The edge shows them as last-known, and its routing and limits ignore them.
- **The error names only the freshness class.** An upstream's own error text
  can carry the owner's URLs or account names, which the relay never shares
  (`quota-relay.md`).

### 2.5 Compatibility

- **Storage:** no schema change.
- **JSON:** gains only optional fields: `freshness`, `freshness_reason`, and on
  route segments `freshness` and `fetched_at`.
- **Relay:** an older edge ignores `freshness` but still sees `last_error`, so
  its existing `LastError` checks hold.
- **Frontend:** falls back as in §2.3 when talking to an older server through
  the remote-host gateway.
- **Internal interfaces:** `routing.QuotaProvider` changed its method from
  `GetQuota` to `CurrentQuota`.

## 3. Options not taken

- **B: separate display and decision types.** A `CurrentUsage` type that only
  `CurrentQuota` can construct. The compiler would enforce the rule, but it
  duplicates `Pct` / `Tightest` / `RelayUsage` / `QuotaSegments`. Narrowing
  `routing.QuotaProvider` to `CurrentQuota` gives most of the safety for a
  fraction of the churn.
- **C: keep the last-known reading in a separate column.** Every naive reader
  would fail safe, but it needs a migration, takes the windows away from
  external API readers, and does nothing for the "old but no error" case.

## 4. Not doing

- No per-error-class refresh policy (`quota-backoff.md` §6 stands).
  `unauthorized` is only a label for readers.
- No change to the history table, and no change to what `GetQuota` returns
  beyond the derived fields.

## 5. Tests

- **`ai/quota/freshness_test.go`:**
  - the `FreshnessAt` table, including the 1-day edge and the refused wordings;
  - real `Manager` + `quota.MemoryStore` (same `LatestAfterSave` rule as the
    SQLite store, whose own test is in `internal/db/quota_store_test.go`): one
    good fetch, then a 403. `GetQuota` keeps the reading as `unauthorized`,
    and `CurrentQuota` refuses it;
  - the relay keeps the error and freshness, the edge judges the relayed result
    `unauthorized`, and no upstream text leaks;
  - a fresh upstream is relayed alone beside non-fresh ones.
- **`internal/server/limits_stale_quota_test.go`:** `quota_percent` blocks on a
  current 95% reading, and stops blocking once the same reading is kept past a
  403.
- **Elsewhere:**
  - the routing mock implements `CurrentQuota` the way the Manager does;
  - statusline: a not-current reading (error, or older than a day) is hidden,
    and segments carry their freshness;
  - CLI `notCurrentLine`;
  - frontend `quotaFreshness.test.ts`, and `QuotaCard` dims a last-known window.
- **Mock UI:**
  - the Kimi provider is the refused-after-success case;
  - `?mockQuota=lastKnown` makes the session route's segments last-known.

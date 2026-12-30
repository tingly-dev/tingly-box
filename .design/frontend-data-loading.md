# Frontend data loading: what a page costs, and what was trimmed

How much the web UI downloads (JS) and asks the backend (API requests) when a
page opens, the numbers before and after the first pass of trimming, and the
rules that keep it from creeping back. The first pass changed no API shape;
the later additions below add endpoints and optional parameters (bot
capabilities in one request, the provider-catalog `view=icons` projection, the
scenario flags batch, the `5m` usage interval). The backend
dashboard-aggregation work is independent of this.

## How it is measured

`frontend/scripts/measure-data-loading.mjs` drives headless Chrome through a
**mock-mode production build** (MSW answers), so request *counts* are exactly
what the frontend sends; payload *sizes* are the mock's (the real backend's are
larger — see "Payloads"). The header of the script has the commands. Bundle
sizes come from `pnpm build` and the `<link rel="modulepreload">` list in
`dist/index.html` (that list is what ships on every first paint).

`frontend/scripts/measure-pages.mjs` does the same against a **real server**
(every host area, cold and `NAV=1` in-app transitions, long tasks, idle; see
its header), and that is what the per-area numbers below are measured with:
[`.research/frontend-requests-2026-12.md`](../.research/frontend-requests-2026-12.md)
has the setup, the seeded database and the before/after tables for every page.

## Result (first pass)

Eager JS + CSS (everything `index.html` loads before any page code), minified:

| | files | raw | gzip |
|---|---|---|---|
| before | 36 | 2,187 KB | 636 KB |
| after | 36 | 1,330 KB | 411 KB |

(−39% raw, −35% gzip.) What moved out of the eager set: the `openai` SDK
(`api` chunk 388 KB → 25 KB), the zh/ru locale bundles (`index` chunk 874 KB →
483 KB), the syntax highlighter behind the quota "Details" dialog (85 KB).

API requests on a cold load (`load` phase of the script):

| page | before | after |
|---|---|---|
| `/dashboard/today` | 23 | 22 |
| `/dashboard/users` | 23 | 21 (+1 when switching axis) |
| `/dashboard/quota-history` | 19 | 18 |
| `/agent/claude_code` | 43 | 30 |
| `/credentials` | 25 | 19 |

Dashboard, "By Request" tab, two visits: 4 requests / 169 KB → 4 / 115 KB on
the mock (120 records); a real range with >500 records used to send a
500-row sample *and* then page one again, now one 50-row page.

Idle (95 s, tab visible): unchanged — `info/health` every 30 s, `projects`
every 30 s (the rail's waiting dot), plus page-specific 15–30 s pollers that
were already visibility-gated.

## What changed and why

- **`openai` SDK loaded on first use** (`services/modelApi.ts`). It is only
  needed to build an image/prompt client, but `api.ts` imports `modelApi` for
  the model-list calls, so the whole SDK rode in the eager `api` chunk.
- **Non-English locales load on demand** (`i18n/index.ts`). `en` stays bundled
  as the fallback; `zh`/`ru` come through an inline i18next backend module.
  `main.tsx` waits for `i18nReady` so the first paint is translated, and
  `changeLanguage()` resolves after the load, so there is no flash of keys.
  Only the `translation` namespace is fetched; other namespaces (Projects adds
  its own with `addResourceBundle`) are untouched.
- **Quota raw-response dialog is lazy** (`LazyQuotaRawResponseDialog`). It is
  reached from quota cells in the always-loaded layout but pulls the syntax
  highlighter; it now loads on first open and stays mounted afterwards.
- **Concurrent identical GETs share one request** (`services/coalescedFetch.ts`,
  wired into the generated client and `controlFetch`). Several components each
  fetch the same list on mount (`/config` was sent 7× on `/credentials`).
  Entries live only while the request is in flight; any mutation clears them;
  callers get their own `Response` clone; a caller's abort does not cancel the
  shared request.
- **A few repeated reads are reused for 5 s** (`services/readCache.ts`:
  providers, the model token, a scenario's config and string flags). In-flight
  sharing cannot catch asks that are a moment apart (the dashboard filter bar
  and its tables both read providers). Entries are dropped when any mutation
  goes through the API client, callers get a `structuredClone`, and
  `getProviders({ fresh: true })` bypasses it (the dashboard's refresh button).
  Only a change made *elsewhere* (another tab, the CLI) can show up ≤5 s late.
- **"By Request" asks the server for the page on screen**
  (`RequestsView`, `useDashboardData`). It used to fetch a 500-row sample and
  page it locally; with >500 records it then fetched page one again, so the
  sample was pure waste. Filtering by status is now a request instead of a
  local filter.
- **Team usage loads only the visible axis's detail**
  (`useRosterAxis({ enabled })`). Three detail queries ran on load for one
  visible table. A detail already loaded for the same row/range is kept when
  an axis is shown again; a freshly shown axis reports "loading" from its
  first render.
- **Health check skips hidden tabs** and re-checks the moment the tab is
  visible again (`HealthContext`).
- **Provider catalog: a slim projection for logo-only pages** (2026-12,
  `?view=icons`). `GET /api/v2/provider-catalog` is 97 KB of JSON in the
  embedded catalog (16.7% of it is everything except the `models` array) and
  was fetched on module import, because every page that draws a provider logo
  reaches the shared catalog module. The dashboard, quota history and
  agent/team pages read it only to map a provider's API host to a logo; they
  now ask for `?view=icons`, the same envelope reduced to `id`, `icon`,
  `auth_type`, `canonical_domain` and the two base URLs: 16,259 B, 16.7% of
  the full list (mock: 8,939 B → 2,374 B). `services/providerIconCatalog.ts`
  owns that read (`utils/providerIcon.ts` falls back to the full catalog while
  it is not loaded), and stands down when the page already reads the full one.
  The full list now loads only where it is read: the credentials page, and
  the provider pickers — `ProviderFormDialog`'s hook is gated on `open`, so a
  page that merely mounts the dialog stack no longer pays for it. Mock-mode
  request counts are unchanged (21 / 17 / 33 / 18 on dashboard-today,
  quota-history, agent and credentials); the mock's catalog is a slice, so
  the bytes it reports understate the ~81 KB saved per icon-only page in a
  real catalog.
- **Returning visitors revalidate the stable boot reads instead of
  re-downloading them** (`internal/server/module/etag`, `services/openapi.ts`).
  Teams, scenario descriptors, the MCP config and the provider catalog answer
  with a content-hash ETag and `Cache-Control: private, no-cache`, and those
  four frontend reads ask the HTTP cache to revalidate (`cache: 'no-cache'`),
  so an unchanged read is a 304 with no body. The provider catalog alone is
  ~97 KB on a cold read. A change — a new team, an edited MCP config — makes
  the next conditional read a full 200 with a new ETag. The slim
  `?view=icons` projection carries the same ETag, so a logo-only page's reload
  is a 304 too.

## Second pass: every page, not only Workspace (2026-12)

Numbers and method: [`.research/frontend-requests-2026-12.md`](../.research/frontend-requests-2026-12.md).
The catalog was by far the biggest repeated read: 95 KB (17.7 KB gzipped) on
every first load, for a module most pages never use. Host pages drop from
~100 KB to ~5 KB; the pages that really read the catalog (credentials, agent,
team, the dashboard once it has provider rows) keep it.

- **The provider catalog loads on first use, not on import**
  (`services/serviceProviders.ts`). `subscribeToProviders` starts the fetch, so
  only a picker, logo or filter that mounts pays it. Never fetch from module
  top level: the layout reaches this module through the quota menu's logo
  chain, which made the import itself a per-page request.
- **`/info/version/check` has one checker per server** (`info.NewHandler` owns
  it; the checker is mutex-guarded and remembers a failure for 5 min). A
  per-request checker meant every page load did a registry round trip and paid
  both 10 s timeouts offline.
- **A POST that only reads keeps the read cache** (`coalescedFetch`'s
  `{ readOnly: true }`, passed as `fetch: readOnlyFetch` on the typed call). The quota
  batch query is one; as a plain POST it dropped every 5 s cached read and
  made the agent page read providers, its scenario and four string flags
  twice.
- **A status hook with inputs waits for them**
  (`useClientConfigStatus(tool, deps, enabled)`); the agent page passes
  `!isLoading`, so it reads the status after the rules arrive instead of also
  before.
- `readCache` covers `getVersion` and `getWebToolSetup` (the version context
  and an agent page's launch command both read the version; each plugin strip
  reads the setup).
- **A page's flags are one read** (`GET /scenario/:scenario/flags`,
  `api.getScenarioFlags`). An agent's plugin strip read four string flags as
  four requests; the batch route answers all registered flags (bool and string)
  through the same getters as the per-flag endpoints, so they cannot disagree.
  The experimental-features page no longer reads at all: it renders the three
  global flags from `FeatureFlagsContext`, which already has them from the
  startup token check (its toggle keeps an optimistic value until the context
  re-reads). Only a 404 disables the batch route for the session (remembered,
  not re-probed); a failing server reports the failure instead of falling back
  to an "all off" answer.
- **One-day charts ask for five-minute buckets** (`GET /usage/timeseries?interval=5m`;
  `internal/db` buckets in SQL). The chart already drew five-minute buckets by
  folding the minute series client-side, so the minute request was five times
  the points for data one fifth of which was drawn; the client-side fold is
  gone with it. 161.5 KB → 33.4 KB decoded on a midday "today" range.

## Rules going forward

- Call the API through `services/openapi.ts`: `controlRequest` (typed, throws
  `ApiError`), the `controlApi` envelope behind `api.*`, or `controlFetch` for a
  route the spec does not declare (`.design/frontend-refactor.md` §5.5) — that
  is what makes duplicate GETs fold together. A raw `fetch` to `/api/v1` does not
  (and does not invalidate the read cache after a write). Projects' calls go
  through `projectsFetch`, which folds its JSON GETs the same way (the typed
  client's, and any that ask for `application/json`; never an event stream
  or a download) and counts its writes as mutations
  (`projects/.design/live-updates.md`, 2026-12).
- Do **not** add a static `import` of `openai`, `recharts`, `three`, a locale
  bundle or other large libraries to code reachable from `Layout`/`App`;
  check `dist/index.html`'s modulepreload list after `pnpm build`.
- Reads worth putting behind `readCached` are cheap-to-be-stale, widely
  repeated, and invalidated by a mutation that goes through the client. Do not
  use it for anything polled faster than 5 s or for something another writer
  (server side effect, OAuth callback) changes behind the UI's back.
- A new poller: gate on `document.visibilityState`, pick ≥15 s unless a user is
  actively waiting.
- Never start a request at module top level. If a module has data a component
  reads, load it from the first subscriber (`services/serviceProviders.ts` is
  the reference) so pages that never render that component do not pay for it.
- A POST that only reads passes `fetch: readOnlyFetch` to the typed call
  (or `{ readOnly: true }` to `controlFetch` / `coalescedFetch`); otherwise it drops every readCache
  entry for nothing.
- A hook that re-reads when its inputs change should not read before its
  inputs have loaded: take an `enabled` flag (see `useClientConfigStatus`).
- After a write, change the row it touched (from the write's answer, or at
  once with a rollback on failure); don't set the page's `loading` again.
  `PageLayout` unmounts its children while `loading` is true, so a reload
  through it drops scroll position, open menus and every row's local state.
  See "Credentials: one row per action" below.
- A page that needs several scenario flags reads them with
  `api.getScenarioFlags(scenario)` in one call, not one `getScenarioFlag` /
  `getScenarioStringFlag` per key.

## Credentials: one row per action (2026-12)

Every write on `/credentials` used to end in `loadProviders()`, which set the
page's `loading` flag: `PageLayout` unmounted the whole page (blank for
<200 ms, its spinner after that), the list was read again, the edit dialogs
remounted (another `GET /config`), the quota hook re-read every provider when
the count changed, and the scroll position went back to the top.

`features/credential/useCredentialList.ts` now owns the list. Only the first read
shows the loading state. Toggle and delete change the row at once and put it
back (in its old place) if the server refuses; edit applies the provider the
`PUT` answers with (`useProviderEditDialog`'s `onUpdated` gets it); a token
refresh applies the tokens `POST /oauth/refresh` answers with; reauthorize
re-reads that one provider. Add still re-reads the list, quietly, because the
add flows (form, import, OAuth, cloud) can create several providers.
`useProviderQuota` asks only about providers it hasn't asked about yet.

Measured with `frontend/scripts/measure-credential-actions.mjs` (mock build;
the row the action works on is scrolled to mid-viewport first):

| action | requests before | after | page remounts / scroll reset |
|---|---|---|---|
| toggle enabled | 2 (`toggle`, list) | 1 | yes → no |
| edit (save unchanged) | 4 (`GET` one, `PUT`, list, `/config`) | 2 | yes → no |
| delete | 4 (`DELETE`, list, quota batch of all, `/config`) | 1 | yes → no |
| refresh OAuth token | 3 (`refresh`, list, `/config`) | 1 | yes → no |
| reauthorize (OAuth) | list + remount (by code; needs a real sign-in) | 1 `GET` of that provider | yes → no |
| add (Connect AI form) | 4 (`POST`, list, quota batch of all, `/config`) | 3 (`POST`, list, quota batch of the new one) | yes → no |
| proxy on/off, quota refresh, sort | unchanged: already row-level | | no |

There was no "test" action or manual reordering on the page; sorting is
client-side.

The same pattern (an action's reload flipping the state a page is gated on)
was on other pages too, fixed the same way:

| page | actions | before | after |
|---|---|---|---|
| Virtual Models | toggle | write + list, page remount | write only (`useCredentialList`), rollback on failure |
| Bots › platform page | toggle, restart, delete, save | write + list + capabilities, table → spinner | same reads in place; delete drops the row with no reads |
| Team, Team keys, Usage (`TeamContext`) | save, toggle, duplicate, add from the sidebar | write + teams list, page → skeleton | same reads in place (`loading` = no list yet) |
| Skills | add, edit, delete, refresh, import a location | write + locations, page remount | same reads in place |
| Guardrails overview | import | write + config + history, page remount | same reads in place |
| Access control | reset user / model / MCP token | user: write + info, page remount; model/MCP: write + token read | user: same reads in place; model/MCP: write only |

Already in place, left alone: MCP profiles and tools, Guardrails rules and
groups, the bots overview, team keys and the Agent pages' rules re-read
quietly or update the row; Projects settings never flip their loading state.

## Boot chain (2026-12)

A page behind a power-up (Workspace, Skills, Guardrails) can only render once
two things are known: the stored token is good (`AuthContext`, which gates every
route) and the power-up is on (`ExperimentalFeatureGate`). They used to be two
round trips in a row: `GET /auth/validate`, then three flag reads, which under
HTTP/1.1's six connections also queued behind the other boot reads.

**Decision:** the validate answer carries the global power-up flags
(`AuthValidateResponse.flags`: `skill_ide`, `guardrails`, `projects`), only
for a valid token. `FeatureFlagsProvider` takes them from `useAuth().bootFlags`
and reads the flags itself only when they're missing (no stored token, a
`/login/<token>` link, an older server, validate unreachable). `refresh()`
still reads them one by one.

- Kept: nothing authenticated is sent before validate answers, and validate's
  status codes and the token handling around them are unchanged. Starting the
  gated page's reads in parallel with validate would save the last round trip,
  but a stale token would then send a burst of 401s; not worth it.
- Rejected: a separate `/bootstrap` endpoint. It would need its own 401
  handling next to validate's; the flags are a few bytes on a call every page
  load already makes.
- Measured: Slow 3G, app cached, the Workspace home's first Projects read
  starts ~2.07 s → ~1.31 s after navigation, data ready ~2.97 s → ~2.36 s,
  20 → 17 API requests (`.research/host-boot-chain.md`).

## Second pass: bot capabilities in one request

The bots pages (`BotOverviewPage`, `PlatformBotPage` via `useBotList`) joined
capabilities onto the bot list with one `GET /api/v1/bots/{bot}/capabilities`
per bot (`enrichBotsWithCapabilities`). That is one request per bot on every
list load, and one SQL lookup per bot on the server.

`GET /api/v1/bots/capabilities?bots=uuid1,uuid2` (comma-separated, at most
200) now answers the whole list in one call; it reads all rows with one
`IN` query and returns `{bots: [{bot_uuid, capabilities, bot_running}]}`.
`enrichBotsWithCapabilities` uses it, so a page of N bots costs 1 request
instead of N. The single-bot endpoint stays for surfaces that need one bot
(`BotAccessDialog`).

Measured with `scripts/measure-data-loading.mjs` on the mock build,
`cold:/bots/overview`, three runs each (the harness counts the page's boot
twice — the MSW worker's first install reloads once — so every number below
is doubled; halve it for a real visit). Bot count in the mock: 6.

| | capability requests | all API requests (load) |
|---|---|---|
| before | 12 (6 per boot) | 59–61 |
| after | 2 (1 per boot) | 49–50 |

The remaining per-bot `chats` and `groups` reads are per-row table content
(they back each bot's chats table), not a join of the same field; they are
not covered by this change.

## Not done (candidates, need an API or product decision)

- ~~Rail "waiting" dot reads the whole project list every 30 s~~: it follows
  the all-projects event stream now (2026-12, `projects/.design/live-updates.md`
  "推送代替轮询"); the IM bindings and schedules polls went the same way.
- ~~Separate `GET /scenario/_global/flag/<name>` calls at startup~~: the
  startup `GET /auth/validate` answers a valid token with the power-up flags
  (`flags`), so a gated page renders one round trip sooner (2026-12, see
  "Boot chain" below). `info/version/check`, `mcp/config`, `teams`,
  `scenario-descriptors` are still sent once per page load.
- The provider catalog is still 95 KB because it carries `models` and docs the
  web UI never reads; a `?view=icons` projection (16.6 KB for all 85 entries)
  would cut the pages that read it for logos only.
- `/api/v2/providers` returns full provider records (with model lists) to
  callers that need `uuid/name/auth_type`; a slim variant would shrink the
  largest repeated payload (15.6 KB in the mock, more in real configs).
- Dashboard "Activity" tab: the 12-month heatmap pulls a per-day timeseries
  with every token field (76 KB in the mock) for a grid that needs only totals.
- ~~When Projects is on, the rail and `@tingly/projects`' thread-status store
  each read `GET /api/v1/projects` on every page~~: one shared read now
  (`services/projectsList.ts`, handed to the package as
  `ProjectsHost.readProjects`; reused for 5 s while no write or stream frame
  came, and every answer feeds the rail dot, whose safety poll runs only when
  no read landed for 5 min). See `projects/.design/live-updates.md`, 2026-12.
- Only `info/health` polls on host pages (every 30 s); `/system` also polls its
  own `/status`. No ETag/304 on the stable boot reads, so returning visitors
  re-download them on every reload.
- ~~`BrandIcons` (138 KB) is eager~~: its logos are files now, not data URIs
  (2026-12, `.research/first-visit-bundle.md`).
- ~~The Projects chunk (`ProjectsRoute`, 425 KB)~~ is one chunk per page now,
  with markdown and highlighting fetched on use; the first-visit grouping,
  route preload and idle prefetch are in `.research/first-visit-bundle.md`.

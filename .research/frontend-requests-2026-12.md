# Whole-frontend request cost (2026-12)

What every area of the web UI asks the backend for on a first load, in-app
navigation and idle, measured against a real server, and the changes that cut
it. The Workspace/Projects side is in
[`workspace-network.md`](workspace-network.md); this covers the host pages
(agent, credentials, dashboard, Workspace shell, settings, IM/Remote) and the
app-wide boot reads.

## Setup

- Real `tingly-box` binary with the embedded UI, isolated `HOME` and
  `--config-dir` (never `~/.tingly-box`). The same frontend build is variant A
  ("before") and B ("after").
- Config: the Projects flag on, 6 providers (openai, anthropic, deepseek,
  gemini, openrouter, kimi), no bots. The Projects database is empty, so
  Workspace page bytes are the shell's; the Projects data numbers are in
  `workspace-network.md`.
- Usage database: `internal/db/perfseed_test.go` fills 300k `usage_records`
  (the shape of the dashboard benchmark) after clearing the derived rollup
  tables, so the dashboard reads real payload sizes and warms its rollups the
  way a live install does. Run with the server stopped:

  ```bash
  PERF_SEED_USAGE_DIR=$ISO/cfgA GOWORK=… go test ./internal/db -run TestSeedPerfUsage -v
  ```

- `frontend/scripts/measure-pages.mjs`: headless Chrome. Per page it records
  API requests (method + path + query), decoded response bytes, JS/CSS bytes,
  long main-thread tasks, time to "no response for 600 ms" (networkidle never
  fires once the Projects event stream is open) and requests while idle.
  `NAV=1` opens one app and moves between pages with `history.pushState` +
  `popstate`, recording each transition. `JS=1` lists the page's JS files.
- One binary per variant, same seeded database; the only difference is the
  frontend build and the `/info/version/check` handler.

## Before: what was big

| what | size | every page? |
|---|---|---|
| `GET /api/v2/provider-catalog` | 95.1 KB decoded (17.7 KB gzip) | **yes** — fetched by a module-level call when `services/serviceProviders.ts` was imported, which the layout's quota menu reaches through the provider-logo chain |
| `GET /api/v1/usage/timeseries?interval=minute` on `/dashboard/today` | 161.5 KB (29.4 KB gzip) | dashboard only, grows through the day |
| `POST /api/v1/provider-quota/batch` | 1.4 KB | agent/credentials pages; a POST that only reads, but it dropped every 5 s cached read (see below) |
| `/info/version/check` | 0.2 KB | every page; `info.NewHandler` built a fresh `Checker` per request, so its 2 h cache never applied and each page load made an npm-registry round trip (up to 2×10 s offline, then 503) |

The duplicate reads it caused on the agent page (2× each of `/providers`,
`/config/claude/status`, `/webtool/setup`, the four string flags and
`/scenario/claude_code`) were 11 of its 40 requests.

## Changes

| what | how |
|---|---|
| provider catalog only where read | `serviceProviders.ts` no longer fetches at import; the first subscriber starts the load (`subscribeToProviders`). Pickers, logos and the quota panel subscribe through their hooks, so credentials/agent pages still get it; dashboards, Workspace, settings and IM pages no longer pay 95 KB. |
| one version checker per server | `info.NewHandler` owns a `*Checker`; the checker is mutex-guarded and remembers a failed lookup for 5 min. First page load does one registry call; later loads answer from memory (`334 ms → 17 ms` locally), and offline installs stop paying 2×10 s per load. |
| a read-only POST no longer invalidates reads | `coalescedFetch` takes `{ readOnly: true }` (via `fetchUIAPI`'s third argument); the quota batch query uses it, so `readCache` entries (providers, scenario config, string flags) survive it. |
| the client-config status waits for its inputs | `useClientConfigStatus(tool, deps, enabled)`; the agent page passes `!isLoading`, so a load reads the status once instead of once before the rules arrive and again after. |
| small repeats folded | `getVersion` and `getWebToolSetup` go through `readCache` (the version context and an agent page's launch command both read the version; each plugin strip on a page reads the web-tool setup). |
| five-minute series for the one-day charts | `GET /usage/timeseries?interval=5m` buckets in SQL; the "today"/"yesterday" chart already folded minute data into five-minute buckets client-side, so it was fetching five points to keep one. 161.5 KB → 33.4 KB decoded, 29.4 KB → ~6 KB gzipped, and a fifth of the points to parse. |

No visible UI changed. No API shape changed.

## After

Cold app load per area (`load` = first paint through settling; KB = decoded
API bytes). Before → after:

| area | page | requests | API KB |
|---|---|---|---|
| agent / provider | `/agent` | 40 → 31 | 123.9 → 120.5 |
| | `/agent/claude_code` | 40 → 31 | 123.9 → 120.5 |
| | `/agent/openai` | 29 → 28 | 120.9 → 118.4 |
| token / team | `/agent/team` | 30 → 30 | 104.6 → 104.6 |
| | `/agent/team/keys` | 17 → 16 | 99.6 → 4.5 |
| provider credentials | `/credentials` | 18 → 18 | 103.5 → 103.5 |
| | `/credentials/virtual-models` | 16 → 15 | 102.0 → 6.9 |
| usage dashboard | `/dashboard/today` | 21 → 18 | 277.7 → 149.5 |
| | `/dashboard/7d` | 21 → 21 | 118.1 → 118.1 |
| | `/dashboard/users` | 20 → 19 | 117.6 → 22.5 |
| | `/dashboard/quota-history` | 17 → 17 | 108.4 → 111.5 |
| Workspace | `/workspace` | 20 → 19 | 99.8 → 4.7 |
| | `/projects` | 17 → 16 | 99.6 → 4.5 |
| | `/projects/folder` | 19 → 18 | 99.8 → 4.7 |
| Settings | `/system` | 17 → 16 | 99.8 → 4.7 |
| | `/system/experimental` | 18 → 17 | 99.8 → 4.7 |
| | `/mcp/tools` | 16 → 15 | 101.6 → 6.6 |
| | `/mcp/profile/default` | 17 → 16 | 101.7 → 6.7 |
| | `/guardrails` | 18 → 17 | 99.8 → 4.7 |
| | `/guardrails/rules` | 18 → 17 | 99.8 → 4.7 |
| | `/prompt/skill` | 18 → 17 | 99.8 → 4.7 |
| IM / Remote | `/bots/overview` | 18 → 17 | 99.6 → 4.6 |
| | `/bots/telegram` | 17 → 16 | 99.6 → 4.5 |

Pages that still transfer ~100 KB are the ones that really read the catalog:
credentials and the agent/team pages (provider pickers and names), the
dashboard once provider rows exist (provider logos), `/dashboard/today` (its
161.5 KB timeseries is the rest), and `quota-history` (logos for its rows).
Elsewhere the single request that disappears and almost all of the bytes saved
are the catalog read; the duplicate reads the quota batch invalidated account
for another 7 requests on the agent page.

The table is an isolated A/B: both builds are the same tree except for this
change. The branch also merges `origin/main`, where #3194 folds the boot flags
into `/auth/validate` and removes the three `scenario/_global/flag/*` reads
from every load. Measured on the merged branch, the same pages are 2–5
requests lighter again: `/system` 12, `/projects` 11, `/workspace` 15,
`/agent` 29, `/credentials` 14, `/dashboard/today` 18, `/bots/overview` 13.

In-app navigation (`NAV=1`, one warm app; a click, not a reload). The new
build pays the catalog on the first page that needs it rather than at boot, so
its `/agent` transition is higher while every other transition is lower:

| transition | requests before → after | API KB before → after |
|---|---|---|
| → `/agent` (first page using the catalog) | 24 → 17 | 24.2 → 116.1 |
| → `/agent/team` | 14 → 12 | 2.6 → 2.0 |
| → `/agent/openai` | 13 → 12 | 8.6 → 6.1 |
| → `/credentials` | 3 → 2 | 3.9 → 1.5 |
| → `/dashboard/today` | 5 → 6 | 175.7 → 178.1 |
| → `/dashboard/7d` | 4 → 4 | 16.1 → 16.1 |
| → `/dashboard/users` | 5 → 5 | 18.1 → 18.1 |
| → `/credentials/virtual-models` | 1 → 0 | 2.5 → 0 |
| → `/workspace`, `/projects`, `/projects/folder` | 5/1/3 → 5/1/3 | 0.2/0/0.2 → 0.2/0/0.2 |

(Session total is lower in every order: the catalog is fetched at most once.)

Idle, 65 s, page visible: unchanged — `info/health` every 30 s on every page
(`/system` also polls its own `/api/v1/status`), the Projects event stream's
keep-alives. The agent page adds its status read (15 s) and its two usage
reads (30 s): 10 requests / 2.5 KB per 65 s, all visibility-gated.

Re-take a page with `JS=1`: eager JS is unchanged (vendor 677 KB + index
376 KB raw, ~340 KB brotli); the dashboard/Workspace/agent pages add their own
lazy chunks (recharts +480 KB on the dashboard, Projects pages 270–700 KB,
agent pages ~950 KB with the Projects prefetch).

## Not done (candidates)

- **A slim provider catalog for icon-only readers.** `providerIconId` needs
  `id`/`icon`/`canonical_domain`/base URLs (16.6 KB for all 85 templates);
  the response also carries `models` (36.5 KB) and docs, which the web UI never
  reads. A `?view=icons` projection would turn the dashboard/quota-history/team
  pages' 95 KB into ~17 KB, at the cost of a second fetch on pages with a
  picker unless the icon code prefers an already-loaded full catalog.
- **Two project-list reads per page** when Projects is on: the rail's
  `waitingByProject` and `@tingly/projects`' thread-status store each read
  `GET /api/v1/projects` ~200 ms apart (the in-flight folding does not catch
  that). They need one shared list in the host; the Projects package owns the
  second read.
- **The agent page's idle polls** (status 15 s, usage ×2 30 s) could ride the
  Projects event stream's liveness or stop when the page has been untouched for
  a while.
- **ETag/304 for the stable boot reads** (`provider-catalog`, `teams`,
  `scenario-descriptors`, `mcp/config`): returning visitors re-download them on
  every reload because the API sends no validator.
- **Bot capabilities are read one request per bot** on the bots pages
  (`enrichBotsWithCapabilities`); a batch endpoint would make it one.

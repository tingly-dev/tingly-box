# First visit: the app's own download (2026-12)

After the Projects API traffic was cut (`workspace-network.md`), a first visit on
Slow 3G still took ~20 s, and most of it was the app's JavaScript, not data.
This round shrinks and reorders what a first visit downloads.

## Setup

- Real `tingly-box` binary with the embedded UI, isolated `HOME` and
  `--config-dir`, the seeded Projects database of `workspace-network.md` (same
  file before and after). Before and after ran side by side on two ports, each
  from its own copy of the data dir.
- `frontend/scripts/measure-first-visit.mjs`: headless Chrome via CDP, cache
  disabled, DevTools' Slow 3G (400 ms RTT, 400 kbit/s). Per page, the median of
  3 runs:
  - **JS / CSS / other KB**: static files on the wire (brotli, headers
    included) that the page asked for before its data was in. "Other" is the
    Inter font (48 KB) and images.
  - **FCP**: first contentful paint.
  - **code ready**: the last JS/CSS file the page needed finished; the page is
    usable a frame later.
  - **data ready**: the page's own last read finished (Projects reads, or the
    usage reads on the dashboard).
  - **prefetch KB**: what the idle prefetch fetched afterwards (not in the
    other columns).
- Bundle composition: `vite build` with `rollup-plugin-visualizer`
  (`template: 'raw-data'`) and the build manifest; sizes are brotli q11, as
  `scripts/precompress.mjs` ships them.

## Before: what a first visit downloaded

Every page loaded the same 49-file initial set from `index.html` (342 KB
brotli), then its route:

| initial chunk | KB br | what |
|---|---|---|
| `mui-vendor` | 114 | every MUI module any page uses, lazy pages included |
| `index` | 80 | react-dom, router, layout, contexts, services |
| `i18n` | 47 | the English strings (zh/ru were already lazy) |
| `BrandIcons` | 26 | ~100 brand logos inlined as data URIs, though the nav shows a few |
| 45 others | 75 | small shared chunks: i18next, icons, api, contexts, quota cells… |

The Workspace pages added one `ProjectsRoute` chunk for all five Projects
pages (home, list, project, folder, IM) plus `projectsHost`: **264 KB**,
including both markdown stacks (react-markdown + micromark, and
`@ant-design/x-markdown` + marked + dompurify), the prism highlighter, and the
Projects strings in all three languages (191 KB of source). The dashboard added
recharts (115 KB).

The route chunk could only start after the app had booted, authenticated and
read its feature flags, because the route element is behind
`ExperimentalFeatureGate`; the page sat blank for ~9 s, then on a spinner.

## Changes

| what | how |
|---|---|
| one file each for vendor and app code | `codeSplitting.groups` with `tags: ['$initial']`: the entry's static graph goes into `vendor` (node_modules) and `app` (the rest), 5 files instead of 49. MUI modules that only lazy pages use now go with those pages. Under HTTP/1.1 (six connections) and 400 ms RTT every file is a round trip. |
| one chunk per Projects page | `@tingly/projects/pages/*` export; `routes/routeChunks.ts` loads the host shell next to the page. The Workspace home no longer carries the thread view. |
| Projects strings for the language in use | the i18n backend loads the `projects` namespace (current language + English fallback) instead of adding all three bundles. |
| markdown and highlighting on use | `components/Markdown` and `transcript/Markdown` render through `lazyView`: react-markdown, x-markdown and prism are their own chunks. The thread and session pages preload them with the page; elsewhere (a pending-request card on the home) they load when a document first renders, plain text in its place meanwhile. |
| logos as files | `assetsInlineLimit` keeps `@lobehub/icons-static-svg` and `src/assets/icons` out of the JS; the browser fetches only the logos on screen. |
| route preload at boot | `main.tsx` starts the URL's page chunks (Workspace pages, dashboard) next to auth/flags/i18n when a token is stored. |
| idle prefetch | with the Workspace on, `Layout` prefetches the Workspace pages one at a time once the current page's code is in and the network has been quiet for 2 s. |
| boot splash | `index.html` shows the logo until React renders (was a blank page). |
| update dialog | `UpdatePanelDialog` loads on first open. |
| a tab older than the build | chunks are content-hashed, so after an upgrade a tab opened before it gets a 404 for any chunk it had not fetched, and the page went blank (on `main` too, for every lazy page). `AppErrorBoundary` around the routes reloads once on a chunk-load error (the URL is already the page asked for) and otherwise shows a message with a Reload button instead of a blank page. Background preloads catch their own failures and never trigger it. |

## After

**Initial set** (every page): 49 files / 342 KB → **5 files / 273 KB** brotli
(`vendor` 175, `app` 97).

**First visit, page code + data, KB brotli (manifest closure)**

| page | before | after |
|---|---|---|
| Workspace home | 606 (59 files) | 351 (33 files) |
| Projects list | 606 | 343 |
| a project (thread view) | 606 | 545 |
| dashboard | 457 | 402 |

**Slow 3G, cold** (median of 3; JS/CSS/other KB on the wire):

| page | JS KB | total static KB | FCP | code ready | data ready |
|---|---|---|---|---|---|
| workspace | 634 → 366 | 688 → 417 | 9.2 s → 1.0 s | 17.0 s → 11.6 s | 19.8 s → 14.1 s |
| projects | 634 → 360 | 688 → 411 | 9.2 s → 1.0 s | 17.0 s → 11.7 s | 17.8 s → 12.3 s |
| project | 634 → 568 | 688 → 621 | 9.2 s → 1.0 s | 17.0 s → 16.2 s | 19.8 s → 17.8 s |
| dashboard | 486 → 411 | 537 → 462 | 9.2 s → 1.0 s | 13.9 s → 12.0 s | 15.1 s → 13.2 s |

FCP before is the first React render; after, the splash. API bytes did not
change (33–58 KB per page).

Prefetched afterwards (after data ready, one chunk at a time): 221 KB from the
Workspace home, 228 KB from the list, 300 KB from the dashboard (the Workspace
pages; it only runs with the Workspace on).

**Moving between pages** (Workspace home settled, then a client-side click
into a project, Slow 3G): 0 KB of code fetched on the click and data ready
2.7 s after it, before and after (before, the one Projects chunk already held
the project page; after, the prefetch did).

Screenshots at 3 s and 12 s into a Slow 3G visit to `/workspace`: before, a
blank page and then a full-page spinner; after, the splash and then the
Workspace with skeleton cards (its data lands at ~14 s).

## Reproduce

1. Seed and run as in `workspace-network.md` (isolated `HOME`, seeded DB,
   Projects flag on).
2. `CHROME=… TOKEN=… PROJECT=<id> THROTTLE=slow3g RUNS=3 node
   frontend/scripts/measure-first-visit.mjs http://localhost:<port>`; `LIST=N`
   prints the N largest files per page.
3. `vite build --manifest` and `dist/index.html` for the initial set.

## Not done (candidates)

- **Two markdown engines.** The thread view renders agent replies with
  `@ant-design/x-markdown` and the coordinator conversation and library with
  `react-markdown`; a project page needs both (~73 KB brotli together). One
  engine would save ~35 KB there, but their output and the `safe` mode differ,
  so it is its own change.
- **English strings are one 47 KB chunk** in `app`. Areas used by one page
  (bench, guardrails rules, bots, image) could load with their pages; it needs a
  check that no eager component reads their keys.
- **`PendingRequestCard` lives in `transcript/Transcript.tsx`**, so the
  Workspace home's needs-you cards pull the transcript module (~16 KB).
- **The Inter font (48 KB)** downloads at high priority next to the JS.
- On Slow 3G the remaining time is mostly bytes: ~410 KB at 50 KB/s is ~8 s
  before any latency; the rest is the boot sequence (auth, flags, version,
  teams) ahead of the page's reads.

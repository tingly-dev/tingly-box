# Workspace / Projects network traffic (2026-12)

What the Workspace and Projects pages move over the network, measured against the
real server, and what was changed to cut it. Design decisions:
[`projects/.design/live-updates.md`](../projects/.design/live-updates.md) §"慢网络".

## Setup

- Real `tingly-box` binary (root module, embedded UI built from the same tree), run
  with an isolated `HOME` and `--config-dir`; never `~/.tingly-box`.
- Seeded with `projects/internal/db/perfseed_test.go` (skipped unless
  `PERF_SEED_DB` is set): 4 projects × 14 threads, 6 folders × 6 sessions,
  2–40 turns per thread (~25 events per turn), one session with a 600-step
  subagent. Tool output is real Go source capped at 4 KB, as agentboot keeps it
  (`engine.maxToolOutput`); Edit/Write inputs carry real code. 45 MB database.
  The same database file was used before and after.
- `frontend/scripts/measure-workspace-network.mjs`: headless Chrome via CDP. Per
  page: API requests, bytes on the wire (`encodedDataLength`, headers included)
  and decoded, and **data ready** = when the page's last Projects read
  (`/api/v1/projects…`, `/api/v1/threads…`) finished. `WARM=1` loads the app
  once first (JS/CSS cached, as for a returning user); `THROTTLE=slow3g` is
  DevTools' Slow 3G (400 ms RTT, 400 kbit/s), `jitter` 250 ms / 1.6 Mbit/s;
  `STEADY=N` keeps the page open N s and counts polls and stream bytes.
- Pages: `/workspace`, `/projects`, a project (`/projects/<id>`), the same with its
  longest thread open, a folder session (the long one) and a switch to another
  session and back.

## Before: what was big

Unthrottled, before (KB on the wire; every Projects response was uncompressed):

| page | API requests | API KB | biggest responses |
|---|---|---|---|
| folder session | 28 | 1511 | `GET /threads/:id/events` **unbounded, 1022 KB**; `?limit=200` 347 KB; provider catalog 94 KB |
| project + thread | 32 | 936 | thread `events` unbounded 383 KB; thread `?limit=200` 325 KB; provider catalog 94 KB; conversation `?limit=200` 73 KB |
| workspace | 38 | 245 | provider catalog 94 KB; `GET /projects/:id/threads` for every project with something waiting (8 × 5–25 KB) |
| idle, any page | 8/min | 23 KB/min | rail dot's `GET /projects` every 30 s (10 KB each); IM bindings every 15 s |

1. **A full transcript read nobody saw.** `ThreadPanel` (progress checklist)
   read `GET /threads/:id/events` with no limit, subagent steps included, on any
   thread with more than one page, only to pick out TodoWrite/Task* calls. On the
   long session it was 2/3 of all bytes.
2. **No compression** on any Projects response; tool output is code, which
   gzips ~3×, JSON lists 4–5×.
3. **Collapsed content shipped in full.** In a 200-event page ~80 % of the bytes
   are tool output and Edit/Write inputs, all shown only when a call is opened.
4. **Large first page**: 200 events (~8 turns) when one or two turns fill the
   screen.
5. **Polls re-sent unchanged data** (no ETag): `/projects` every 30 s,
   channel bindings every 15 s.
6. **N reads for the needs-you list** on the Workspace home.
7. The host's **provider catalog** (94 KB, every page) was uncompressed.

## Changes

| what | how |
|---|---|
| compression + revalidation | `module.Compress` on every Projects route: JSON gzipped over 1 KB, weak ETag + `private, no-cache` on GET 200 (304 when unchanged), event stream gzipped frame by frame. Provider catalog: the host's existing `middleware.Gzip`. |
| clipped transcripts (opt-in) | `?clip=true` on `GET /threads/:id/events` and `/projects/:id/events`: tool output cut to 256 B; a tool input over 512 B keeps its summary fields (path, command, pattern, …) to 512 B and every other string to 64 B; `clipped: true`; opening the call reads `?call=` whole. Agent and checklist calls never cut. Lives in `project.ClipEvents`; the db package only has the `CallsOf` query. |
| page sizes | first page 50 events (was 200), "show earlier" 100; subagent steps the same |
| progress panel | `?tools=TodoWrite,TaskCreate,…` instead of the whole transcript |
| needs-you | one `GET /threads?status=waiting,failed` |

No response shape changed for a caller that does not ask: `clip`, `tools` and
`GET /threads` are new and opt-in, `clipped` is a new optional field, and the
default `limit` (none) is unchanged.

## After

Same database, same scripts. KB = API bytes on the wire.

**No throttle**

| page (phase) | API requests | API KB | data ready (ms) |
|---|---|---|---|
| workspace | 38 → 32 | 245 → 45 | 1091 → 1670 |
| projects | 18 → 18 | 135 → 31 | 938 → 1438 |
| project | 27 → 27 | 225 → 55 | 1493 → 2291 |
| project + thread | 32 → 32 | 936 → 69 | 1883 → 2486 |
| folder session | 28 → 28 | 1511 → 48 | 1534 → 2036 |
| switch session | 5 → 6 | 305 → 13 | 189 → 509 |
| back to the first | 6 → 6 | 1025 → 3 | 629 → 494 |

**Slow 3G, app cached (returning user)**

| page (phase) | API requests | API KB | data ready (ms) |
|---|---|---|---|
| workspace | 38 → 32 | 245 → 34 | 7682 → 5111 |
| projects | 18 → 18 | 135 → 28 | 4112 → 3765 |
| project | 27 → 27 | 225 → 53 | 7352 → 5012 |
| project + thread | 33 → 32 | 937 → 67 | 21544 → 5049 |
| folder session | 32 → 28 | 1523 → 46 | 33501 → 4383 |
| switch session | 6 → 6 | 306 → 13 | 6901 → 1621 |
| back to the first | 9 → 6 | 1036 → 3 | 22140 → 929 |

**Slow 3G, cold** (the app's ~680 KB of JS/CSS, already brotli, dominates):

| page (phase) | API requests | API KB | data ready (ms) |
|---|---|---|---|
| workspace | 38 → 32 | 244 → 45 | 23732 → 19775 |
| projects | 18 → 18 | 135 → 31 | 20311 → 19508 |
| project | 27 → 27 | 225 → 55 | 23253 → 19863 |
| project + thread | 34 → 32 | 937 → 69 | 37359 → 22477 |
| folder session | 32 → 28 | 1523 → 48 | 49321 → 20436 |
| switch session | 6 → 6 | 306 → 13 | 6862 → 1713 |
| back to the first | 9 → 6 | 1036 → 3 | 22151 → 944 |

**Flaky link (250 ms, 1.6 Mbit/s), app cached**

| page (phase) | API requests | API KB | data ready (ms) |
|---|---|---|---|
| workspace | 38 → 32 | 245 → 34 | 3886 → 3962 |
| projects | 18 → 18 | 135 → 28 | 2582 → 2698 |
| project | 27 → 27 | 225 → 53 | 3587 → 3244 |
| project + thread | 32 → 32 | 936 → 67 | 6868 → 3537 |
| folder session | 28 → 28 | 1511 → 46 | 9813 → 4243 |
| switch session | 6 → 6 | 306 → 13 | 2101 → 1385 |
| back to the first | 8 → 6 | 1036 → 3 | 9437 → 1055 |

**Idle (page open, no activity)**: 8 requests/min either way; 23 KB/min →
3.4 KB/min (the polls now answer 304).

**Choosing the clip limits** (`project.TestPerfClipLimits` on the seeded
database: the average first page of 50 events, raw, and what the event stream
carries per turn while a session works, every entry replayed as the frame the
hub sends and gzipped frame by frame):

| output / input / summary / other | first page | stream per turn (gzipped) |
|---|---|---|
| not clipped | 81.9 KB | 36.1 KB (11.9 KB) |
| 1024 / 1024 / 1024 / 256 B | 47.1 KB | 20.4 KB (6.6 KB) |
| **256 / 512 / 512 / 64 B (chosen)** | **32.7 KB** | **13.8 KB (3.9 KB)** |
| 128 / 256 / 256 / 32 B | 29.9 KB | 12.6 KB (3.4 KB) |

A transcript is rarely re-read in full and a collapsed call is rarely opened, so
the preview can be short; below the chosen limits the gain is small, while a
256-byte summary field would cut deep paths on the call's line. What remains of
the first page is replies, user messages and usage events.

Unthrottled (and the cold Slow 3G rows' JS-bound) timings are noise on
localhost: the after run here was taken on a busier machine than the before run
(the Projects list, which did not change, reads 938 → 1438 ms). The bytes, and
the throttled cached rows where the payload decides, are the comparison.

## Reproduce

1. Build the binary with the UI (`pnpm build`, copy `frontend/dist` into
   `internal/web/dist`, `go build ./cli/tingly-box`).
2. Seed an isolated data dir:
   `cd projects && PERF_SEED_DB=$ISO/cfg-project/tingly-project.db PERF_SEED_SRC=$PWD/../internal go test ./internal/db -run TestSeedPerfWorkspace`
   (keep a copy of the file to start each run from the same state).
3. Start it isolated: `HOME=$ISO tingly-box start --no-daemon --ui --port N --config-dir $ISO/cfg`,
   turn Projects on (`PUT /api/v1/scenario/_global/flag/projects {"value":true}`).
4. Run `frontend/scripts/measure-workspace-network.mjs` (header lists the
   env: token, ids, `THROTTLE`, `WARM`, `STEADY`).
5. The clip-limit table: `PERF_SEED_DB=<copy of the seed> go test ./internal/project -run TestPerfClipLimits -v`.

## Idle: polls replaced by the event stream (2026-12)

The rail's waiting dot (`GET /projects` every 30 s), the IM bindings
(`GET /projects/channel-bindings` every 15 s) and the open Schedule settings
tab (`GET /projects/:id/schedules` every 30 s) now follow the all-projects
event stream: new `channel_bindings` and `schedules` events, and the rail reads
the counts thread events already carry. One stream per page, held by the host
and shared with the Projects pages. Each keeps a 5-minute safety read and
re-reads after a reconnect and when the tab comes back. Design:
[`projects/.design/live-updates.md`](../projects/.design/live-updates.md)
"推送代替轮询".

Method as above: the same seeded database copied for each binary, the page
open and untouched for 5 minutes (`STEADY=300`), no throttle. `host` is a
Tingly Box page outside Projects (`/credentials/virtual-models`), where only
the rail reads Projects. KB = API bytes on the wire plus stream bytes.

| page | requests / 5 min | requests / min | KB / min | of which Projects |
|---|---|---|---|---|
| workspace | 41 → 13 | 8.2 → 2.6 | 3.5 → 1.3 | 31 → 3 requests |
| project | 41 → 13 | 8.2 → 2.6 | 3.6 → 1.4 | 31 → 3 |
| folder session | 41 → 13 | 8.2 → 2.6 | 3.6 → 1.4 | 31 → 3 |
| host page | 20 → 11 | 4.0 → 2.2 | 1.8 → 1.1 | 10 → 1 |

Before, per 5 minutes: 20 × channel-bindings, 11 × `/projects`, 10 × the
host's `/info/health`. After: 10 × `/info/health` (the host's own, every 30 s)
and the three 5-minute safety reads, which fire once in a 5-minute window
(the rail's and the list's `/projects`, the bindings). The stream adds its
20-second keep-alive comments (0.3–0.7 KB in 5 minutes, also before on
Projects pages); outside Projects the stream is new, and still costs less than
the poll it replaces. Page loads are unchanged (same requests and bytes: the
pages join the stream the rail already opened instead of opening their own).

Checked on the real server in a browser as well: binding a chat through the
API showed it on the open project page with one bindings read and no other;
40 idle seconds made no Projects request; after a server restart the one
stream reconnected and the page read the list (rail and sidebar) and the
bindings once each.

## Not done (candidates)

- The host's `/info/health` poll (every 30 s) is now the only idle request;
  while the event stream is connected it says the same thing.
- Each page load still asks for the host's flags, version, teams and catalog
  (~14 requests) before Projects' own reads; under Slow 3G cold most of the
  remaining 20 s is JS (680 KB brotli), not data.
- On a long session every older `usage` event comes with the first page (the
  status line totals them); a server-side total would make the first page
  independent of the session length.
- The "all folders" view reads each folder's thread list separately.

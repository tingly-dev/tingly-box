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
| compression + revalidation | `module.Compress` on every Projects route: JSON gzipped over 1 KB, weak ETag + `no-cache` on GET 200 (304 when unchanged), event stream gzipped frame by frame. Provider catalog: the host's existing `middleware.Gzip`. |
| clipped transcripts (opt-in) | `?clip=true` on `GET /threads/:id/events` and `/projects/:id/events`: tool output > 1 KB cut to 1 KB, long tool inputs' strings to 256 B, `clipped: true`; opening the call reads `?call=` whole. Agent and checklist calls never cut. |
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
| workspace | 38 → 32 | 245 → 45 | 1091 → 1073 |
| projects | 18 → 18 | 135 → 31 | 938 → 958 |
| project | 27 → 27 | 225 → 55 | 1493 → 1372 |
| project + thread | 32 → 32 | 936 → 74 | 1883 → 1579 |
| folder session | 28 → 28 | 1511 → 53 | 1534 → 1334 |
| switch session | 5 → 6 | 305 → 18 | 189 → 411 |
| back to the first | 6 → 6 | 1025 → 3 | 629 → 323 |

**Slow 3G, app cached (returning user)**

| page (phase) | API requests | API KB | data ready (ms) |
|---|---|---|---|
| workspace | 38 → 32 | 245 → 34 | 7682 → 4652 |
| projects | 18 → 18 | 135 → 28 | 4112 → 3662 |
| project | 27 → 27 | 225 → 52 | 7352 → 4742 |
| project + thread | 33 → 32 | 937 → 72 | 21544 → 5133 |
| folder session | 32 → 28 | 1523 → 51 | 33501 → 4323 |
| switch session | 6 → 6 | 306 → 18 | 6901 → 1563 |
| back to the first | 9 → 6 | 1036 → 3 | 22140 → 828 |

**Slow 3G, cold** (the app's ~680 KB of JS/CSS, already brotli, dominates):

| page | API KB | data ready (ms) |
|---|---|---|
| workspace | 244 → 45 | 23732 → 20319 |
| project + thread | 937 → 74 | 37359 → 20282 |
| folder session | 1523 → 53 | 49321 → 19323 |

**Flaky link (250 ms, 1.6 Mbit/s), app cached**: folder session 9.8 s → 2.7 s,
project + thread 6.9 s → 2.8 s, back to a session 9.4 s → 0.55 s.

**Idle (page open, no activity)**: 8 requests/min either way; 23 KB/min →
3.4 KB/min (the polls now answer 304).

**While a session works** (`TestPerfStreamFrames`: every seeded entry replayed
as the stream frames the hub sends, per turn): 36 KB raw → 20 KB clipped →
**6.5 KB** clipped and gzipped (whole but gzipped: 11.8 KB).

Unthrottled timings are noise-level on localhost (the before and after servers
were measured side by side): "switch session" read 189 → 411 ms here and
388 → 283 ms in an earlier run of the same scripts. Under throttling the
difference is the payload (6.9 s → 1.6 s).

## Not done (candidates)

- The rail's waiting dot and the IM bindings still poll (30 s / 15 s); they are
  304s now, but the requests remain. Event-driven would remove them.
- Each page load still asks for the host's flags, version, teams and catalog
  (~14 requests) before Projects' own reads; under Slow 3G cold most of the
  remaining 20 s is JS (680 KB brotli), not data.
- On a long session every older `usage` event comes with the first page (the
  status line totals them); a server-side total would make the first page
  independent of the session length.
- The "all folders" view reads each folder's thread list separately.

# One read for a project's pending requests (2026-12)

The project page read `GET /threads/{id}/requests` once per waiting thread
(follow-up to the "four waves" candidate in
[`workspace-network.md`](workspace-network.md)). It now reads
`GET /projects/{id}/requests` once. Design:
[`projects/.design/thread-card-requests.md`](../projects/.design/thread-card-requests.md) §Data.

## Method

- Seed: `projects/internal/db/perfseed_test.go`. Project 1 has 14 threads, 3 of
  them waiting.
- Two real `tingly-box` binaries with isolated HOMEs and the same seed copied in
  (`<config-dir>-project/tingly-project.db`). Both have the same backend, from
  this branch. The embedded UI differs: before = `threadRequests.tsx` and
  `ProjectPage.tsx` from origin/main 129bbc8a1, after = this branch.
- `measure-workspace-network.mjs` from PR #3191 (`TIMELINE=1 ALL=1
  THROTTLE=slow3g WARM=1`, scenario `project`), four runs per side, run
  alternately on a shared host (load average 25–35).
- Runs whose warm-up left static files uncached (static wire > 10 KB) or that
  logged unfinished reads are not compared on time.

## Result

Request count per load: **27 → 25**. The 3 per-thread reads became 1 project
read.

Waterfall of a cached run (ms from navigation start; before = run 1, after =
run 4):

| read | before | after |
|---|---|---|
| project detail | 2046 → 2757 | 2235 → 2951 |
| decisions (pending) | 2758 → 3187 | 2952 → 3372 |
| requests | 3 × 2886 → 3296…3381 | 1 × 3060 → 3492 |
| coordinator events (limit 50) | 2886 → 3866 | 3060 → 3792 |
| commands, route, models | 4263 → 4737 | 4218 → 4692 |

Measured from when the project detail finished, in the clean runs (before
runs 1 and 4, after runs 2 and 4):

| | before | after |
|---|---|---|
| coordinator events done | 1109, 1110 ms | 840, 841 ms |
| data ready (last Projects read) | 1980, 2012 ms | 1681, 1741 ms |

- **The number of waves does not change; there are still four.** Boot →
  project detail → decisions, requests and events together → commands. The
  per-thread reads were already concurrent with the coordinator conversation,
  so they did not add a wave of their own.
- What they did cost was bandwidth and connections inside the third wave. On
  Slow 3G they slowed the events read (the one the fourth wave waits on) by
  about 270 ms. The total per load is about 0.3 s, and it grows with the
  number of waiting threads.
- The remaining waves are a dependency chain: the main thread id comes from
  the detail, and the commands wait on the conversation. Removing a wave would
  mean inlining one of those into an earlier response.

Raw outputs: in the thread's library outputs (`before-run*.txt`,
`after-run*.txt`); not committed.

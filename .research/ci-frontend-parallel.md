---
date: 2026-12-25
status: A + B picked by the user and implemented (2026-12-25); results at the end
---

# Frontend CI: where the time goes, and how to parallelize it

Base: origin/main a40a9e466. Host: 80 cores, load 7–25 during the
measurements below (51 at the end, other threads started up).

## Measured

### Each step alone, full mode, one at a time (local, `--maxWorkers=4` as `lib.sh` sets locally)

| Step | Check | Wall |
|---|---|---|
| `pnpm typecheck` (root tsconfig: `src` **and `packages/*/src`**) | frontend-typecheck | 72 s |
| `pnpm --filter @tingly/projects typecheck` | frontend-projects | 31 s |
| `pnpm build` (vite + precompress) | frontend-build | 6 s |
| `pnpm --filter @tingly/projects build` | frontend-projects | 1 s |
| projects vitest, 155 files / 1784 tests | frontend-projects | **184 s** |
| app vitest (`--exclude packages/projects/**`), 225 files | frontend-test | **219 s** |
| `pnpm lint` (oxlint 3 s + 4 node scripts) | frontend-lint | 10 s |

Vitest scales with workers: the app suite took **119 s with 8 workers** vs
219 s with 4 (load ~25). Its own breakdown: tests 42–46 %, imports 26–28 %,
jsdom environment 20–25 %. Vitest suggests `isolate: false` would save ~31–37 s
of *summed worker time* (≈ 8–10 s wall at 4 workers).

### `script/ci/run changed --full`, a change in `frontend/src` only

```
case-collisions 1s, frontend-build 6s, frontend-lint 11s,
frontend-typecheck 78s, frontend-test 232s   → wall 3m53s (user 23m32s)
```

`frontend-projects` was not picked (its paths are `packages/projects`,
`packages/ui` and the manifests): **skipping the unaffected package already
exists in `changed`**. A change in `packages/ui` or the manifests picks both
suites; they then run side by side (~4 min wall, ~9 busy cores).

### GitHub "Verify Frontend" (4 recent green runs, `ubuntu-latest`, 4 vCPU)

One job, five steps **in sequence**:

| Setup | Type check | Build | Projects web UI | Unit tests | Lint | Total |
|---|---|---|---|---|---|---|
| 11–15 s | 29–42 s | 10–13 s | 162–251 s | 180–287 s | 5–6 s | **~7–10 min** |

## What is sequential, repeated, shareable

- **GitHub is fully sequential.** The two vitest suites are ~85 % of the job
  and wait for each other. The local runner, by contrast, already runs checks
  side by side (`-j 3`, per-check logs, summary table, exit code).
- **Locally the limit is CPU, not ordering.** Each vitest check is capped at 4
  workers; two suites + tsc ≈ 9 cores. On an 80-core host at load 10 that cap
  doubles the wall time; at load 100 it is still too many (timeouts, see the
  `frontend-test-traps` memory).
- **The queue is alphabetical**: in a mixed Go + frontend run a long check
  (`frontend-test`, `go-root`) can start last and set the wall time alone.
- **Typecheck overlap:** the root `tsc` includes `packages/*/src`, so the
  Projects sources are type-checked twice (root settings, then the package's
  stricter `noUnusedParameters`). In CI that is ~31 s of the 72 s. Removing
  `packages/projects/src` from the root `include` saves less than that, because
  `src/` imports `@projects/*` and tsc still follows those imports.
- **pnpm install** runs once (locally `prepare: frontend_ready`; in CI the
  `setup-frontend` action with a cached store). Builds are 1–6 s. Nothing to win.

## Options

### A. GitHub: split Verify Frontend into parallel jobs, shard the app suite — **recommended**

Jobs (each: checkout + `setup-frontend`, ~15 s with the warm store cache):

| Job | Runs | Expected |
|---|---|---|
| static | typecheck, build, lint | ~60 s |
| projects | `frontend-projects.sh` | ~3 min (could be sharded too) |
| unit (2 shards, matrix) | `frontend-test.sh` with `CI_SHARD=1/2`, `2/2` → `vitest --shard` | ~1.5–2.5 min each |

- **Saving:** wall 7–10 min → **~3–4 min** (bounded by the projects job; 2
  shards for it as well gives ~2 min). Job-minutes go up ~4 × 15 s of setup;
  Linux runners are free on this public repo (`.design/ci.md`).
- **Risk:** low. Same scripts, same checks; only `lib.sh` gains a `CI_SHARD`
  passthrough (`frontend-test`/`frontend-projects` add `--shard=$CI_SHARD`).
  Status checks get new names (no required checks on `main`, so nothing breaks).
  A failure now shows the failing job by name instead of a step inside one job.
- Caching tsbuildinfo in CI: not proposed. CI is always full by design, and
  `.design/ci.md` forbids new hand-written `actions/cache` entries.

### B. Local runner: a load-aware worker budget and longest-first order — **recommended, together with A**

1. **Worker budget.** Replace the fixed 4 with a default derived from the host:
   `free = nproc − loadavg(1m)`, workers per vitest check =
   `clamp(free / (2 × running vitest checks), 2, 8)`; `CI_WORKERS` still
   overrides it exactly, and the chosen value goes into the summary note.
   At load 10 on this host: 8 workers → app suite ~120 s instead of ~220 s;
   at load 100: 2 workers (fewer timeouts than today's 4).
2. **Longest first.** Start the checks in the order of their last duration
   (kept per check in `CI_CACHE_DIR/durations`, alphabetical when unknown), so
   the short ones fill the gaps. No effect on a frontend-only run (everything
   starts within 10 s), helps mixed Go + frontend runs.

- **Saving:** `run changed --full` on a frontend change ~3m53s → **~2–2.5 min**
  on a quiet host; unchanged or slower (but steadier) on a loaded one.
- **Risk:** low–medium. Wall time varies with load, which is the point but
  makes timings less comparable; the budget logic needs a test with a fake
  loadavg. Same checks run, same exit codes.

### C. Make each vitest run cheaper (in addition, or later)

- `isolate: false` for some suites: ~10 % less wall. **Risk high**: tests rely on
  `vi.mock` / module state per file (see the lazy-view preload trap); needs a
  file-by-file audit. Not recommended now.
- `happy-dom` instead of jsdom (environment is 20–25 % of the time), or `tsgo`
  for typecheck (72 s → likely ~10 s): **new dev dependencies, not approved**;
  listed only as options for later.

## Recommendation

**A + B.** A cuts the PR check from ~7–10 min to ~3–4 min with no change to
what runs. B lets local runs use the idle cores of a quiet host and back off on a
busy one, which also addresses the load-induced vitest timeouts. Verification
plan after the pick: the same check set in `--dry-run` before/after, a planted
failing test and a planted type error fail their job / the run (exit 1), each
shard's file list unions to the full suite (`vitest list --shard`), and
before/after wall times on both sides.

## Outcome (A + B implemented)

The user picked A + B. What changed against the plan:

- **A**: `verify-frontend.yml` runs 5 jobs: `static` (typecheck, build, lint)
  and a `tests` matrix of the two suites × 2 shards (`CI_SHARD=K/2` → `vitest --shard`).
  `frontend-projects` runs its typecheck and build in shard 1 only.
- **B**: `workers_flag` defaults to `clamp((nproc − load1) / (2 × share), 2, 8)`,
  where `run` passes the number of test checks running side by side as
  `CI_WORKER_SHARE` (at most `-j`); `CI_WORKERS` still overrides it. `run` starts
  checks longest first by their last time in `CI_CACHE_DIR/durations/<mode>/`.
- New `ci-lib` check (in `verify-ci.yml`): worker budget, `CI_SHARD` parsing,
  and `run` against fixture checks (exit codes, skip, `--stop`, order, share).
  A mutant `run` that always exits 0 fails it.

### Verification

- Shards cover the suite exactly: `vitest list --shard` gives 113 + 112 = 225
  (app) and 78 + 77 = 155 (Projects) files, and the union of the shards equals
  the unsharded list.
- A planted failing test in each suite (both landed in shard 2/2), run as CI runs
  it (`CI=true CI_SHARD=…`): `frontend-test 2/2` exit 1 (1 failed | 112 passed),
  `frontend-projects 2/2` exit 1 (no typecheck/build, 1 failed | 77 passed),
  `1/2` of both exit 0 (Projects shard 1 ran its typecheck and build).
- The same plants plus a type error, locally through `script/ci/run changed
  --full`: `frontend-test`, `frontend-projects` and `frontend-typecheck` FAIL,
  the rest ok, the run exits 1.
- `CI=true … --dry-run` of the five frontend checks prints the same commands on
  main and on the branch (unsharded CI is unchanged); `run list` differs only by
  `ci-lib`.

### Before / after, local, `script/ci/run <checks> --full`, run back to back

| Checks | main | branch | Load (start) |
|---|---|---|---|
| app (build, lint, test, typecheck) | 3m42s (test 222 s, 4 workers) | **1m49s** (test 109 s, 8 workers) | 6 → 10 |
| all five (+ frontend-projects) | 3m46s (projects 226 s, test 220 s) | **2m19s** (projects 139 s, test 117 s, 8 workers each) | 14 → 25 |

On a loaded host the budget drops toward 2 workers per check, so the run is then
slower than with today's fixed 4, but should time out less often. That part is
covered by `ci-lib`'s fake-load cases and was not measured at load 70+.

### GitHub: confirm on the PR

The job layout and the shard timings can only be seen on the PR's own run:
expected ~3 min wall (setup ~15 s + the slowest shard), against 7–10 min before.

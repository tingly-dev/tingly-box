# Host boot chain: from navigation to the first Projects read

What the web UI waits for before a page behind a power-up can ask for its own
data, and the round trip removed by folding the flags into the token check.
Decision: `.design/frontend-data-loading.md` "Boot chain".

## Method (2026-12-14)

- Two real servers built from the same tree, before = origin/main 129bbc8a1,
  after = this branch, each with an isolated HOME and config dir, the same
  seeded Projects database (`TestSeedPerfWorkspace`), Projects turned on.
- `frontend/scripts/measure-workspace-network.mjs` with `TIMELINE=1`, plus two
  options added here: `STATIC=1` lists static files in the waterfall too, and
  `WARM=2` loads the page twice before measuring. With one warm-up load, the lazily loaded locale chunk (`en-*.js`) often failed with
  `ERR_NETWORK_CHANGED` and was fetched again in the measured load, where it
  gated rendering and added 0.3–1 s at random.
- `THROTTLE=slow3g` (400 ms RTT, 400 kbit/s), scenario `workspace` (the
  Workspace home), runs alternated A/B, five each. Times are from navigation
  start; the document itself takes ~0.45 s. Command per run:
  `TOKEN=… THROTTLE=slow3g WARM=2 TIMELINE=1 STATIC=1 ALL=1 node scripts/measure-workspace-network.mjs http://localhost:<port> workspace`.

## Before

Waterfall of a typical run (API only, health omitted):

```
   533 →    988 ms  GET /api/v1/auth/validate
   533 →   1128 ms  GET /api/v1/teams              (+ catalog, descriptors, version ×2:
                                                      all six HTTP/1.1 connections busy)
  1125 →   1630 ms  GET /api/v1/scenario/_global/flag/skill_ide
  1125 →   1737 ms  GET /api/v1/scenario/_global/flag/guardrails
  1125 →   1858 ms  GET /api/v1/scenario/_global/flag/projects   (queued for a connection)
  1197 →   1955 ms  GET /api/v1/scenario/claude_code/profiles    (after scenario-descriptors)
  2069 →   2486 ms  GET /api/v1/projects                         (first Projects read)
```

`ProtectedRoute` renders nothing until validate answers; `FeatureFlagsProvider`
only then reads the three flags; `ExperimentalFeatureGate` shows a spinner until
all three are back. The flag reads start together but queue behind the other
boot reads on six connections, so the slowest ends ~0.75 s after it started.

`scenario-descriptors → profiles` is a second two-hop chain, but no page waits
on it: it starts at mount, before validate answers, and the Projects reads did
not depend on it.

## After

```
   516 →    976 ms  GET /api/v1/auth/validate     (now carries the flags)
  1114 →   1547 ms  GET /api/v1/ui-prefs
  1197 →   1636 ms  GET /api/v1/scenario/claude_code/profiles
  1312 →   1756 ms  GET /api/v1/projects          (first Projects read)
```

The ~0.33 s between validate and the first Projects read is rendering on the
main thread (layout, page chunk evaluation), not network.

## Results

| | first Projects read starts | data ready | API requests |
|---|---|---|---|
| before (5 runs) | 2010–2391 ms, median 2069 | median 2967 ms | 20 |
| after (5 runs) | 1308–1513 ms, median 1313 | median 2359 ms | 17 (18 once: a health poll fell in the window) |

The page's first own read moves ~0.75 s earlier; data ready ~0.6 s earlier
(the Projects reads then share the connections with the tail of the boot
reads). The shared host was loaded, so compare the pairs rather than the
absolute times.

## What is left

- Sequentially, a gated page now waits for one round trip (validate) after its
  JS runs. Removing it would mean sending authenticated reads before the token
  is known to be good: not done (see the design note).
- Every page load still sends `provider-catalog` (~18 KB on the wire, the
  largest boot read, ~1 s on Slow 3G), `teams`, `scenario-descriptors`,
  `info/version`, `info/version/check`, `ui-prefs`, `mcp/config` and the
  Claude Code profiles. None of them gates the Workspace pages, but on HTTP/1.1
  they hold connections the page's own reads then queue for.

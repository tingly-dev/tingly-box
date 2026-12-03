# OOM tendency on main: stress test, root cause, fix (2026-12-03)

Issue: #2899. Harness: `tests/stress/` (soak against the real `tb` binary) and
`harness duo` (`.design/harness-duo.md`, the user's "harness dual").

## TL;DR

- **Leak class:** bounded retention that scales with request size. The in-memory
  OTel **SpanStore** (last 200 traces, the default trace egress) kept span strings
  that **alias whole request bodies**. With 1 MB bodies tb kept **190 MB** (Anthropic
  passthrough) to **376 MB** (Web Tool rounds) after traffic stopped. With Claude Code
  bodies of several MB that is GBs, which is the OOM tendency.
- **Who aliases:** the Anthropic SDK fork (`libs/anthropic-sdk-go`, OTel spans for API
  calls since `fe1fdc6`/`72bfa35`, pulled into tb by the 2026-10-21 submodule bump
  `a6935b011`). It starts a span per API call on the **global** tracer provider and sets
  `gen_ai.request.model` (and response id/model from SSE events) straight from the
  parsed request without cloning. In tb the V1 request is a gjson-parsed JSON round
  trip (`ConvertAnthropicBetaToV1Request`), so one model-name substring pins the
  whole ~1 MB copy. `SpanStore.convertSpan` kept those strings as they were; its 8 MiB
  byte cap only counts attribute lengths, so it never kicked in.
- **Not introduced by the MCP commits.** The MCP / Web Tool rebuild amplifies it:
  every Server Tool round is one more upstream SDK call, so one more pinned body
  in the same trace (up to `DefaultMaxRounds` = 3).
- **Fix (this branch):** `SpanStore.convertSpan` clones the few strings a stored span
  keeps (name, status message, attribute keys/values), the same field-level detach
  used for #1255 (`memorylog.Fire`, `StartRequestSpan`). No request copy. Guarded by
  `TestSpanStore_DetachesSpanStrings` (fails on all three fields without the fix).
  The detach sits where the retention happens, not in `internal/client`: copying
  request fields in the client wrapper for the SDK's telemetry would make the client
  depend on SDK instrumentation internals. That alternative was built and soaked
  (same result, table below) and not kept. Limit: with OTLP on, the batch queue
  still holds the SDK's raw spans until export (follow-up 2).

## Setup

- Real `tb start --no-daemon` binary built from `c222c8bad` (main) with the GOWORK trick.
  Isolated HOME and config dir under `$TMPDIR/runs/<name>`.
- `mock_upstream.py`: Anthropic Messages, OpenAI Chat and DeepSeek web-tool mock. A
  declared web tool is answered with a `tool_use`, so the gateway runs the Server Tool
  round (gateway → DeepSeek mock → second upstream call).
- Rules: `stress-plain` (Anthropic V1 passthrough), `stress-web` (`web_tool` flag),
  `stress-openai`.
- 6 workers, 1 MB conversation per request (8 turns), 16 KB replies, 32 KB tool results.
  Samples every 15 s: `/api/v1/debug/memstats?gc=true`, RSS, children. Heap profiles
  at warmup, middle and end. The end profile is taken **after traffic stops**.

## Numbers

Duo first (`harness duo --skip-func`, 2 MB bodies, 15+15 requests, beta→OpenAI chat):
tb2 slope 5.4 KB/req (fast) and 2.7 KB/req (backpressure), under the 32 KB threshold.
Duo's routes never touch the Anthropic SDK upstream or the Web Tool path, so it
could not see this.

Soak, idle post-GC heap after traffic stops (the retention signal):

| run (main `c222c8bad`) | requests | errors | heap under load | **idle heap** | idle RSS |
|---|---|---|---|---|---|
| OpenAI chat only, 3 min | 10 601 | 0 | 44 → 30 MB | **8.7 MB** | 124 MB |
| Anthropic plain only, 3 min | 8 670 | 0 | 249 → 230 MB | **190 MB** | 321 MB |
| Anthropic + Web Tool round only, 3 min | 4 520 | 0 | 411 → 424 MB | **377 MB** | 531 MB |
| mixed (all kinds + dashboard), 10 min | 15 570 | 0 | 264 → 294 MB, heap_sys 632 → 736 MB | **237 MB** | 479 MB |
| plain only, build of `b20553e43` (#2617, 11-17) + same libs | 8 694 | 0 | 238 → 233 MB | **190 MB** | 327 MB |

With the fix. "store clone" is this branch. "field copy" is the alternative that was
not kept (the client copies `Model` / `ServiceTier` / `OutputConfig.Effort` before each
SDK call, no store clone):

| run | requests | errors | heap under load | **idle heap** | idle RSS |
|---|---|---|---|---|---|
| plain only, 3 min, field copy | 6 488 | 0 | 55 → 51 MB | **11.8 MB** | 128 MB |
| Web Tool round only, 3 min, field copy | 3 356 | 0 | 57 → 54 MB | **12.3 MB** | 132 MB |
| plain only, 3 min, store clone | 6 486 | 0 | 38 → 56 MB | **11.2 MB** | 123 MB |
| Web Tool round only, 3 min, store clone | 3 359 | 0 | 28 → 63 MB | **10.9 MB** | 131 MB |
| mixed, 10 min, store clone | 10 723 | 0 | 49 → 59 MB, heap_sys flat 201 MB from 3 min on | **11.3 MB** | 272 MB |

Heap under load plateaus in every run, both before and after the fix. Goroutines
stay flat (34–46), and tb's one child process (~89 MB RSS, steady) stays at one.
There is no unbounded growth in this traffic: the problem is a bounded
store whose size is "200 traces × body size × upstream calls per trace".

### Profile evidence (main, plain run, idle)

```
inuse_space 199 MB total
 227.69MB 89.81%  github.com/tidwall/gjson.ParseBytes
   ← apijson.UnmarshalRoot ← anthropic.(*MessageNewParams).UnmarshalJSON
   ← encoding/json.Unmarshal ← request.ConvertAnthropicBetaToV1Request (181 MB, 98.9%)
   ← upstream.(*anthropicEndpoint).Complete (97 MB) / .Stream (90 MB)
  48 MB  ssestream.Next ← MessageStreamEventUnion.UnmarshalJSON (gone with either fix)
```

On the web run, 362 of 377 MB sit under the toolround/servertool stacks, two upstream
calls per trace. The holder chain is `libs/anthropic-sdk-go/internal/requestconfig/otel.go`
→ `tracing.StartAPICallSpan` (global provider) →
`telemetry.MessagesCreateStartAttributes` (`GenAIRequestModelKey.String(request.Model)`)
→ tb `SpanStore.OnEnd` → `convertSpan` (`kv.Value.Emit()` returns the same storage).

## Fix and its cost

The clone covers a handful of short strings per span. A sequential A/B (plain only, 120 s,
same machine, this branch's build) shows lower throughput with the fix: 4 369 / 4 374 vs 5 611 / 5 584
requests. That is **GC frequency, not the clone**. The pinned ~250 MB had acted as GC
ballast (GOGC target ~500 MB). The fixed build with `GOGC=600` does **5 833** requests,
idle heap still 10.3 MB. The cost underneath is allocation churn per request (below).

## Follow-ups (not in this change)

1. **Full-request JSON round trips (churn, GC CPU).** The same rule (copy fields, not
   the request) applies to allocation. On the
   Anthropic V1 path, allocation is ~45 MB per 1 MB request, and
   `ConvertAnthropicBetaToV1Request` alone is 48% of it (~22 MB/request): it marshals
   the Beta params, gjson-parses them into V1, marshals V1 again and diffs the top-level
   keys. Each step copies the whole conversation. Options: keep the client's V1 body
   when the client already spoke V1 (no Beta↔V1 hop for V1→V1 passthrough); detect
   Beta-only fields by checking the known top-level fields instead of a second full
   marshal; or convert only the top-level fields that differ. Retention is fixed;
   this is about peak memory and the ~20% throughput that GC now costs.
2. **OTLP on / SDK fork:** the store clone covers the default egress. With OTLP
   configured, the batch span processor holds the SDK's raw `ReadOnlySpan`s (up to 2048)
   until export, and their request attributes still alias bodies. That pin is bounded by
   export latency, but a slow collector brings it back. The source-side fix belongs in
   `libs/anthropic-sdk-go` (clone in `messagetelemetry.go` / `internal/telemetry/*.go`),
   which fixes it for every user of the fork.
3. **Not exercised here:** Advisor, connected MCP sources, and mixed rounds (server tool
   and client tool in one response). `internal/toolengine/continuation_store.go` keeps
   one entry per session×provider with a 10-minute TTL that is only checked on pop
   (no sweeper), so a mixed round that is never followed up stays until the process
   ends. Bounded by the number of sessions, but worth a sweeper.
4. `harness duo` could add an Anthropic-provider route and a `web_tool` route, so its
   slope check covers the SDK upstream and the Server Tool round.

Unrelated, pre-existing on main: `TestNewGeminiClient_AppliesRoundTripper` and
`TestNewAntigravityClient_AppliesRoundTripper` fail (they expect `loggingRoundTripper`,
get the `probeErrorBodyTransport` added by #2763).

## Reproduce

```bash
tests/stress/build_at.sh <commit> $TMPDIR/tb
python3 tests/stress/soak.py --tb-bin $TMPDIR/tb --out $TMPDIR/runs/plain --duration 180 \
  --warmup 60 --workers 6 --body-kb 1024 --mix plain_stream=1,plain=1
go tool pprof -top $TMPDIR/tb $TMPDIR/runs/plain/heap-end.pb.gz
```

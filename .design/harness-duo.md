# Harness Duo — two-process memory & protocol verification

> For contributors working with `internal/protocoltest/duo*.go`,
> `cli/harness/duo.go`, the `/api/v1/debug` diagnostics module, or anyone
> investigating a gateway memory leak / OOM report.
>
> Related: the protocol-transform matrix (Tier A) lives in
> [`harness-matrix.md`](./harness-matrix.md); the load-balancing simulator
> (Tier LB) in [`tier-routing.md`](./tier-routing.md).

---

## 1. Why duo exists

Duo was born from the #1255 OOM investigation: Claude-Code-shaped traffic
(multi-MB conversation per turn, streaming) leaked ~823 KB **per request**
inside the gateway's conversion path. Reproducing that class of bug needs
three things a unit test doesn't give you:

1. **The real pipeline end-to-end** — routing, transform, client pool,
   transports, real HTTP between gateway and upstream.
2. **A leak signal that separates retention from churn** — allocation volume
   is huge and healthy; what matters is the **post-GC retention slope**
   across request batches.
3. **Attribution** — tingly-box appears on *both* sides of a deployment
   (gateway, and upstream-ish serving surfaces). "The process grew" is not a
   diagnosis; *which role leaked* is.

### Content consistency (shared with trio)

Functional stream/nonstream checks and every memory/burst streaming request
compare reconstructed text exactly with a cached direct-upstream baseline in the
route's native protocol. Whitespace, Unicode, order, repeated text and missing
suffixes are significant. The baseline is fetched before measurement (during
warmup for memory-only runs), and a fetch failure fails the run. Stream shape,
completion and usage checks still apply. Wrong but nonempty output now fails.
All nonstream text blocks and stream block-start text participate in comparison.
SSE validation rejects error events and invalid block/message termination, while
accepting multi-line data and large frames without the former 64 KiB cutoff.
These checks apply only to the normalized Anthropic client response read by the
harness, never to raw provider input (e.g. OpenAI data-only SSE). Client events
need real names because Anthropic SDKs ignore unnamed events. New block indices
continue after any blocks already present in the initial message. Initial text,
interleaved deltas and unknown extra JSON fields are accepted when SDKs preserve
the same content; no empty-start or fixed content-frame shape is required.
Regression tests compare functional, memory and load decisions with both v1 and
beta SDK accumulators, including these tolerated variations.


The Web Tool streaming contract includes the explanation before the owned tool
call followed by the continuation's final text. Nonstream exposes only the final
text. Independent upstream replies provide the baseline for each composition;
the existing backend-call and owned-tool suppression checks remain in place.
See [harness-trio.md](./harness-trio.md#shared-duotrio-content-contract) for scope.

## 2. Topology

```
                 harness (parent process — drives requests, never measured)
                    │
                    │ Anthropic v1/beta stream          per-instance sampling
                    ▼                                   /api/v1/debug/{memstats,pprof/heap}
   ┌──────────────────────────────┐    real HTTP    ┌──────────────────────────────┐
   │  tb2  (gateway under test)   ├────────────────▶│  tb1  (vmodel upstream)      │
   │  own process, server.Start() │                 │  own process, server.Start() │
   └──────────────────────────────┘                 └──────────────────────────────┘
```

Design decisions, and why:

- **Two real processes, not two in-process httptest servers.** A shared Go
  heap makes per-instance attribution impossible (both instances run the same
  code, so even heap-profile stacks can't always tell them apart) and lets
  the harness client's own allocations pollute the numbers. Separate
  processes give each instance its own runtime: tb2's slope is the
  gateway/conversion verdict, tb1's slope is the vmodel-serving verdict, and
  the parent is never measured.

- **Full `server.Start()`, not `GetRouter()` + httptest.** Children boot the
  production lifecycle: token refreshers, quota auto-refresh, config watcher,
  remote-coder autostart, and the production `http.Server` timeouts. Leaks in
  or interacting with those components are on the measured path.

- **Re-execution instead of a separate server binary.** The parent spawns
  `os.Executable()` with the boot contract in a single `TINGLY_DUO_SPEC`
  environment variable; `MaybeRunDuoServe()` (called first thing in
  `cli/harness` `main()` and in `duo_test.go`'s `TestMain`) intercepts and
  runs the server, never returning. The same mechanism therefore works for
  the CLI binary *and* the `go test` binary — CI needs no extra build step.

- **A typed boot spec, not an env-var scatter.** `TINGLY_DUO_SPEC` carries a
  JSON-encoded `duoInstanceSpec` (`duo_spec.go`): explicit `role`
  (`gateway` / `upstream`), config dir, port, and the role's wiring fields —
  the duo analogue of the CLI's `options.StartServerOptions`, so tb boot
  parameters stay consistent with how every other server boot is expressed.
  The spec is validated on both sides (parent fails fast before spawning;
  child rejects a malformed spec with the offending field named) and the
  role is stated, never inferred from which fields happen to be set.

- **Children self-seed their own config dirs.** tb2 receives tb1's URL/token
  in its spec and writes its own providers + rules at boot. The parent never
  opens an instance's SQLite store (no cross-process DB access); its only
  reads are each child's `config.json` (tokens) and HTTP.

## 3. Observation: the `/api/v1/debug` module

`internal/server/module/debug` is a **production management API**, not test
scaffolding (UX principle: *diagnostics must traverse the real path*). The
duo harness and a live incident use the same two endpoints (user-token auth):

| Endpoint | Semantics |
|----------|-----------|
| `GET /api/v1/debug/memstats?gc=true` | `runtime.MemStats` snapshot; `gc=true` forces a double GC first so `heap_alloc_bytes` is the post-GC **retained set**. Also reports goroutine count (a second leak axis). |
| `GET /api/v1/debug/pprof/heap?gc=true` | pprof heap profile (gzipped protobuf for `go tool pprof`), post-GC when `gc=true` (`X-Debug-GC-Forced` header reports whether it ran). |

These complement the CLI-level `--pprof` flag (side server on `:6060`,
unauthenticated, opt-in at start): the debug module is on the main port,
authenticated, and available on any running instance without a restart.

**Cost & control.** Mounting the routes costs nothing at runtime. The two
expensive operations are both throttled to one per second per instance: the
opt-in forced GC (stop-the-world on the live heap; a throttled call degrades
to an un-forced snapshot, `gc_forced: false`) and heap-profile serialization
(CPU proportional to live objects; a throttled call gets a 429 with
Retry-After, since a profile has no cheap degraded form). Plain memstats
reads are microsecond-scale and unthrottled. The endpoints stay mounted by
default rather than being gated behind a debug flag deliberately: their
primary use is incident diagnosis on an already-running instance, and
restarting with a flag to enable them would destroy the leaked heap being
diagnosed. The duo harness retries `MemStats(gc=true)` and profile fetches
past the throttle windows so slope samples are always genuinely post-GC.

**Relation to pprof.** The heap endpoint is deliberately a *narrowed*
re-exposure of `runtime/pprof` (the same `Lookup("heap").WriteTo` primitive
`net/http/pprof` wraps), not a reimplementation of the suite. Mounting
`net/http/pprof` wholesale was rejected: its import registers unauthenticated
handlers on `http.DefaultServeMux` as a side effect (a footgun for every
binary embedding the server), it exposes strictly more than needed
(`cmdline` leaks argv, goroutine dumps can leak pprof labels, CPU profiling
is a compute lever), and its `?gc=1` cannot be throttled without forking the
handler. Information-wise these endpoints expose allocation-site stacks and
counters, never heap contents — strictly less than pprof — behind the same
user token that already guards far more valuable targets (provider keys,
config apply). The full pprof suite remains available via the CLI's
explicit `--pprof` side server on `:6060`; the split is intentional: main
port = narrow, contract-shaped memory observation; `:6060` = full pprof,
opt-in at start.

Registration note: routes are registered in `server_control.go`
(`UseUIEndpoints`) **and** in `swagger.go` (`registerAllAPIRoutes`) — the
offline OpenAPI generator does not execute `UseUIEndpoints`, so a module
registered in only one place either misses the running server or misses
`openapi.json`. (Known drift: the `virtualmodel` module is currently
runtime-only.)

## 4. The memory phase

Per route, per instance (`DuoMemoryReport{TB1, TB2}`):

- **Retention slope** — warmup, baseline (post-GC), two sequential batches of
  N requests, post-GC sample after each. Slope = (after2 − after1) / N. A
  per-request pin shows as a positive slope; transient spikes and warm-up
  growth (caches, pools) land in batch 1's delta and cancel out of the slope.
  Threshold: 32 KB/request per instance (`duo_test.go`; #1255 measured 823,
  healthy tb2 measures ~0.5).
  Every post-GC sample is *settled*: the lower of two forced-GC samples 1.1 s
  apart (`settledMemStats`). The client has read the last response when a
  checkpoint starts, but the instance may still be finishing that request
  (teardown, a Web Tool round's second upstream call); on a loaded 4-core
  box one 512 KB body was then still live at the first GC in 2 of 10 runs of
  `TestDuoAnthropicMemoryRegression` (±90 KB/request on 8-request batches: a
  false LEAK, or a negative slope). The second sample never had it. A real
  pin is in both samples, so the lower one cannot hide a leak. Enlarging the
  batches would only divide that one body by more requests; the settle
  removes it, so the test batches stayed as they were.
- **Allocation churn** — `total_alloc` delta per request; context for slope,
  not a failure signal.
- **Concurrent burst peak** — workers×per-worker requests while a sampler
  polls both instances' live heap (no GC) every 100 ms; catches
  amplification that sequential batches hide.
- **Goroutine counts** — baseline vs final, both instances; a goroutine leak
  is a memory leak with a different unit.
- **Heap profiles** — `duo-<route>-<tb>-{baseline,final}.pb.gz` fetched per
  instance when `--profile-dir` is set.
- **Timeline** — a sampler runs for the whole phase: every 250 ms the live
  heap (no GC) of both instances, plus RSS read by the parent from `/proc`
  (tb1, tb2, and tb2's child processes, e.g. `mcp-builtin`). Checkpoint
  samples are the post-GC values above. `report.Timeline` in JSON,
  `duo-<route>-timeline.csv` with `--timeline-dir`; the burst peak heap is
  read from it. A leak reads as a post-GC staircase and a climbing RSS; a
  healthy route stays flat.

**Case study — the SpanStore body pin (#2899).** Duo's default memory routes
used to be OpenAI targets only, so the Anthropic SDK upstream never ran under
the slope check, although `v1-to-anthropic` existed. The SDK fork's OTel spans
set `gen_ai.request.model` from the V1 request that
`ConvertAnthropicBetaToV1Request` parses out of a full-body copy, and the
in-memory SpanStore (200 traces) kept that substring. On `c222c8bad`, 2 MB
bodies: `v1-to-anthropic` tb2 slope 2052 KB/request (one body per request),
`v1-to-anthropic-web` 4118 KB/request (two upstream calls per request), RSS
188 → 479 MB and 402 → 898 MB; `beta-to-chat` stays at ~4 KB/request. With the
SpanStore clone (#2900) both drop under 10 KB/request and RSS stays near
270 MB. The default memory routes now include both Anthropic routes, and
`TestDuoAnthropicMemoryRegression` guards them.

**Case study — the memory-sink body pin.** The moment duo children gained
production-faithful `WithMultiLogger` boot, tb2's slope jumped from ~0.5 to
~490 KB/request; the per-instance heap-profile diff attributed every
retained byte to `gjson.ParseBytes` under `BetaMessageNewParams.UnmarshalJSON`.
Root cause: gjson-parsed strings are substrings of the raw request body, and
the memory log ring (`internal/obs/memorylog.go`) stored entries whose field
values aliased them — one tiny model-name field pinned the entire multi-MB
body, ×50 ring entries. Fixed at the sink boundary: `Fire` now stores a
detached copy (strings cloned, errors rendered, composites re-encoded as
`json.RawMessage`, `Context` dropped — it chains to the live
`*http.Request`). Slope back to ~2.5 KB/request; `TestFireDetachesValues`
pins the detach semantics and the duo threshold guards the class.

## 4a. The scheduled check (`memory.yml`)

The memory phase used to stay out of CI on the theory that shared runners
make slope thresholds flaky, and the Go memory tests ran in no workflow, so
#2899 surfaced as a production OOM although `v1-to-anthropic` would have
shown it. `.github/workflows/memory.yml` now runs nightly on `main`:
`harness duo --skip-func --batch 30` over the default memory routes, and the
three duo memory Go tests, both on mock upstreams only. Decisions:

- **Own workflow, not a `daily.yml` job.** It needs `issues: write` for its
  tracking issue and its own red/green history; the gate (skip when `main`
  has not moved since the last green scheduled run) is the same.
- **Batch 30 for the CLI run** (the CLI default is 15): it halves the noise
  floor for about one more minute (four routes ≈ 3.7 min on a GitHub runner).
  The threshold stays the shared 32 KB/request; on CI runners tb2 measured
  0.6–4.6 (CLI) and 2.5–8.4 (Go tests), the #2899 pin 2050/4116.
- **Artifacts on every run**, not only on failure: a red run's heap profiles
  are read against a green run's (`pprof -diff_base`), and the green
  timelines give the variance. 14-day retention.
- **One issue, found by title.** A red scheduled run comments on the open
  issue or opens it; the next green scheduled run closes it. Manual and PR
  runs never touch it.

How to read a failure: `cli/harness/README.md` → Tier Duo → Scheduled memory
check.

## 5. Backpressure (`-slow` routes)

The builtin vmodels answer instantly with ~130 bytes, which hides every
buffering behaviour that only appears when data is in flight. Each duo route
has a `-slow` variant that changes both ends:

- **tb1 side** — `duo-serve` registers `duo-slow-gpt` / `duo-slow-claude`
  (see `registerDuoStreamModels`): `--stream-kb` of content in ~2 KB chunks,
  streamed over roughly 2×`--stream-ms` (the vmodel `Delay` is applied once
  as TTFT by the virtualserver handler and spread again across chunks by the
  mock's stream loop).
- **client side** — the harness reads the SSE body through a `slowReader`
  (8 KB read window + `--read-delay-ms` pause), building real TCP
  backpressure against tb2 the way a slow consumer does.

Default memory routes are `beta-to-chat,beta-to-chat-slow,v1-to-anthropic,v1-to-anthropic-web`:
the Claude Code hot path fast *and* under backpressure, then the Anthropic SDK
upstream plain and with a Web Tool round (§5a).

## 5a. Web Tool routes (`-web`)

Route names read `<client>-to-<upstream>`: the client side is `beta`
(Anthropic Beta Messages) or `v1` (Anthropic v1 Messages); the upstream side
is `chat` (OpenAI Chat Completions), `responses` (OpenAI Responses) or
`anthropic` (Anthropic Messages). One name never fuses two protocols into one
word.

`beta-to-anthropic-web` / `v1-to-anthropic-web` drive the Server Tool round over the
Anthropic provider:

- The client declares Claude Code's native `web_search`; tb2's rule carries
  `web_tool: mcp_web_search`, so the gateway swaps in its own Server Tool.
- tb1's `duo-web-claude` (`duo_webtool.go`) answers by request shape: a
  request declaring a `web_search` tool gets a `tool_use` for it (the
  injected one preferred), a request ending in a `tool_result` gets
  `DuoWebFinalText`. Shape, not a cursor, so concurrent requests never mix
  rounds.
- tb2 runs the tool for real: the `mcp-builtin` stdio subprocess (the
  re-executed harness / test binary, `MaybeRunWebtoolsFixture`) and the real
  DeepSeek client. Only `api.deepseek.com` is a fixture, served by the parent
  (`duoWebFixture`, never measured); the subprocess transport rewrites it
  onto that loopback server, as it already did for Serper and Jina.
- The web-tool source is seeded like the setup API leaves it (DeepSeek for
  both tools, direct token, source disabled), so selection comes only from
  the rule flag.
- The functional phase adds `web-round`: the backend fixture was called and
  the client got the final text with no tool call leaking out.

Web routes have no `-slow` variant. Every child also gets an isolated `HOME`
under its config dir, so neither tb nor its subprocesses touch the
developer's `~/.tingly-box`.

## 5b. Multi-hop usage (`DuoChain`, #3017)

Users stack tb instances: Claude Code → tb A (an OpenAI-format provider that
is really tb B) → tb B → the real provider. Each tb records usage from what
its upstream answers, so a hop that loses usage — on the wire it emits
downstream, or when parsing what it receives — shows only on the hops in
front of it. The report was "tb B's stats are right, cache included; tb A's
cache usage is always 0".

Topology. The tb1/tb2 pair above has a vmodel as its "provider", and the
builtin vmodels report no cache usage, so the chain is its own environment
(`duo_usage.go`):

```
client ──Anthropic v1/beta──▶ hop1 ──link──▶ hop2 ──link──▶ … hopN ──provider──▶ mock
```

- **Hops are duo children with their own role** (`duoRoleHop` in the boot
  spec): each seeds one provider per format pointing at the next hop's
  `/tingly/openai/v1` / `/tingly/anthropic` (or the mock's `/v1`) and, per
  link/provider pair, one rule per client scenario (`anthropic`, `openai`)
  for the model `duo-usage-<link>-to-<provider>`. The last hop sends it to
  the provider format, the others over the link. Hops boot back to front.
  The tb1/tb2 roles are unchanged; the chain does not reuse their names
  because "tb1" means the upstream there and the client-facing tb in the
  report — hops are numbered from the client.
- **The mock provider is parent-side** (`duo_usage_mock.go`, never
  measured): OpenAI Chat, OpenAI Responses and Anthropic Messages, stream and
  not, always reporting the same numbers — 120 uncached, 2048 cache read, 320
  cache write, 64 output — in each protocol's shape. It behaves like the real
  APIs where they differ: Chat sends usage only when
  `stream_options.include_usage` is set, and in a final chunk with no
  choices; Anthropic puts the input side and cache in `message_start` and
  only `output_tokens` in `message_delta`.
- **What is checked**: per route, stream and non-stream, the Anthropic usage
  the client gets (120 / 2048 / 320 / 64) and every hop's newest usage record
  over `/api/v1/usage/records` in tb's normalized accounting (input 440 =
  uncached + written, cache read 2048, cache write 320, output 64, and the
  `streamed` flag). Requests run one at a time, so "newest record for the
  route's model, newer than before the request" identifies it.
- **Default 3 hops**: hop2 is then a pure passthrough of the link format
  (Chat → Chat, Responses → Responses, Anthropic → Anthropic), a path a 2-hop
  chain never takes and where two of the bugs below were. `--hops N` takes
  any N ≥ 1.

What it found on `068113c50` (2 hops reproduce the report exactly:
`v1/beta-to-chat-to-chat` stream, hop1 cache 0):

| Hop, format | Loss | Fix |
|---|---|---|
| Chat → Chat passthrough, stream (`stream.HandleOpenAIChatStream`) | The usage-only final chunk (no choices) was recorded and then dropped, and having usage also suppressed the estimated usage chunk, so the client — the hop in front — got no usage at all and recorded its own estimate, cache 0. This is the reported case. | Forward it, through `usage.ToChatStreamUsageWire` |
| any → Chat, stream (`ConsistencyTransform`) | Only the Anthropic → Chat request converter set `stream_options.include_usage`; a Responses client, or a Chat client that did not ask, got no usage from the provider (recorded input 0). | Every streaming Chat request asks for usage; the `skip_usage` flag still turns it off |
| Chat → Chat passthrough, non-stream (`nonstreamOpenAIChat`) | Recorded `prompt_tokens` as input without subtracting cache hits, and no cache write (input 2488, write 0). The response on the wire was right. | `usage.FromOpenAIChatCompletion`, like every other Chat path |

The Anthropic-provider variant of the report (`*-to-chat-to-anthropic`) did
not reproduce with this mock, in either `message_delta` shape (output only,
or cumulative with input and cache).

Not covered: the Web Tool / MCP tool-loop path (its `toolengine` usage
carries cache reads only) and Google targets.

## 6. Routing scenarios (`harness routing`)

The duo topology also carries **smart-routing e2e verification**: does a
rule configured with smart-routing partitions behave, end-to-end, the way
its author expects — and can the system *explain* the decision?

Division of labor (deliberate, don't collapse it):

| Layer | Owns |
|---|---|
| `internal/routing/smartrouting` unit tests | per-op predicate semantics |
| `harness lb` / `lb_scenario_test` | temporal dynamics: breaker, failover, affinity TTL (fake clock, fake upstreams) |
| `protocoltest/failover.go` (go test only) | mid-request failover through the REAL gateway dispatch loop — pre-content 429/500 retry, mid-stream commit, cross-style re-transform — against real-HTTP failing mocks |
| `harness routing` (this) | config → extraction → stage order → dispatch → explanation, over real HTTP across two processes |

(`failover.go` and `harness lb` both touch failover, at different fidelity:
the simulator models the selection/feedback loop deterministically over a
request sequence; failover.go proves single-request dispatch behavior on the
production code path. Keep both; keep them listed here so the overlap stays
a decision, not an accident.)

Mechanics:

- **Rules enter through the production rule API** (`POST /api/v1/rule`) —
  the same path user configuration takes, so serialization, validation, and
  hot-activation are on the tested path.
- **Wire-level assertion**: tb1 hosts service-identity vmodels
  (`duo-svc-a`…`f`, `DuoServiceMarker`); the response body itself says which
  service won. No cooperation from the gateway needed.
- **Explanation assertion**: the harness sets `X-Request-Id` per request
  and reads tb2's `/api/v1/requests/:id` timeline — the smart_routing trace
  (`outcome`, `matched_rule_description`) plus the summary's `routed_model`.
  This keeps the user-facing explain surface itself under test (the reason
  duo children boot `WithMultiLogger`, matching production).
- **Pipeline assertion**: requests opt in to routing diagnostics and assert
  `routing_source`, the pre-dispatch selected model, and the exact cumulative
  evaluated-stage path. The wire marker remains independent, so failover can
  prove both which service selection chose and which service finally answered.
- **Scenarios are declarative** (`DuoRoutingScenario`): built-in catalog in
  `duo_routing_scenarios.go` (one per position category + first-match
  ordering + four pipeline boundaries: health→smart, smart→affinity,
  affinity→LB, and smart→LB), user files via `harness routing --file`.

Semantics the scenarios encode (learned the hard way, keep in mind when
authoring):

- The LB candidate pool is the **union** of base + partition services; a
  no_match request is dispatched randomly within the union, so wire-level
  expectations are only valid for matched requests.
- The smart stage **narrows, never selects** — `selected_model` is absent
  from narrow traces; the final pick is asserted via the summary's
  `routed_model` (folded from the access log).
- A bare-string `system` is dropped by the beta binding — send block form
  (Claude Code itself does).
- The `tool_use` position was **removed** after this harness surfaced it:
  the implementation scanned user-role messages only (never matched real
  assistant-side tool_use traffic), and its three specs (op meta, package
  README, frontend catalog) disagreed with each other. More fundamentally,
  matching history tool_use blocks is a lagging, mid-session-flipping
  signal — smart routing is request-side analysis, and the stable
  request-side signal for tool routing would be the `tools` DECLARATIONS
  parameter (a possible future position), not past tool calls.
- timerange evaluates against wall clock via a package-private `utcNow` —
  no cross-process seam, so scenarios build hours-wide windows relative to
  now instead of injecting a clock.
- Not covered yet: `service_ttft` / `service_capacity` (need accumulated
  runtime stats) and `proxy_vision` (processor-bearing bypass op; needs
  image fixtures and its own scenario shape).

## 7. Fidelity ledger

What matches production, and what still doesn't:

| Aspect | Status |
|--------|--------|
| Request pipeline (routing → transform → client pool → HTTP) | ✅ identical code path; `/tingly/anthropic/v1/messages` shares the `/tingly/:scenario/v1` handler with `claude_code` |
| Server lifecycle & background components | ✅ full `server.Start()` |
| Process isolation / per-role memory | ✅ separate processes |
| Slow upstream / slow client | ✅ `-slow` routes |
| TLS to upstream | ❌ loopback HTTP (production upstreams are HTTPS; TLS record buffers not exercised) |
| Request shape variety | ⚠️ alternating text messages only — no tool_use/thinking/image blocks in the conversation body (the `-web` routes add one tool_use/tool_result round per request) |
| Server Tool round | ✅ `-web` routes: real `mcp-builtin` subprocess and DeepSeek client; only the public endpoint is a fixture |
| Real provider latency/response distribution | ❌ vmodel responses are deterministic |

Extend the request-shape axis in `BuildConversationBody` if a leak is ever
suspected in a block-type-specific conversion branch.

## 8. Entry points

```bash
./harness duo                          # functional all routes; memory beta-to-chat (+slow), v1-to-anthropic, v1-to-anthropic-web
./harness duo --skip-func --timeline-dir /tmp   # heap/RSS curves per route as CSV
./harness duo --mem-routes all         # slope on every fast route
./harness duo --skip-func --profile-dir /tmp -v
./harness duo --skip-func --skip-memory          # multi-hop usage only (§5b)
go test ./internal/protocoltest/ -run 'TestDuoFunctional|TestDuoMemoryRegression|TestDuoAnthropicMemoryRegression|TestDuoBackpressure|TestDuoUsageChain' -v
```

Code map: `internal/protocoltest/duo.go` (parent: routes, spawning, request
driving) · `duo_spec.go` (parent↔child boot contract) · `duo_serve.go`
(child: boot + seeding) ·
`duo_webtool.go` (tb1 web-tool vmodel + DeepSeek fixture) ·
`duo_checks.go` (functional phase — parses responses into the shared
`RoundTripResult` and runs the `vmodel/benchmark/check` assertion library,
same vocabulary as matrix/replay) · `duo_usage.go` + `duo_usage_mock.go` (multi-hop usage chain and its mock
provider) · `duo_memory.go` (per-instance memory
phase) · `internal/server/module/debug/` (observation endpoints) ·
`cli/harness/duo.go` (CLI + side-by-side report).
